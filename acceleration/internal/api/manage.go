package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"

	apiauth "github.com/GetStream/Vision-Agents/acceleration/internal/api/auth"
	apirouting "github.com/GetStream/Vision-Agents/acceleration/internal/api/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/auth"
	"github.com/GetStream/Vision-Agents/acceleration/internal/quote"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// manageSecurity marks a Management API operation requiring a ManageAuth JWT with the "manage" scope.
var manageSecurity = []map[string][]string{{"ManageAuth": {auth.ScopeManage}}}

// activitySecurity marks an activity read operation accepting a ManageAuth JWT with either
// "manage" or "activity:read" scope.
var activitySecurity = []map[string][]string{{"ManageAuth": {auth.ScopeManage}}, {"ManageAuth": {auth.ScopeActivityRead}}}

// staffTag keeps an operation out of every generated SDK: it is Stream's, not a customer's.
const staffTag = "Staff"

// actorIDLimit is the longest actor a management call may name, in characters.
const actorIDLimit = 256

type managePrincipalContextKey struct{}

var (
	// errNoManagement is what a management path says on a deployment with no manage keys.
	errNoManagement = notConfigured("The management API is turned off because no manage keys are set. Set ROUTER_AUTH_MANAGE_KEYS on the router to turn it on.")
	errActorID      = invalidRequest("actor_id must be 1 to 256 characters of valid UTF-8 with no control characters")
)

// staffOperation reports whether an operation is reached with ManageAuth rather than as a customer.
func staffOperation(operation *huma.Operation) bool {
	if operation == nil {
		return false
	}
	for _, requirement := range operation.Security {
		if _, ok := requirement["ManageAuth"]; ok {
			return true
		}
	}
	return false
}

// manageAuthMiddleware builds the Management API auth middleware configuration for routes.MountManageAPI.
func (s *Server) manageAuthMiddleware() *apiauth.ManageAuth {
	return &apiauth.ManageAuth{
		Authenticator: s.manageAuth,
		WrapHTTP: func(next http.Handler) http.Handler {
			return s.withRequestLog(s.mux, next)
		},
		OnOperation: func(ctx context.Context, op *huma.Operation) {
			if op != nil {
				nameOperation(ctx, pascalCase(op.OperationID))
			}
		},
		OnAuthenticated: func(ctx context.Context, principal auth.ManagePrincipal) (context.Context, error) {
			actor, err := manageActorFromPrincipal(principal)
			if err != nil {
				return nil, err
			}
			ctx = context.WithValue(ctx, actorContextKey{}, actor)
			ctx = context.WithValue(ctx, managePrincipalContextKey{}, principal)
			return ctx, nil
		},
		WriteError: func(w http.ResponseWriter, _ *http.Request, err error) {
			var failure APIError
			switch {
			case errors.Is(err, auth.ErrManageDisabled):
				failure = errNoManagement
			case errors.Is(err, auth.ErrForbidden):
				failure = forbidden("The scope claim of this management JWT does not allow this operation. Use scope manage, or activity:read for the activity endpoints.")
			case errors.Is(err, auth.ErrUnauthenticated):
				failure = unauthenticated("this operation requires a valid management JWT")
			case errors.As(err, &failure):
			default:
				failure = internalError()
			}
			writeError(w, failure)
		},
	}
}

func manageActorFromPrincipal(principal auth.ManagePrincipal) (Actor, error) {
	id := strings.TrimSpace(principal.ActorID)
	if id != "" {
		if utf8.RuneCountInString(id) > actorIDLimit || !utf8.ValidString(id) || strings.ContainsFunc(id, unicode.IsControl) {
			return Actor{}, errActorID
		}
	}
	name := trimmedTo(withoutControls(principal.ActorName), actorNameLimit)
	return Actor{
		Source: store.AuditSourceManage,
		ID:     id,
		Name:   name,
	}, nil
}

// managedBy is who a management call is made by, source manage, as parsed from the management JWT.
func managedBy(ctx context.Context) Actor {
	return ActorFrom(ctx)
}

func managePrincipalFrom(ctx context.Context) auth.ManagePrincipal {
	p, _ := ctx.Value(managePrincipalContextKey{}).(auth.ManagePrincipal)
	return p
}

