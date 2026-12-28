// Package filestasks defines the typed async tasks for uploaded knowledge file ingestion.
package filestasks

import (
	"context"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
)

const (
	// TypeReadFile is the stable wire name for extracting and indexing one uploaded file.
	TypeReadFile tasks.TaskType = "knowledge:file:read"

	readTimeout = 30 * time.Minute
	maxRetry    = 3
)

// ReadFile reads one uploaded file from the shard's knowledge bucket into its knowledge base.
type ReadFile struct {
	CustomerID  string               `json:"customer_id"`
	ID          string               `json:"id"`
	ObjectKey   string               `json:"object_key"`
	Attribution *routing.Attribution `json:"attribution,omitempty"`
}

func (ReadFile) TaskType() tasks.TaskType { return TypeReadFile }
func (ReadFile) Queue() tasks.Queue       { return tasks.QueueKnowledgeFiles }
func (ReadFile) Scope() tasks.Scope       { return tasks.ScopeShard }
func (ReadFile) TaskOptions() []tasks.Option {
	return []tasks.Option{
		tasks.WithTimeout(readTimeout),
		tasks.WithMaxRetry(maxRetry),
	}
}

// FileReader processes a ReadFile task.
type FileReader interface {
	ProcessRead(ctx context.Context, task ReadFile) error
}

// ReadFileHandler adapts FileReader to async.Handler[ReadFile].
type ReadFileHandler struct {
	Reader FileReader
}

func (h *ReadFileHandler) Handle(ctx context.Context, task ReadFile) error {
	return h.Reader.ProcessRead(ctx, task)
}
