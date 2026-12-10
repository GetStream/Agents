// Package auth provides routing.Middleware implementations for Router API and
// Management API authentication and authorization.
package auth

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/humabind"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reqctx"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/auth"
)

type humaNextKey struct{}

type humaContinuation struct {
	op   *huma.Operation
	next func(huma.Context)
}

// AppAuth configures Router API authentication and authorization middleware for
// both Huma operations and hand-written HTTP/WebSocket routes.
type AppAuth struct {
	// WrapHTTP authenticates the request and checks its tenant and guest level before calling
	// next. A request with no credentials may still pass through AuthenticateAnonymous when
	// allowAnonymous is true.
	WrapHTTP func(allowAnonymous bool, next http.Handler) http.Handler
	// OnOperation records the matched Huma operation name inside the request log context.
	OnOperation func(ctx context.Context, op *huma.Operation)
	// RefuseUnauthenticated writes a 401 error response for a request without an authenticated
	// tenant.
	RefuseUnauthenticated func(w http.ResponseWriter, r *http.Request)
	// RefuseClientSide writes a 403 server_side_only error and returns true when the request
	// is authenticated as a non-server-side caller.
	RefuseClientSide func(w http.ResponseWriter, r *http.Request) bool
	// RefuseWithoutPermission refuses an end-user device that lacks the permissions of operation.
	// It writes a 403 permission_denied and returns true.
	RefuseWithoutPermission func(w http.ResponseWriter, r *http.Request, operation string) bool
}

// RequireApp authenticates Router API requests and (on Huma operations) enforces
// server-side-only access unless x-client-accessible: true is declared.
type RequireApp struct {
	Auth *AppAuth
}

// Handle implements routing.Middleware for HTTP and WebSocket routes.
func (m RequireApp) Handle(next http.Handler) http.Handler {
	return m.Auth.WrapHTTP(false, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := reqctx.CustomerFrom(r.Context()); !ok {
			m.Auth.RefuseUnauthenticated(w, r)
			return
		}
		next.ServeHTTP(w, r)
	}))
}

// HumaMiddleware implements routing.HumaMiddleware for Huma operations.
func (m RequireApp) HumaMiddleware() func(huma.Context, func(huma.Context)) {
	a := m.Auth
	wrapped := a.WrapHTTP(false, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cont := r.Context().Value(humaNextKey{}).(humaContinuation)
		if a.OnOperation != nil {
			a.OnOperation(r.Context(), cont.op)
		}
		if _, ok := reqctx.CustomerFrom(r.Context()); !ok {
			a.RefuseUnauthenticated(w, r)
			return
		}
		if !isClientAccessible(cont.op) {
			if a.RefuseClientSide(w, r) {
				return
			}
		} else if a.RefuseWithoutPermission(w, r, cont.op.OperationID) {
			return
		}
		cont.next(humachi.NewContext(cont.op, r, w))
	}))
	return func(ctx huma.Context, next func(huma.Context)) {
		r, w := humachi.Unwrap(ctx)
		r = r.WithContext(context.WithValue(r.Context(), humaNextKey{}, humaContinuation{
			op:   ctx.Operation(),
			next: next,
		}))
		wrapped.ServeHTTP(w, r)
	}
}

// AllowAnonymous authenticates credentials when present and otherwise lets an
// unauthenticated caller proceed (for example, POST /v1/agents/guests).
type AllowAnonymous struct {
	Auth *AppAuth
}

// Handle implements routing.Middleware for HTTP routes.
func (m AllowAnonymous) Handle(next http.Handler) http.Handler {
	return m.Auth.WrapHTTP(true, next)
}

// HumaMiddleware implements routing.HumaMiddleware for Huma operations.
func (m AllowAnonymous) HumaMiddleware() func(huma.Context, func(huma.Context)) {
	a := m.Auth
	wrapped := a.WrapHTTP(true, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cont := r.Context().Value(humaNextKey{}).(humaContinuation)
		if a.OnOperation != nil {
			a.OnOperation(r.Context(), cont.op)
		}
		cont.next(humachi.NewContext(cont.op, r, w))
	}))
	return func(ctx huma.Context, next func(huma.Context)) {
		r, w := humachi.Unwrap(ctx)
		r = r.WithContext(context.WithValue(r.Context(), humaNextKey{}, humaContinuation{
			op:   ctx.Operation(),
			next: next,
		}))
		wrapped.ServeHTTP(w, r)
	}
}

// ServerOnly rejects authenticated non-server-side callers with 403 server_side_only.
type ServerOnly struct {
	Auth *AppAuth
}

