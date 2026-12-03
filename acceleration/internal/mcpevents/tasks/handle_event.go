// Package mcptasks defines typed async tasks for MCP event subscriptions and deliveries.
package mcptasks

import (
	"context"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
)

const (
	// TypeHandleEvent handles a verified incoming MCP webhook delivery by running its agent conversation.
	TypeHandleEvent tasks.TaskType = "mcpevents:handle_event"
	// TypeReconcileSubscriptions runs a periodic pass over due MCP event subscriptions.
	TypeReconcileSubscriptions tasks.TaskType = "mcpevents:reconcile_subscriptions"

	// Exceeds mcpevents.runTimeout (15m) so a long conversation finishes cleanly instead of
	// timing out the task and re-running.
	handleEventTimeout = 17 * time.Minute
	// A conversation cannot be safely repeated once started after claim.
	handleEventRetries = 0

	reconcileTimeout = 2 * time.Minute
	reconcileRetries = 1
)

// HandleEvent runs the agent conversation triggered by a verified MCP event delivery.
// Carries SubscriptionID (never the webhook bearer token) to look up the subscription.
type HandleEvent struct {
	SubscriptionID string `json:"subscription_id"`
	EventID        string `json:"event_id"`
	EventType      string `json:"event_type"`
	Payload        []byte `json:"payload"`
}

func (HandleEvent) TaskType() tasks.TaskType { return TypeHandleEvent }
func (HandleEvent) Queue() tasks.Queue       { return tasks.QueueEvents }
func (HandleEvent) Scope() tasks.Scope       { return tasks.ScopeShard }
func (HandleEvent) TaskOptions() []tasks.Option {
	return []tasks.Option{
		tasks.WithTimeout(handleEventTimeout),
		tasks.WithMaxRetry(handleEventRetries),
	}
}

// ReconcileSubscriptions processes due MCP event subscriptions (subscribe / refresh / unsubscribe).
type ReconcileSubscriptions struct{}

func (ReconcileSubscriptions) TaskType() tasks.TaskType { return TypeReconcileSubscriptions }
func (ReconcileSubscriptions) Queue() tasks.Queue       { return tasks.QueueWebhooks }
func (ReconcileSubscriptions) Scope() tasks.Scope       { return tasks.ScopeGlobal }
func (ReconcileSubscriptions) TaskOptions() []tasks.Option {
	return []tasks.Option{
		tasks.WithTimeout(reconcileTimeout),
		tasks.WithMaxRetry(reconcileRetries),
	}
}

// Runner executes MCP event tasks.
type Runner interface {
	HandleAsyncEvent(ctx context.Context, task HandleEvent) error
	ReconcileDueOnce(ctx context.Context) error
}

// HandleEventHandler adapts Runner to async.Handler[HandleEvent].
type HandleEventHandler struct {
	Runner Runner
}

func (h *HandleEventHandler) Handle(ctx context.Context, task HandleEvent) error {
	return h.Runner.HandleAsyncEvent(ctx, task)
}

// ReconcileSubscriptionsHandler adapts Runner to async.Handler[ReconcileSubscriptions].
type ReconcileSubscriptionsHandler struct {
	Runner Runner
}

func (h *ReconcileSubscriptionsHandler) Handle(ctx context.Context, _ ReconcileSubscriptions) error {
	return h.Runner.ReconcileDueOnce(ctx)
}
