// Package urlstasks defines the typed async tasks for knowledge URL crawling and periodic refresh.
package urlstasks

import (
	"context"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
)

const (
	// TypeIndexURL is the stable wire name for reading one subscribed page.
	TypeIndexURL tasks.TaskType = "knowledge:url:index"
	// TypeRefreshDue is the periodic task that enqueues due URL subscriptions.
	TypeRefreshDue tasks.TaskType = "knowledge:url:refresh_due"

	indexTimeout = 2 * time.Minute
	maxRetry     = 3
)

// IndexURL reads one subscribed URL into its knowledge base.
type IndexURL struct {
	CustomerID  string               `json:"customer_id"`
	ID          string               `json:"id"`
	Attribution *routing.Attribution `json:"attribution,omitempty"`
}

func (IndexURL) TaskType() tasks.TaskType { return TypeIndexURL }
func (IndexURL) Queue() tasks.Queue       { return tasks.QueueKnowledge }
func (IndexURL) Scope() tasks.Scope       { return tasks.ScopeGlobal }
func (IndexURL) TaskOptions() []tasks.Option {
	return []tasks.Option{
		tasks.WithTimeout(indexTimeout),
		tasks.WithMaxRetry(maxRetry),
	}
}

// Indexer processes an IndexURL task.
type Indexer interface {
	ProcessIndex(ctx context.Context, task IndexURL) error
}

// IndexURLHandler adapts Indexer to async.Handler[IndexURL].
type IndexURLHandler struct {
	Indexer Indexer
}

func (h *IndexURLHandler) Handle(ctx context.Context, task IndexURL) error {
	return h.Indexer.ProcessIndex(ctx, task)
}
