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

// Receiver accepts the tasks that routers of other shards send to this one.
type Receiver struct {
	raw tasks.RawEnqueuer
}

// NewReceiver returns a Receiver that queues the tasks it accepts on raw.
func NewReceiver(raw tasks.RawEnqueuer) *Receiver {
	return &Receiver{raw: raw}
}

// Accept checks the task another router sent in body and queues it. A task the sender
// must correct is a *RefusedError. Any other error means the broker could not take
// the task, and the same task can succeed later.
func (r *Receiver) Accept(ctx context.Context, body io.Reader) (Accepted, error) {
	read, err := io.ReadAll(io.LimitReader(body, bodyLimit+1))
	if err != nil {
		return Accepted{}, &RefusedError{Message: "could not read the task"}
	}
	if len(read) > bodyLimit {
		return Accepted{}, &RefusedError{Message: fmt.Sprintf("the task is larger than %d bytes", bodyLimit)}
	}
	var req enqueueRequest
	if err := json.Unmarshal(read, &req); err != nil {
		return Accepted{}, &RefusedError{Message: "the task is not valid JSON; send a JSON object with at least task_type"}
	}
	opts, err := resolve(&req)
	if err != nil {
		return Accepted{}, err
	}

	info, err := r.raw.EnqueueRaw(ctx, req.TaskType, req.Payload, req.Scope, opts)
	if errors.Is(err, tasks.ErrTaskIDConflict) || errors.Is(err, tasks.ErrDuplicateTask) {
		return Accepted{ID: req.TaskID, Queue: req.Queue, Duplicate: true}, nil
	}
	if errors.Is(err, tasks.ErrUnknownTaskType) {
		return Accepted{}, &RefusedError{Message: fmt.Sprintf("unknown task type %q", req.TaskType)}
	}
	if err != nil {
		return Accepted{}, stack.Wrap(fmt.Errorf("shardroute: queue task %s on queue %s: %w", req.TaskType, req.Queue, err))
	}
	return Accepted{ID: info.ID, Queue: info.Queue, State: info.State}, nil
}

// resolve fills in the queue and scope req left out, and returns the options it asks
// for, or a *RefusedError for a value out of range.
func resolve(req *enqueueRequest) (tasks.EnqueueOptions, error) {
	if req.TaskType == "" {
		return tasks.EnqueueOptions{}, &RefusedError{Message: "task_type is required"}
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
		return tasks.EnqueueOptions{}, &RefusedError{Message: fmt.Sprintf("unknown scope %q; use %q or %q", req.Scope, tasks.ScopeShard, tasks.ScopeGlobal)}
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
		if *req.MaxRetry < 0 || *req.MaxRetry > maxRetries {
			return tasks.EnqueueOptions{}, &RefusedError{Message: fmt.Sprintf("max_retry must be between 0 and %d", maxRetries)}
		}
		opts.MaxRetry = *req.MaxRetry
		opts.HasRetry = true
	}
	if req.TimeoutMs < 0 || req.TimeoutMs > maxTimeout.Milliseconds() {
		return tasks.EnqueueOptions{}, &RefusedError{Message: fmt.Sprintf("timeout_ms must be between 0 and %d", maxTimeout.Milliseconds())}
	}
	if req.TimeoutMs > 0 {
		opts.Timeout = time.Duration(req.TimeoutMs) * time.Millisecond
	}
	if req.ProcessInMs < 0 || req.ProcessInMs > maxProcessIn.Milliseconds() {
		return tasks.EnqueueOptions{}, &RefusedError{Message: fmt.Sprintf("process_in_ms must be between 0 and %d", maxProcessIn.Milliseconds())}
	}
	if req.ProcessInMs > 0 {
		opts.ProcessIn = time.Duration(req.ProcessInMs) * time.Millisecond
	}
	if req.UniqueMs < 0 || req.UniqueMs > maxUniqueTTL.Milliseconds() {
		return tasks.EnqueueOptions{}, &RefusedError{Message: fmt.Sprintf("unique_ms must be between 0 and %d", maxUniqueTTL.Milliseconds())}
	}
	if req.UniqueMs > 0 {
		opts.UniqueTTL = time.Duration(req.UniqueMs) * time.Millisecond
	}
	return opts, nil
}