// Handle implements routing.Middleware.
func (m ServerOnly) Handle(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if m.Auth.RefuseClientSide(w, r) {
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Permitted refuses an end-user device that lacks the permissions of Operation, for a route served
// by hand. On a socket it refuses before the upgrade.
type Permitted struct {
	Auth      *AppAuth
	Operation string
}

// Handle implements routing.Middleware.
func (m Permitted) Handle(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if m.Auth.RefuseWithoutPermission(w, r, m.Operation) {
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isClientAccessible(op *huma.Operation) bool {
	if op == nil || op.Extensions == nil {
		return false
	}
	ok, _ := op.Extensions[humabind.ClientAccessibleExtension].(bool)
	return ok
}

// ManageAuth configures Management API JWT authentication and scope enforcement.
type ManageAuth struct {
	Authenticator auth.ManageAuthenticator
	// WrapHTTP optionally wraps management requests in request logging.
	WrapHTTP func(next http.Handler) http.Handler
	// OnOperation records the matched Huma operation name inside the request log context.
	OnOperation func(ctx context.Context, op *huma.Operation)
	// OnAuthenticated validates optional actor claims and enriches the request context.
	OnAuthenticated func(ctx context.Context, principal auth.ManagePrincipal) (context.Context, error)
	// WriteError maps auth errors (ErrManageDisabled, ErrUnauthenticated, ErrForbidden) and
	// actor validation errors to the API error format.
	WriteError func(w http.ResponseWriter, r *http.Request, err error)
}

// RequireManage verifies a Management API HS256 JWT and checks that its scope is
// one of Scopes.
type RequireManage struct {
	Auth   *ManageAuth
	Scopes []string
}

func (m RequireManage) authenticate(w http.ResponseWriter, r *http.Request) (*http.Request, bool) {
	cfg := m.Auth
	if cfg == nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(apierr.ErrNoManagement.Status())
		_ = json.NewEncoder(w).Encode(apierr.ErrNoManagement)
		return nil, false
	}
	if cfg.Authenticator == nil {
		cfg.WriteError(w, r, auth.ErrManageDisabled)
		return nil, false
	}
	principal, err := cfg.Authenticator.AuthenticateManage(r.Context(), r, m.Scopes...)
	if err != nil {
		cfg.WriteError(w, r, err)
		return nil, false
	}
	enriched := r.Context()
	if cfg.OnAuthenticated != nil {
		enriched, err = cfg.OnAuthenticated(enriched, principal)
		if err != nil {
			cfg.WriteError(w, r, err)
			return nil, false
		}
	}
	return r.WithContext(enriched), true
}

// Handle implements routing.Middleware for HTTP management routes.
func (m RequireManage) Handle(next http.Handler) http.Handler {
	dispatch := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authed, ok := m.authenticate(w, r)
		if !ok {
			return
		}
		next.ServeHTTP(w, authed)
	})
	if m.Auth != nil && m.Auth.WrapHTTP != nil {
		return m.Auth.WrapHTTP(dispatch)
	}
	return dispatch
}

// HumaMiddleware implements routing.HumaMiddleware for Huma management operations.
func (m RequireManage) HumaMiddleware() func(huma.Context, func(huma.Context)) {
	dispatch := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cont := r.Context().Value(humaNextKey{}).(humaContinuation)
		if m.Auth != nil && m.Auth.OnOperation != nil {
			m.Auth.OnOperation(r.Context(), cont.op)
		}
		authed, ok := m.authenticate(w, r)
		if !ok {
			return
		}
		cont.next(humachi.NewContext(cont.op, authed, w))
	})
	var wrapped http.Handler = dispatch
	if m.Auth != nil && m.Auth.WrapHTTP != nil {
		wrapped = m.Auth.WrapHTTP(dispatch)
	}
	return func(ctx huma.Context, next func(huma.Context)) {
		r, w := humachi.Unwrap(ctx)
		r = r.WithContext(context.WithValue(r.Context(), humaNextKey{}, humaContinuation{
			op:   ctx.Operation(),
			next: next,
		}))
		wrapped.ServeHTTP(w, r)
	}
}

var (
	_ routing.Middleware     = RequireApp{}
	_ routing.HumaMiddleware = RequireApp{}
	_ routing.Middleware     = AllowAnonymous{}
	_ routing.HumaMiddleware = AllowAnonymous{}
	_ routing.Middleware     = ServerOnly{}
	_ routing.Middleware     = Permitted{}
	_ routing.Middleware     = RequireManage{}
	_ routing.HumaMiddleware = RequireManage{}
)
