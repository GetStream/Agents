package shardroute

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
)

// Receiver queues the tasks that routers of other shards send to this one.
type Receiver struct {
	raw tasks.RawEnqueuer
}

// NewReceiver returns a Receiver that queues tasks on raw.
func NewReceiver(raw tasks.RawEnqueuer) *Receiver {
	return &Receiver{raw: raw}
}

// Enqueue queues the task that a peer router sent in body. A task the peer must
// correct is a *RefusedError. Any other error means the broker could not take
// the task, and the same task can succeed later.
func (h *Receiver) Enqueue(ctx context.Context, body io.Reader) (Enqueued, error) {
	read, err := io.ReadAll(io.LimitReader(body, enqueueBodyLimit+1))
	if err != nil || len(read) > enqueueBodyLimit {
		return Enqueued{}, &RefusedError{Message: "could not read the task"}
	}
	var req enqueueRequest
	if err := json.Unmarshal(read, &req); err != nil {
		return Enqueued{}, &RefusedError{Message: "the enqueue request body is not valid JSON; send a JSON object with at least task_type"}
	}
	opts, err := parseRequest(&req)
	if err != nil {
		return Enqueued{}, err
	}

	info, err := h.raw.EnqueueRaw(ctx, req.TaskType, req.Payload, req.Scope, opts)
	if errors.Is(err, tasks.ErrTaskIDConflict) || errors.Is(err, tasks.ErrDuplicateTask) {
		return Enqueued{ID: req.TaskID, Queue: req.Queue, Duplicate: true}, nil
	}
	if errors.Is(err, tasks.ErrUnknownTaskType) {
		return Enqueued{}, &RefusedError{Message: fmt.Sprintf("unknown task type %q", req.TaskType)}
	}
	if err != nil {
		return Enqueued{}, stack.Wrap(fmt.Errorf("shardroute: enqueue %s on queue %s: %w", req.TaskType, req.Queue, err))
	}
	return Enqueued{ID: info.ID, Queue: info.Queue, State: info.State}, nil
}

func parseRequest(req *enqueueRequest) (tasks.EnqueueOptions, error) {
	if req.TaskType == "" {
		return tasks.EnqueueOptions{}, &RefusedError{Message: "a task type is required"}
	}
	if req.Queue == "" {
		req.Queue = tasks.QueueEvents
	}
	if !tasks.ValidQueue(string(req.Queue)) {
		return tasks.EnqueueOptions{}, &RefusedError{Message: fmt.Sprintf("unknown queue %q", req.Queue)}
	}
	if req.Scope == "" {
		req.Scope = tasks.ScopeShard
	}
	if req.Scope != tasks.ScopeShard && req.Scope != tasks.ScopeGlobal {
		return tasks.EnqueueOptions{}, &RefusedError{Message: fmt.Sprintf("invalid scope %q", req.Scope)}
	}
	if !tasks.QueueSupportsScope(req.Queue, req.Scope) {
		return tasks.EnqueueOptions{}, &RefusedError{Message: fmt.Sprintf("queue %q does not support scope %q", req.Queue, req.Scope)}
	}

	opts := tasks.EnqueueOptions{
		Queue:    req.Queue,
		TaskID:   req.TaskID,
		MaxRetry: 3,
		Timeout:  2 * time.Minute,
	}
	if req.MaxRetry != nil {
		if *req.MaxRetry < 0 || *req.MaxRetry > maxRetryLimit {
			return tasks.EnqueueOptions{}, &RefusedError{Message: "max_retry is out of range"}
		}
		opts.MaxRetry = *req.MaxRetry
		opts.HasRetry = true
	}
	if req.TimeoutMs < 0 || req.TimeoutMs > maxTimeout.Milliseconds() {
		return tasks.EnqueueOptions{}, &RefusedError{Message: "timeout_ms is out of range"}
	}
	if req.TimeoutMs > 0 {
		opts.Timeout = time.Duration(req.TimeoutMs) * time.Millisecond
	}
	if req.ProcessInMs < 0 || req.ProcessInMs > maxProcessIn.Milliseconds() {
		return tasks.EnqueueOptions{}, &RefusedError{Message: "process_in_ms is out of range"}
	}
	if req.ProcessInMs > 0 {
		opts.ProcessIn = time.Duration(req.ProcessInMs) * time.Millisecond
	}
	if req.UniqueMs < 0 || req.UniqueMs > maxUniqueTTL.Milliseconds() {
		return tasks.EnqueueOptions{}, &RefusedError{Message: "unique_ms is out of range"}
	}
	if req.UniqueMs > 0 {
		opts.UniqueTTL = time.Duration(req.UniqueMs) * time.Millisecond
	}
	return opts, nil
}
