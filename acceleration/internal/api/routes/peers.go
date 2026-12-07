package routes

import (
	"net/http"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/routing"
)

// PeerHandlers wires node-to-node internal peer forwarding endpoints.
type PeerHandlers struct {
	DeliverScheduled  http.HandlerFunc
	AnswerChatInbound http.HandlerFunc
	AcceptTask        http.HandlerFunc
	AnswerThreadTurn  http.HandlerFunc
	EndUnanswered     http.HandlerFunc
	TellMachine       http.HandlerFunc
}

// Peers registers node-to-node internal forwarding routes under /internal.
// Peer requests are authenticated at the transport layer by node.Serve.
func Peers(route *routing.Router, d *Deps) {
	h := d.Peers
	route.Prefix("/internal").Middleware(d.RequestLog).Group(func(route *routing.Router) {
		route.Post("/scheduled-tasks/deliver", routing.HTTP(h.DeliverScheduled)).Name("ScheduledTaskDeliver")
		route.Post("/chat-inbound/answer", routing.HTTP(h.AnswerChatInbound)).Name("ChatInboundAnswer")
		route.Post("/tasks/enqueue", routing.HTTP(h.AcceptTask)).Name("InternalTaskEnqueue")
		route.Post("/events/dispatch", routing.HTTP(h.AcceptTask)).Name("InternalEventDispatch")
		route.Post("/thread/answer", routing.HTTP(h.AnswerThreadTurn)).Name("ThreadTurnAnswer")
		route.Post("/phone/end-unanswered", routing.HTTP(h.EndUnanswered)).Name("PhoneEndUnanswered")
		route.Post("/phone/machine", routing.HTTP(h.TellMachine)).Name("PhoneMachine")
	})
}
