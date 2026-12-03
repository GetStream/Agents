// Package routes mounts all HTTP and Huma route groups with their group-scoped
// authentication middleware.
package routes

import (
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"

	apiauth "github.com/GetStream/Vision-Agents/acceleration/internal/api/auth"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/humabind"
	"github.com/GetStream/Vision-Agents/acceleration/internal/auth"
)

// PublicHandlers registers unauthenticated liveness routes (GET /health).
type PublicHandlers struct {
	WrapHTTP func(http.Handler) http.Handler
	Register func(api *humabind.API)
}

// MountPublic mounts public unauthenticated routes on api.
func MountPublic(api *humabind.API, h PublicHandlers) {
	pub := api.Group()
	if h.WrapHTTP != nil {
		pub.UseMiddleware(wrapHumaHTTP(h.WrapHTTP))
	}
	if h.Register != nil {
		h.Register(pub)
	}
}

// RouterAPIHandlers registers Router API operations and hand-written streaming/WebSocket routes.
type RouterAPIHandlers struct {
	// RegisterGuests registers POST /v1/agents/guests (allows unauthenticated callers).
	RegisterGuests func(api *humabind.API)
	// RegisterApp registers all authenticated Router API Huma operations.
	RegisterApp func(api *humabind.API)
	// RegisterClientSockets registers client-accessible WebSocket routes.
	RegisterClientSockets func(r chi.Router)
	// RegisterServerStreams registers server-only WebSocket and streaming HTTP routes.
	RegisterServerStreams func(r chi.Router)
}

// MountRouterAPI mounts Router API routes with per-controller and group-level authentication.
func MountRouterAPI(api *humabind.API, r chi.Router, appAuth *apiauth.AppAuth, h RouterAPIHandlers) {
	if h.RegisterGuests != nil {
		guests := api.Group()
		guests.UseMiddleware(apiauth.AllowAnonymous(appAuth))
		h.RegisterGuests(guests)
	}
	if h.RegisterApp != nil {
		app := api.Group()
		app.UseMiddleware(apiauth.RequireApp(appAuth))
		h.RegisterApp(app)
	}
	if h.RegisterClientSockets != nil {
		r.Group(func(sr chi.Router) {
			sr.Use(apiauth.RequireAppHTTP(appAuth))
			h.RegisterClientSockets(sr)
		})
	}
	if h.RegisterServerStreams != nil {
		r.Group(func(sr chi.Router) {
			sr.Use(apiauth.RequireAppHTTP(appAuth))
			sr.Use(apiauth.ServerOnly(appAuth))
			h.RegisterServerStreams(sr)
		})
	}
}

// ManageAPIHandlers registers Management API operations split by scope.
type ManageAPIHandlers struct {
	// RegisterActivity registers activity read endpoints (scope: manage or activity:read).
	RegisterActivity func(api *humabind.API)
	// RegisterAdmin registers all other management endpoints (scope: manage).
	RegisterAdmin func(api *humabind.API)
}

// MountManageAPI mounts Management API routes under /v1/manage with scope-checked JWT auth.
func MountManageAPI(api *humabind.API, manageAuth *apiauth.ManageAuth, h ManageAPIHandlers) {
	if h.RegisterActivity != nil {
		activity := api.Group()
		activity.UseMiddleware(apiauth.RequireManage(manageAuth, auth.ScopeManage, auth.ScopeActivityRead))
		h.RegisterActivity(activity)
	}
	if h.RegisterAdmin != nil {
		admin := api.Group()
		admin.UseMiddleware(apiauth.RequireManage(manageAuth, auth.ScopeManage))
		h.RegisterAdmin(admin)
	}
}

// MountWebhooks mounts inbound webhook routes (Stream, Twilio, Telnyx, channels, connectors,
// MCP events, DLC) without Router API or Management API auth middleware.
func MountWebhooks(r chi.Router, wrap func(http.Handler) http.Handler, register func(chi.Router)) {
	if register == nil {
		return
	}
	r.Group(func(sr chi.Router) {
		if wrap != nil {
			sr.Use(wrap)
		}
		register(sr)
	})
}

// MountConsent mounts OAuth consent launch, callback, and client metadata routes without
// Router API or Management API auth middleware.
func MountConsent(r chi.Router, wrap func(http.Handler) http.Handler, register func(chi.Router)) {
	if register == nil {
		return
	}
	r.Group(func(sr chi.Router) {
		if wrap != nil {
			sr.Use(wrap)
		}
		register(sr)
	})
}

// MountPeers mounts node-to-node peer routes without Router API or Management API auth middleware.
func MountPeers(r chi.Router, wrap func(http.Handler) http.Handler, register func(chi.Router)) {
	if register == nil {
		return
	}
	r.Group(func(sr chi.Router) {
		if wrap != nil {
			sr.Use(wrap)
		}
		register(sr)
	})
}

func wrapHumaHTTP(mw func(http.Handler) http.Handler) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		r, w := humachi.Unwrap(ctx)
		mw(http.HandlerFunc(func(w2 http.ResponseWriter, r2 *http.Request) {
			next(humachi.NewContext(ctx.Operation(), r2, w2))
		})).ServeHTTP(w, r)
	}
}
