package api

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

// ConsentRoutes serves, through next, the browser routes of a connector consent and nothing
// else: the launch page and its hand-off, the provider's callback and the router's OAuth
// client metadata document. Every other request is the router's 404.
//
// next is the router's whole handler (Server.Handler), so a consent served here goes through
// the same middleware as one served on ROUTER_ADDR. The router serves both until the routes
// move to this listener alone (consent_addr).
func ConsentRoutes(next http.Handler) http.Handler {
	mux := chi.NewRouter()
	mux.NotFound(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, notFound("no such route"))
	})
	mux.MethodNotAllowed(methodNotAllowed)
	for _, pattern := range ConsentPatterns() {
		mux.Handle(pattern, next)
	}
	return mux
}

// ConsentPatterns are the method and path of each route ConsentRoutes serves.
func ConsentPatterns() []string {
	return []string{
		"GET " + connectorLaunchPath + "{id}",
		"POST " + connectorLaunchPath + "{id}",
		"GET " + ConnectorCallbackPath,
		"GET " + ConnectorClientMetadataPath,
	}
}
