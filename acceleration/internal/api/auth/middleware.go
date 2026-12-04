// Package auth provides per-group HTTP and Huma authentication/authorization middleware
// for the Router API and Management API.
package auth

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/humabind"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reqctx"
	"github.com/GetStream/Vision-Agents/acceleration/internal/auth"
)

type humaNextKey struct{}

type humaContinuation struct {
	op   *huma.Operation
	next func(huma.Context)
}

// AppAuth configures Router API authentication and authorization middleware for Huma groups
// and hand-written HTTP/WebSocket routes.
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
}

// RequireApp returns Huma middleware that authenticates Router API requests and enforces
// server-side-only access on operations without x-client-accessible: true.
func RequireApp(a *AppAuth) func(huma.Context, func(huma.Context)) {
	wrapped := a.WrapHTTP(false, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cont := r.Context().Value(humaNextKey{}).(humaContinuation)
		if a.OnOperation != nil {
			a.OnOperation(r.Context(), cont.op)
		}
		if _, ok := reqctx.CustomerFrom(r.Context()); !ok {
			a.RefuseUnauthenticated(w, r)
			return
		}
		if !isClientAccessible(cont.op) && a.RefuseClientSide(w, r) {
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

// AllowAnonymous returns Huma middleware that authenticates credentials when present, and
// otherwise lets an unauthenticated caller proceed (for POST /v1/agents/guests).
func AllowAnonymous(a *AppAuth) func(huma.Context, func(huma.Context)) {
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

// RequireAppHTTP returns HTTP middleware for hand-written Router API routes (WebSockets and
// streaming endpoints).
func RequireAppHTTP(a *AppAuth) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return a.WrapHTTP(false, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if _, ok := reqctx.CustomerFrom(r.Context()); !ok {
				a.RefuseUnauthenticated(w, r)
				return
			}
			next.ServeHTTP(w, r)
		}))
	}
}

// ServerOnly returns HTTP middleware that rejects authenticated non-server-side callers with
// 403 server_side_only.
func ServerOnly(a *AppAuth) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if a.RefuseClientSide(w, r) {
				return
			}
			next.ServeHTTP(w, r)
		})
	}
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

// RequireManage returns Huma middleware that verifies a Management API HS256 JWT and checks
// that its scope is in allowedScopes.
func RequireManage(m *ManageAuth, allowedScopes ...string) func(huma.Context, func(huma.Context)) {
	dispatch := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cont := r.Context().Value(humaNextKey{}).(humaContinuation)
		if m == nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"type":"invalid_request","code":"not_configured","message":"The management API is turned off because no manage keys are set. Set ROUTER_AUTH_MANAGE_KEYS on the router to turn it on."}}` + "\n"))
			return
		}
		if m.OnOperation != nil {
			m.OnOperation(r.Context(), cont.op)
		}
		if m.Authenticator == nil {
			m.WriteError(w, r, auth.ErrManageDisabled)
			return
		}
		principal, err := m.Authenticator.AuthenticateManage(r.Context(), r, allowedScopes...)
		if err != nil {
			m.WriteError(w, r, err)
			return
		}
		enriched := r.Context()
		if m.OnAuthenticated != nil {
			enriched, err = m.OnAuthenticated(enriched, principal)
			if err != nil {
				m.WriteError(w, r, err)
				return
			}
		}
		cont.next(humachi.NewContext(cont.op, r.WithContext(enriched), w))
	})
	var wrapped http.Handler = dispatch
	if m != nil && m.WrapHTTP != nil {
		wrapped = m.WrapHTTP(dispatch)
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
