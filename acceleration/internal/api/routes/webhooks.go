package routes

import (
	"net/http"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/routing"
)

// WebhookHandlers wires inbound vendor and platform webhook endpoints.
type WebhookHandlers struct {
	AnswerPhoneCall            http.HandlerFunc
	ReceiveCallStatus          http.HandlerFunc
	ReceiveCallMachine         http.HandlerFunc
	ReceiveCallEvent           http.HandlerFunc
	ReceiveTelnyxCall          http.HandlerFunc
	ReceiveTelnyxEvent         http.HandlerFunc
	ReceiveTwilioCall          http.HandlerFunc
	ReceiveTwilioEvent         http.HandlerFunc
	ReceiveDLCReport           http.HandlerFunc
	ReceiveMessageEvent        http.HandlerFunc
	ReceiveChatInbound         http.HandlerFunc
	ReceiveConnectorEvent      http.HandlerFunc
	ReceiveProviderAppEvent    http.HandlerFunc
	AnswerProviderAppHandshake http.HandlerFunc
	ReceiveConnectionEvent     http.HandlerFunc
	ReceiveChannelMessage      http.HandlerFunc
}

// Webhooks registers inbound webhook routes (Stream, Twilio, Telnyx, channels,
// connectors, MCP events, 10DLC). Webhooks do not use Router API or Management
// API JWT auth; each handler verifies its own vendor signature or path token.
func Webhooks(route *routing.Router, d *Deps) {
	h := d.Webhooks
	route.Prefix("/v1").Middleware(d.RequestLog).Group(func(route *routing.Router) {
		route.Prefix("/phone").Group(func(route *routing.Router) {
			route.Match([]string{http.MethodGet, http.MethodPost}, "/answer/{token}", routing.HTTP(h.AnswerPhoneCall)).Name("PhoneAnswer")
			route.Post("/status/{token}", routing.HTTP(h.ReceiveCallStatus)).Name("ReceiveCallStatus")
			route.Post("/machine/{token}", routing.HTTP(h.ReceiveCallMachine)).Name("ReceiveCallMachine")

			route.Prefix("/hooks").Group(func(route *routing.Router) {
				route.Post("/stream", routing.HTTP(h.ReceiveCallEvent)).Name("PhoneHook")
				route.Post("/stream/{app}", routing.HTTP(h.ReceiveCallEvent)).Name("PhoneHook")
				route.Post("/telnyx", routing.HTTP(h.ReceiveTelnyxCall)).Name("ReceiveTelnyxCall")
				route.Post("/telnyx/events", routing.HTTP(h.ReceiveTelnyxEvent)).Name("ReceiveTelnyxEvent")
				route.Post("/twilio", routing.HTTP(h.ReceiveTwilioCall)).Name("ReceiveTwilioCall")
				route.Post("/twilio/events", routing.HTTP(h.ReceiveTwilioEvent)).Name("ReceiveTwilioEvent")
				route.Post("/10dlc", routing.HTTP(h.ReceiveDLCReport)).Name("ReceiveDLCReport")
			})
		})

		route.Prefix("/chat").Group(func(route *routing.Router) {
			route.Post("/hooks/stream", routing.HTTP(h.ReceiveMessageEvent)).Name("ChatHook")
			route.Post("/hooks/stream/{app}", routing.HTTP(h.ReceiveMessageEvent)).Name("ChatHook")
			route.Post("/internal/messages", routing.HTTP(h.ReceiveChatInbound)).Name("ReceiveChatDelivery")
		})

		route.Prefix("/agents").Group(func(route *routing.Router) {
			route.Post("/connectors/events/{connector_id}", routing.HTTP(h.ReceiveConnectorEvent)).Name("ReceiveConnectorEvent")
			route.Get("/channels/hooks/{token}", routing.HTTP(h.ReceiveChannelMessage)).Name("VerifyChannelHook")
			route.Post("/channels/hooks/{token}", routing.HTTP(h.ReceiveChannelMessage)).Name("ReceiveChannelMessage")
		})

		route.Prefix("/connectors").Group(func(route *routing.Router) {
			route.Post("/events/{connector_id}/{provider_app_id}", routing.HTTP(h.ReceiveProviderAppEvent)).Name("ReceiveProviderAppEvent")
			route.Get("/events/{connector_id}/{provider_app_id}", routing.HTTP(h.AnswerProviderAppHandshake)).Name("AnswerProviderAppHandshake")
			route.Post("/mcp-events/{token}", routing.HTTP(h.ReceiveConnectionEvent)).Name("ReceiveConnectionEvent")
		})
	})
}
