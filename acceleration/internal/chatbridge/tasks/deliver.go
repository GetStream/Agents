// Package chatbridgetasks defines the async task that carries a ChatBridge delivery from the
// call that accepted it to the worker that acts on it.
package chatbridgetasks

import (
	"context"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
)

const (
	// TypeDeliver is the stable wire name for acting on an accepted ChatBridge delivery.
	TypeDeliver tasks.TaskType = "chatbridge:deliver"

	deliverTimeout = 5 * time.Minute
	deliverRetries = 5
)

// Deliver is a DeliverRequest the router answered STATUS_ACCEPTED, with the app it was
// resolved to.
type Deliver struct {
	StreamAppPK int64  `json:"stream_app_pk"`
	CustomerID  string `json:"customer_id,omitempty"`
	Deployment  bool   `json:"deployment,omitempty"`
	// Caller is the SPIFFE id of the Chat shard that delivered it.
	Caller string `json:"caller"`
	// Request is the DeliverRequest as protobuf.
	Request []byte `json:"request"`
}

func (Deliver) TaskType() tasks.TaskType { return TypeDeliver }
func (Deliver) Queue() tasks.Queue       { return tasks.QueueEvents }
func (Deliver) Scope() tasks.Scope       { return tasks.ScopeGlobal }
func (Deliver) TaskOptions() []tasks.Option {
	return []tasks.Option{
		tasks.WithTimeout(deliverTimeout),
		tasks.WithMaxRetry(deliverRetries),
	}
}

// Handler acts on an accepted ChatBridge delivery.
type Handler interface {
	HandleChatBridgeDelivery(ctx context.Context, task Deliver) error
}

// DeliverHandler adapts Handler to tasks.Handler[Deliver].
type DeliverHandler struct {
	Handler Handler
}

func (h *DeliverHandler) Handle(ctx context.Context, task Deliver) error {
	return h.Handler.HandleChatBridgeDelivery(ctx, task)
}

// Deps supplies the handler dependencies for ChatBridge tasks.
type Deps struct {
	Handler Handler
}

// Register binds ChatBridge tasks to reg.
func Register(reg *tasks.Registry, deps Deps) {
	if deps.Handler != nil {
		tasks.Register(reg, &DeliverHandler{Handler: deps.Handler})
	}
}
