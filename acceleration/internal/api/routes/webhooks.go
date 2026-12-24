package routes

import (
	"net/http"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/channels"
	"github.com/GetStream/Vision-Agents/acceleration/internal/chat"
	"github.com/GetStream/Vision-Agents/acceleration/internal/dlc"
	"github.com/GetStream/Vision-Agents/acceleration/internal/mcpevents"
	"github.com/GetStream/Vision-Agents/acceleration/internal/phone"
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
	ReceiveOAuthClientEvent    http.HandlerFunc
	AnswerOAuthClientHandshake http.HandlerFunc
	ReceiveConnectionEvent     http.HandlerFunc
	ReceiveChannelMessage      http.HandlerFunc
}

// Webhooks registers inbound webhook routes (Stream, Twilio, Telnyx, channels,
// connectors, MCP events, 10DLC). Webhooks do not use Router API or Management
// API JWT auth; each handler verifies its own vendor signature or path token.
func Webhooks(route *routing.Router, d *Deps) {
	h := d.Webhooks
	route.Middleware(d.RequestLog).Group(func(route *routing.Router) {
		route.Match([]string{http.MethodGet, http.MethodPost}, "/phone/answer/{token}", routing.HTTP(h.AnswerPhoneCall)).Name("PhoneAnswer")
		route.Post("/phone/status/{token}", routing.HTTP(h.ReceiveCallStatus)).Name("ReceiveCallStatus")
		route.Post("/phone/machine/{token}", routing.HTTP(h.ReceiveCallMachine)).Name("ReceiveCallMachine")

		route.Post(Unversioned(phone.CallHookPath), routing.HTTP(h.ReceiveCallEvent)).Name("PhoneHook")
		route.Post(Unversioned(phone.CallHookPath)+"/{app}", routing.HTTP(h.ReceiveCallEvent)).Name("PhoneHook")
		route.Post(TelnyxCallHookPath, routing.HTTP(h.ReceiveTelnyxCall)).Name("ReceiveTelnyxCall")
		route.Post(TelnyxEventsHookPath, routing.HTTP(h.ReceiveTelnyxEvent)).Name("ReceiveTelnyxEvent")
		route.Post(Unversioned(phone.TwilioCallHookPath), routing.HTTP(h.ReceiveTwilioCall)).Name("ReceiveTwilioCall")
		route.Post(TwilioEventsHookPath, routing.HTTP(h.ReceiveTwilioEvent)).Name("ReceiveTwilioEvent")
		route.Post(Unversioned(dlc.HookPath), routing.HTTP(h.ReceiveDLCReport)).Name("ReceiveDLCReport")

		route.Post(Unversioned(chat.MessageHookPath), routing.HTTP(h.ReceiveMessageEvent)).Name("ChatHook")
		route.Post(Unversioned(chat.MessageHookPath)+"/{app}", routing.HTTP(h.ReceiveMessageEvent)).Name("ChatHook")
		route.Post(ChatInboundPath, routing.HTTP(h.ReceiveChatInbound)).Name("ReceiveChatDelivery")

		route.Post(ConnectorEventsPath+"{connector_id}", routing.HTTP(h.ReceiveConnectorEvent)).Name("ReceiveConnectorEvent")
		route.Get(Unversioned(channels.HookPath)+"{token}", routing.HTTP(h.ReceiveChannelMessage)).Name("VerifyChannelHook")
		route.Post(Unversioned(channels.HookPath)+"{token}", routing.HTTP(h.ReceiveChannelMessage)).Name("ReceiveChannelMessage")

		route.Post(ProviderAppEventsPath+"{connector_id}/{provider_app_id}", routing.HTTP(h.ReceiveProviderAppEvent)).Name("ReceiveProviderAppEvent")
		route.Get(ProviderAppEventsPath+"{connector_id}/{provider_app_id}", routing.HTTP(h.AnswerProviderAppHandshake)).Name("AnswerProviderAppHandshake")
		route.Post(ProviderAppEventsPath+"{connector_id}"+OAuthClientEventsSegment+"{events_id}", routing.HTTP(h.ReceiveOAuthClientEvent)).Name("ReceiveOAuthClientEvent")
		route.Get(ProviderAppEventsPath+"{connector_id}"+OAuthClientEventsSegment+"{events_id}", routing.HTTP(h.AnswerOAuthClientHandshake)).Name("AnswerOAuthClientHandshake")
		route.Post(Unversioned(mcpevents.Path)+"{token}", routing.HTTP(h.ReceiveConnectionEvent)).Name("ReceiveConnectionEvent")
	})
}
