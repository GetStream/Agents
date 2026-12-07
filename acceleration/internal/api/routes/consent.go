package routes

import (
	"net/http"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/routing"
)

// ConsentHandlers wires browser-facing OAuth consent and metadata endpoints.
type ConsentHandlers struct {
	ServeLaunch         http.HandlerFunc
	HandOffLaunch       http.HandlerFunc
	FinishConsent       http.HandlerFunc
	ServeClientMetadata http.HandlerFunc
}

// Consent registers browser OAuth consent launch, callback, and client metadata
// routes without Router API or Management API JWT auth.
func Consent(route *routing.Router, d *Deps) {
	h := d.Consent
	route.Middleware(d.RequestLog).Group(func(route *routing.Router) {
		// The callback is the redirect URI each OAuth provider has on file, so its path
		// keeps /v1 whatever version the API is on.
		route.Prefix("/v1/agents/connectors/oauth").Group(func(route *routing.Router) {
			route.Get("/launch/{id}", routing.HTTP(h.ServeLaunch)).Name("GetConnectorLaunchPage")
			route.Post("/launch/{id}", routing.HTTP(h.HandOffLaunch)).Name("HandOffConnectorLaunch")
			route.Get("/callback", routing.HTTP(h.FinishConsent)).Name("FinishConnectorConsent")
		})
		route.Get("/.well-known/oauth-client-metadata", routing.HTTP(h.ServeClientMetadata)).Name("GetConnectorClientMetadata")
	})
}
