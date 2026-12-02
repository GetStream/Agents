package api

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
	"github.com/GetStream/Vision-Agents/acceleration/internal/usage"
)

// ManagedOrganization is what the router keeps of an organization: what Stream last said of
// it. The gateway sends it on every agent.sync, so work no request carries (a sweep, a
// campaign, a webhook) knows the organization's tier.
type ManagedOrganization struct {
	OrganizationId string     `json:"organization_id"`
	Name           string     `json:"name" doc:"The name the dashboard gave it, empty for an organization only Stream's sync or a request named."`
	Tier           string     `json:"tier" doc:"The tier Stream last sent, an opaque string; empty when none was ever sent."`
	TierSeenAt     *time.Time `json:"tier_seen_at,omitempty" doc:"When the tier was last sent. A tier sent with an earlier time than this one does not replace it."`
	KycVerified    *bool      `json:"kyc_verified,omitempty" doc:"Whether the organization passed KYC, as Stream last said. Absent when it never said."`
}

func (*ManagedOrganization) TransformSchema(_ huma.Registry, schema *huma.Schema) *huma.Schema {
	schema.Description = "An organization as the router keeps it: its tier and KYC status, as Stream last sent them."
	return schema
}

// ManagedOrganizationInput is what Stream says of an organization.
type ManagedOrganizationInput struct {
	Tier        string `json:"tier,omitempty" maxLength:"64" doc:"The organization's tier. Left out or empty, the tier stays as it is."`
	KycVerified *bool  `json:"kyc_verified,omitempty" doc:"Whether the organization passed KYC. Left out or null, it stays as it is."`
}

// ManagedApp is the organization an app belongs to.
type ManagedApp struct {
	AppId          string `json:"app_id"`
	OrganizationId string `json:"organization_id"`
}

// ManagedAppInput is the organization an app belongs to, as Stream says.
type ManagedAppInput struct {
	OrganizationId string `json:"organization_id" minLength:"1" maxLength:"255" doc:"The organization the app belongs to. An app named under another one moves to this one."`
}

type managedOrganizationRequest struct {
	OrganizationId string `path:"organization_id"`
}

type putManagedOrganizationRequest struct {
	OrganizationId string `path:"organization_id"`
	Body           ManagedOrganizationInput
}

type managedOrganizationResponse struct {
	Body ManagedOrganization
}

type putManagedAppRequest struct {
	AppId string `path:"app_id"`
	Body  ManagedAppInput
}

type managedAppResponse struct {
	Body ManagedApp
}

// checkManagedID refuses an id the usage records could not carry, named by field.
func checkManagedID(field, id string) error {
	if problem := usage.IDProblem(id); problem != "" {
		return invalidRequest(fmt.Sprintf("%s %s", field, problem))
	}
	return nil
}

func (s *Server) putManagedOrganization(ctx context.Context, request *putManagedOrganizationRequest) (*managedOrganizationResponse, error) {
	if err := checkManagedID("organization_id", request.OrganizationId); err != nil {
		return nil, err
	}
	if err := s.store.Organizations.Sync(ctx, request.OrganizationId, request.Body.Tier, request.Body.KycVerified, time.Now()); err != nil {
		return nil, err
	}
	return s.managedOrganization(ctx, request.OrganizationId)
}

func (s *Server) getManagedOrganization(ctx context.Context, request *managedOrganizationRequest) (*managedOrganizationResponse, error) {
	if err := checkManagedID("organization_id", request.OrganizationId); err != nil {
		return nil, err
	}
	return s.managedOrganization(ctx, request.OrganizationId)
}

func (s *Server) managedOrganization(ctx context.Context, organizationID string) (*managedOrganizationResponse, error) {
	state, found, err := s.store.Organizations.State(ctx, organizationID)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, notFound(fmt.Sprintf("organization %q is not known to this router", organizationID))
	}
	return &managedOrganizationResponse{Body: ManagedOrganization{
		OrganizationId: state.ID, Name: state.Name, Tier: state.Tier, TierSeenAt: state.TierSeenAt, KycVerified: state.KYCVerified,
	}}, nil
}

func (s *Server) putManagedApp(ctx context.Context, request *putManagedAppRequest) (*managedAppResponse, error) {
	if err := checkManagedID("app_id", request.AppId); err != nil {
		return nil, err
	}
	if err := checkManagedID("organization_id", request.Body.OrganizationId); err != nil {
		return nil, err
	}
	if err := s.store.AppOrganizations.Upsert(ctx, &store.AppOrganization{AppID: request.AppId, OrganizationID: request.Body.OrganizationId}); err != nil {
		return nil, err
	}
	return &managedAppResponse{Body: ManagedApp{AppId: request.AppId, OrganizationId: request.Body.OrganizationId}}, nil
}

// registerManagedOrganizations declares the organization and app upsert the gateway calls on
// agent.sync (auth-refactor T1). They take today's manage key; T3 moves them to a manage JWT.
// Neither is audited: they are a sync Stream runs on every agent.sync, not a person's change.
func (s *Server) registerManagedOrganizations(api huma.API) {
	errs := []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusNotFound}
	staffOnly := "\n\nStream staff only: it needs the manage key."
	register(api, huma.Operation{
		OperationID: "putManagedOrganization",
		Method:      http.MethodPut,
		Path:        "/v1/manage/organizations/{organization_id}",
		Summary:     "Record an organization's tier and KYC status",
		Description: "Records what Stream says of an organization, creating it when the router never " +
			"heard of it. A field left out stays as it is. Stream's gateway calls this on every " +
			"agent.sync, and the dashboard when staff change the KYC status." + staffOnly,
		Tags:      []string{staffTag},
		Security:  manageSecurity,
		Responses: map[string]*huma.Response{"200": {Description: "The organization as the router now keeps it"}},
		Errors:    errs,
	}, s.putManagedOrganization)
	register(api, huma.Operation{
		OperationID: "getManagedOrganization",
		Method:      http.MethodGet,
		Path:        "/v1/manage/organizations/{organization_id}",
		Summary:     "Read an organization's tier and KYC status",
		Description: "Answers what the router keeps of an organization, or 404 for one it never heard of." + staffOnly,
		Tags:        []string{staffTag},
		Security:    manageSecurity,
		Responses:   map[string]*huma.Response{"200": {Description: "The organization"}},
		Errors:      errs,
	}, s.getManagedOrganization)
	register(api, huma.Operation{
		OperationID: "putManagedApp",
		Method:      http.MethodPut,
		Path:        "/v1/manage/apps/{app_id}",
		Summary:     "Record the organization an app belongs to",
		Description: "Records that an app belongs to an organization, creating either when the router " +
			"never heard of it, and moving an app named under another organization to this one. " +
			"Stream's gateway calls this on every agent.sync." + staffOnly,
		Tags:      []string{staffTag},
		Security:  manageSecurity,
		Responses: map[string]*huma.Response{"200": {Description: "The app and its organization"}},
		Errors:    errs,
	}, s.putManagedApp)
}