// ManageStatus is who the management API took a call to be from.
type ManageStatus struct {
	Actor string `json:"actor,omitempty" doc:"The actor_id claim the management JWT named."`
	Name  string `json:"name,omitempty" doc:"The actor_name claim the management JWT named."`
	Scope string `json:"scope" doc:"The scope claim carried by the management JWT."`
	KeyID string `json:"kid" doc:"The signing key id (kid) that verified the management JWT."`
}

func (*ManageStatus) TransformSchema(_ huma.Registry, schema *huma.Schema) *huma.Schema {
	schema.Description = "Who a management call is recorded as made by, as verified from its management JWT."
	return schema
}

type manageStatusResponse struct {
	Body ManageStatus
}

// getManageStatus answers who the call is from, so the management JWT and actor claims can be
// checked end to end without changing anything.
func (s *Server) getManageStatus(ctx context.Context, _ *struct{}) (*manageStatusResponse, error) {
	actor := managedBy(ctx)
	principal := managePrincipalFrom(ctx)
	return &manageStatusResponse{Body: ManageStatus{
		Actor: actor.ID,
		Name:  actor.Name,
		Scope: principal.Scope,
		KeyID: principal.KeyID,
	}}, nil
}

// UpsertOrganizationRequest creates or updates an organization in the router's store.
type UpsertOrganizationRequest struct {
	Name string `json:"name" minLength:"1" doc:"The organization's display name."`
	Tier string `json:"tier,omitempty" doc:"The organization's billing tier. When left out, an existing organization keeps its tier."`
}

