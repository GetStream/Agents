package routes

import (
	"net/http"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks/shardroute"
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

// Peers registers node-to-node internal forwarding routes, whose paths all start with /internal.
// Peer requests are authenticated at the transport layer by node.Serve.
func Peers(route *routing.Router, d *Deps) {
	h := d.Peers
	route.Middleware(d.RequestLog).Group(func(route *routing.Router) {
		route.Post(ScheduledPeerPath, routing.HTTP(h.DeliverScheduled)).Name("ScheduledTaskDeliver")
		route.Post(ChatInboundPeerPath, routing.HTTP(h.AnswerChatInbound)).Name("ChatInboundAnswer")
		route.Post(shardroute.TaskEnqueuePath, routing.HTTP(h.AcceptTask)).Name("InternalTaskEnqueue")
		route.Post(shardroute.EventDispatchPath, routing.HTTP(h.AcceptTask)).Name("InternalEventDispatch")
		route.Post(ThreadTurnPeerPath, routing.HTTP(h.AnswerThreadTurn)).Name("ThreadTurnAnswer")
		route.Post(UnansweredPeerPath, routing.HTTP(h.EndUnanswered)).Name("PhoneEndUnanswered")
		route.Post(MachinePeerPath, routing.HTTP(h.TellMachine)).Name("PhoneMachine")
	})
}
