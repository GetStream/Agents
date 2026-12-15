// Package routes declares every HTTP and Huma route surface of the router,
// one file per routing type:
//
//   - public.go:   unauthenticated liveness routes (/health)
//   - api.go:      customer Router API (Huma operations, WebSockets, streams)
//   - manage.go:   Stream staff Management API (/v1/manage/*)
//   - webhooks.go: inbound vendor and platform webhooks
//   - consent.go:  browser OAuth consent and client metadata routes
//   - peers.go:    node-to-node internal peer forwarding routes
package routes

import (
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/routing"
)

// Public registers unauthenticated liveness routes (GET /health).
func Public(route *routing.Router, d *Deps) {
	route.Middleware(d.RequestLog, routing.HumaMiddlewareFunc(d.NameOperation)).Group(func(route *routing.Router) {
		route.Get("/health", d.Health)
	})
}