// ManagedOrganization is an organization record returned by the Management API.
type ManagedOrganization struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Tier      string    `json:"tier,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type upsertOrganizationRequest struct {
	OrganizationID string `path:"organization_id" doc:"The organization identifier."`
	Body           UpsertOrganizationRequest
}

type managedOrganizationResponse struct {
	Body ManagedOrganization
}

func (s *Server) upsertOrganization(ctx context.Context, request *upsertOrganizationRequest) (*managedOrganizationResponse, error) {
	if s.store == nil {
		return nil, notConfigured("organizations are not available: this deployment has no database")
	}
	id := strings.TrimSpace(request.OrganizationID)
	name := strings.TrimSpace(request.Body.Name)
	if id == "" || name == "" {
		return nil, invalidRequest("organization_id and name are required")
	}
	var before *ManagedOrganization
	if existing, err := s.store.Organizations.Get(ctx, id); err == nil {
		before = &ManagedOrganization{
			ID:        existing.ID,
			Name:      existing.Name,
			Tier:      existing.Tier,
			CreatedAt: existing.CreatedAt,
		}
	} else if !errors.Is(err, store.ErrNoOrganization) {
		return nil, err
	}
	tier := strings.TrimSpace(request.Body.Tier)
	if tier == "" && before != nil {
		// A request that names no tier leaves the stored one, as the proxy's tier policy reads it.
		tier = before.Tier
	}
	org := store.Organization{
		ID:   id,
		Name: name,
		Tier: tier,
	}
	if err := s.store.Organizations.Upsert(ctx, &org); err != nil {
		return nil, err
	}
	if s.policies != nil {
		s.policies.DropOrganization(org.ID, "")
	}
	after := ManagedOrganization{
		ID:        org.ID,
		Name:      org.Name,
		Tier:      org.Tier,
		CreatedAt: org.CreatedAt,
	}
	action := store.AuditCreated
	if before != nil {
		action = store.AuditUpdated
	}
	s.auditAs(ctx, "", auditRecord{
		ResourceType: store.AuditOrganization,
		ResourceID:   org.ID,
		ResourceName: org.Name,
		Action:       action,
		Changes:      auditDiff(before, after),
	})
	return &managedOrganizationResponse{Body: after}, nil
}

// UpsertAppRequest creates or updates an app under an organization in the router's store.
type UpsertAppRequest struct {
	OrganizationID string `json:"organization_id" minLength:"1" doc:"The organization this app belongs to."`
	Name           string `json:"name" minLength:"1" doc:"The app's display name."`
}

// ManagedApp is an app record returned by the Management API.
type ManagedApp struct {
	ID             string    `json:"id"`
	OrganizationID string    `json:"organization_id"`
	Name           string    `json:"name"`
	CreatedAt      time.Time `json:"created_at"`
}

type upsertAppRequest struct {
	AppID string `path:"app_id" doc:"The app identifier."`
	Body  UpsertAppRequest
}

type managedAppResponse struct {
	Body ManagedApp
}

func (s *Server) upsertApp(ctx context.Context, request *upsertAppRequest) (*managedAppResponse, error) {
	if s.store == nil {
		return nil, notConfigured("apps are not available: this deployment has no database")
	}
	id := strings.TrimSpace(request.AppID)
	orgID := strings.TrimSpace(request.Body.OrganizationID)
	name := strings.TrimSpace(request.Body.Name)
	if id == "" || orgID == "" || name == "" {
		return nil, invalidRequest("app_id, organization_id and name are required")
	}
	if _, err := s.store.Organizations.Get(ctx, orgID); errors.Is(err, store.ErrNoOrganization) {
		return nil, APIError{Type: ErrorTypeInvalidRequest, Code: codeValidationFailed,
			Message: fmt.Sprintf("the organization with ID %q does not exist (body.organization_id)", quote.Value(orgID))}
	} else if err != nil {
		return nil, err
	}
	var before *ManagedApp
	if existing, err := s.store.Apps.Get(ctx, id); err == nil {
		before = &ManagedApp{
			ID:             existing.ID,
			OrganizationID: existing.OrganizationID,
			Name:           existing.Name,
			CreatedAt:      existing.CreatedAt,
		}
	} else if !errors.Is(err, store.ErrNoApp) {
		return nil, err
	}
	app := store.App{
		ID:             id,
		OrganizationID: orgID,
		Name:           name,
	}
	if err := s.store.Apps.Upsert(ctx, &app); err != nil {
		return nil, err
	}
	if s.policies != nil {
		s.policies.DropOrganization(app.OrganizationID, app.ID)
	}
	after := ManagedApp{
		ID:             app.ID,
		OrganizationID: app.OrganizationID,
		Name:           app.Name,
		CreatedAt:      app.CreatedAt,
	}
	action := store.AuditCreated
	if before != nil {
		action = store.AuditUpdated
	}
	s.auditAs(ctx, app.ID, auditRecord{
		ResourceType: store.AuditApp,
		ResourceID:   app.ID,
		ResourceName: app.Name,
		Action:       action,
		Changes:      auditDiff(before, after),
	})
	return &managedAppResponse{Body: after}, nil
}

// registerManage declares the management API's own operations, which take a management JWT.
func (s *Server) registerManage(route *apirouting.Router) {
	manageErrs := []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound}
	route.Get("/status", apirouting.LegacyHumaController(huma.Operation{
		OperationID: "getManageStatus",
		Summary:     "Check a management call gets through",
		Description: "Answers who the call is from, as verified from the management JWT's claims, and changes nothing. " +
			"On a deployment with no manage keys configured, every management operation answers 400 `not_configured`.\n\n" +
			"Stream staff only: requires a management JWT with scope `manage`.",
		Tags:      []string{staffTag},
		Security:  manageSecurity,
		Responses: map[string]*huma.Response{"200": {Description: "Who the call is from"}},
		Errors:    manageErrs,
	}, s.getManageStatus))
	route.Put("/organizations/{organization_id}", apirouting.LegacyHumaController(huma.Operation{
		OperationID: "upsertOrganization",
		Summary:     "Create or update an organization",
		Description: "Upserts an organization's name and billing tier in the router's store and invalidates cached tier policy.\n\n" +
			"Stream staff only: requires a management JWT with scope `manage`.",
		Tags:      []string{staffTag},
		Security:  manageSecurity,
		Responses: map[string]*huma.Response{"200": {Description: "The organization"}},
		Errors:    manageErrs,
	}, s.upsertOrganization))
	route.Put("/apps/{app_id}", apirouting.LegacyHumaController(huma.Operation{
		OperationID: "upsertApp",
		Summary:     "Create or update an app",
		Description: "Upserts an app's organization ownership and name in the router's store.\n\n" +
			"Stream staff only: requires a management JWT with scope `manage`.",
		Tags:      []string{staffTag},
		Security:  manageSecurity,
		Responses: map[string]*huma.Response{"200": {Description: "The app"}},
		Errors:    manageErrs,
	}, s.upsertApp))
}
