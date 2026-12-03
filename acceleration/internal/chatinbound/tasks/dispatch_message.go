// Package chatinboundtasks defines the typed async tasks for Stream Chat inbound message dispatching.
package chatinboundtasks

import (
	"context"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
)

const (
	// TypeDispatchMessage is the stable wire name for answering a Stream Chat message.new event.
	TypeDispatchMessage tasks.TaskType = "chatinbound:dispatch_message"

	dispatchTimeout = 5 * time.Minute
	dispatchRetries = 5
)

// DispatchMessage carries a verified Stream Chat message.new delivery onto the owning
// shard's `events` queue for in-process event handling.
type DispatchMessage struct {
	StreamAppPK int64  `json:"stream_app_pk"`
	MessageID   string `json:"message_id"`
	CustomerID  string `json:"customer_id,omitempty"`
	Deployment  bool   `json:"deployment,omitempty"`
	APIKey      string `json:"api_key,omitempty"`
	Body        []byte `json:"body"`
}

func (DispatchMessage) TaskType() tasks.TaskType { return TypeDispatchMessage }
func (DispatchMessage) Queue() tasks.Queue       { return tasks.QueueEvents }
func (DispatchMessage) Scope() tasks.Scope       { return tasks.ScopeShard }
func (DispatchMessage) TaskOptions() []tasks.Option {
	return []tasks.Option{
		tasks.WithTimeout(dispatchTimeout),
		tasks.WithMaxRetry(dispatchRetries),
	}
}

// Dispatcher handles a queued DispatchMessage on the owning shard.
type Dispatcher interface {
	AnswerAsyncChatInbound(ctx context.Context, task DispatchMessage) error
}

// DispatchMessageHandler adapts Dispatcher to async.Handler[DispatchMessage].
type DispatchMessageHandler struct {
	Dispatcher Dispatcher
}

func (h *DispatchMessageHandler) Handle(ctx context.Context, task DispatchMessage) error {
	return h.Dispatcher.AnswerAsyncChatInbound(ctx, task)
}
