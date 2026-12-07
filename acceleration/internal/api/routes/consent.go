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
		// The consent paths keep /v1 whatever version the API is on (see ConnectorCallbackPath).
		route.Get(ConnectorLaunchPath+"{id}", routing.HTTP(h.ServeLaunch)).Name("GetConnectorLaunchPage")
		route.Post(ConnectorLaunchPath+"{id}", routing.HTTP(h.HandOffLaunch)).Name("HandOffConnectorLaunch")
		route.Get(ConnectorCallbackPath, routing.HTTP(h.FinishConsent)).Name("FinishConnectorConsent")
		route.Get(ConnectorClientMetadataPath, routing.HTTP(h.ServeClientMetadata)).Name("GetConnectorClientMetadata")
	})
}
