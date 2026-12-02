// Package imgtasks defines typed async tasks for asynchronous image generation and posting.
package imgtasks

import (
	"context"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
)

const (
	// TypeDrawImage generates an image for a queued image job (capped on the image-draw queue).
	TypeDrawImage tasks.TaskType = "imagejobs:draw_image"
	// TypePostImage uploads and posts a drawn image (or failure message) into Stream Chat.
	TypePostImage tasks.TaskType = "imagejobs:post_image"
	// TypeProcessDue sweeps due image jobs for retry/recovery.
	TypeProcessDue tasks.TaskType = "imagejobs:process_due"

	drawTimeout = 5 * time.Minute
	drawRetries = 2

	postTimeout = 2 * time.Minute
	postRetries = 10

	dueTimeout = 5 * time.Minute
	dueRetries = 1
)

// DrawImage draws a queued image job on the concurrency-capped `image-draw` queue.
type DrawImage struct {
	JobID string `json:"job_id,omitempty"`
}

func (DrawImage) TaskType() tasks.TaskType { return TypeDrawImage }
func (DrawImage) Queue() tasks.Queue       { return tasks.QueueImageDraw }
func (DrawImage) Scope() tasks.Scope       { return tasks.ScopeGlobal }
func (DrawImage) TaskOptions() []tasks.Option {
	return []tasks.Option{
		tasks.WithTimeout(drawTimeout),
		tasks.WithMaxRetry(drawRetries),
	}
}

// PostImage uploads and posts a decided image job on the `image-post` queue.
type PostImage struct {
	JobID string `json:"job_id,omitempty"`
}

func (PostImage) TaskType() tasks.TaskType { return TypePostImage }
func (PostImage) Queue() tasks.Queue       { return tasks.QueueImagePost }
func (PostImage) Scope() tasks.Scope       { return tasks.ScopeGlobal }
func (PostImage) TaskOptions() []tasks.Option {
	return []tasks.Option{
		tasks.WithTimeout(postTimeout),
		tasks.WithMaxRetry(postRetries),
	}
}

// ProcessDue sweeps due/unposted image jobs periodically.
type ProcessDue struct{}

func (ProcessDue) TaskType() tasks.TaskType { return TypeProcessDue }
func (ProcessDue) Queue() tasks.Queue       { return tasks.QueueImageDraw }
func (ProcessDue) Scope() tasks.Scope       { return tasks.ScopeGlobal }
func (ProcessDue) TaskOptions() []tasks.Option {
	return []tasks.Option{
		tasks.WithTimeout(dueTimeout),
		tasks.WithMaxRetry(dueRetries),
	}
}

// Processor runs image job steps.
type Processor interface {
	ProcessDueOnce(ctx context.Context) error
}

// DrawImageHandler adapts Processor to async.Handler[DrawImage].
type DrawImageHandler struct {
	Processor Processor
}

func (h *DrawImageHandler) Handle(ctx context.Context, _ DrawImage) error {
	return h.Processor.ProcessDueOnce(ctx)
}

// PostImageHandler adapts Processor to async.Handler[PostImage].
type PostImageHandler struct {
	Processor Processor
}

func (h *PostImageHandler) Handle(ctx context.Context, _ PostImage) error {
	return h.Processor.ProcessDueOnce(ctx)
}

// ProcessDueHandler adapts Processor to async.Handler[ProcessDue].
type ProcessDueHandler struct {
	Processor Processor
}

func (h *ProcessDueHandler) Handle(ctx context.Context, _ ProcessDue) error {
	return h.Processor.ProcessDueOnce(ctx)
}
