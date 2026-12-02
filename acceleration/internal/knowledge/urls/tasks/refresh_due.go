package urlstasks

import (
	"context"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
)

// RefreshDue sweeps subscribed URLs that are due for periodic re-indexing and enqueues
// an IndexURL task for each one.
type RefreshDue struct{}

func (RefreshDue) TaskType() tasks.TaskType { return TypeRefreshDue }
func (RefreshDue) Queue() tasks.Queue       { return tasks.QueueMaintenance }
func (RefreshDue) Scope() tasks.Scope       { return tasks.ScopeGlobal }
func (RefreshDue) TaskOptions() []tasks.Option {
	return []tasks.Option{
		tasks.WithTimeout(time.Minute),
		tasks.WithMaxRetry(1),
		tasks.WithUnique(55 * time.Second),
	}
}

// Refresher sweeps due URL subscriptions.
type Refresher interface {
	SweepDue(ctx context.Context) error
}

// RefreshDueHandler adapts Refresher to async.Handler[RefreshDue].
type RefreshDueHandler struct {
	Refresher Refresher
}

func (h *RefreshDueHandler) Handle(ctx context.Context, _ RefreshDue) error {
	return h.Refresher.SweepDue(ctx)
}
