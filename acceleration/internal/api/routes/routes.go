// Package routes groups the router's hand-mounted HTTP routes by who reaches them, so each
// group can move to its own listener or authentication without hunting through one list:
//
//   - MountRouterAPI: the customer API served by hand (sockets, streams, uploads, exports), next
//     to the operations the OpenAPI document declares.
//   - MountPeers: routes one router node calls on another; never a customer.
//   - MountWebhooks: what providers (phone, chat, connectors, channels) call, each proving
//     itself with a signature or a token in the path rather than a customer credential.
//   - MountConsent: the browser routes of a connector consent, which the consent listener
//     serves on an address of its own (ROUTER_CONSENT_ADDR) as well as the router's.
//
// The operations declared in Go (internal/api's newAPI: the customer API and the manage API)
// are one OpenAPI document mounted by the API itself; they split into a router and a manage
// mount when the manage API moves to its own credential (auth-refactor T3).
package routes

import "net/http"

// Route is one hand-mounted route: a method and path pattern, the operation it is named as in
// the access log, and its handler.
type Route struct {
	Pattern string
	Name    string
	Handler http.HandlerFunc
}

// Mount adds one route to the router's mux, naming its operation as it is served.
type Mount func(pattern, name string, handler http.HandlerFunc)

// MountRouterAPI mounts the customer routes served by hand.
func MountRouterAPI(mount Mount, routes ...Route) { mountAll(mount, routes) }

// MountPeers mounts the routes router nodes call on each other.
func MountPeers(mount Mount, routes ...Route) { mountAll(mount, routes) }

// MountWebhooks mounts the routes providers call.
func MountWebhooks(mount Mount, routes ...Route) { mountAll(mount, routes) }

// MountConsent mounts the browser routes of a connector consent.
func MountConsent(mount Mount, routes ...Route) { mountAll(mount, routes) }

func mountAll(mount Mount, routes []Route) {
	for _, route := range routes {
		mount(route.Pattern, route.Name, route.Handler)
	}
}
