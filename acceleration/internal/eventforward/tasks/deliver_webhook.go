// Package eftasks defines typed async tasks for outbound customer webhook forwarding.
package eftasks

import (
	"context"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
)

const (
	// TypeDeliverDue drains due webhook deliveries from the eventforward store.
	TypeDeliverDue tasks.TaskType = "eventforward:deliver_due"

	deliverDueTimeout = 2 * time.Minute
	deliverDueRetries = 3
)

// DeliverDue triggers a worker pass that claims and delivers due customer webhooks
// while respecting per-destination concurrency limits and dual-secret signing.
type DeliverDue struct {
	DestinationID string `json:"destination_id,omitempty"`
}

func (DeliverDue) TaskType() tasks.TaskType { return TypeDeliverDue }
func (DeliverDue) Queue() tasks.Queue       { return tasks.QueueWebhooks }
func (DeliverDue) Scope() tasks.Scope       { return tasks.ScopeGlobal }
func (DeliverDue) TaskOptions() []tasks.Option {
	return []tasks.Option{
		tasks.WithTimeout(deliverDueTimeout),
		tasks.WithMaxRetry(deliverDueRetries),
	}
}

// Processor delivers due eventforward webhooks.
type Processor interface {
	DeliverDueOnce(ctx context.Context) error
}

// DeliverDueHandler adapts Processor to async.Handler[DeliverDue].
type DeliverDueHandler struct {
	Processor Processor
}

func (h *DeliverDueHandler) Handle(ctx context.Context, _ DeliverDue) error {
	return h.Processor.DeliverDueOnce(ctx)
}
