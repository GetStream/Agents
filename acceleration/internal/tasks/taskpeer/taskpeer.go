// Package taskpeer carries async tasks between shards. Dispatcher sends a task to a router
// in the shard the task belongs to, and Handler queues a task that such a router receives.
package taskpeer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/GetStream/Vision-Agents/acceleration/internal/node"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
)

const (
	// TaskEnqueuePath is the peer-only RPC for queueing a shard-scoped or global
	// async task on the receiving shard's broker.
	TaskEnqueuePath = "/internal/tasks/enqueue"
	// EventDispatchPath is the peer-only RPC alias for dispatching events onto the
	// receiving shard's events queue.
	EventDispatchPath = "/internal/events/dispatch"

	enqueueBodyLimit = 2 << 20
	rpcTimeout       = 10 * time.Second

	maxRetryLimit = 20
	maxTimeout    = 30 * time.Minute
	maxProcessIn  = 24 * time.Hour
	maxUniqueTTL  = 24 * time.Hour
)

// ErrResidencyDown is returned by Dispatch when strict placement finds no reachable
// node in any target shard.
var ErrResidencyDown = errors.New("taskpeer: target residency shard unavailable")

// RefusedError is a task the sending router must correct before it sends it again.
// Message is written for that router and holds no internal detail.
type RefusedError struct {
	Message string
}

func (e *RefusedError) Error() string { return e.Message }

// Placement is where a routing policy places work. Shards lists the shards to
// try in order (empty means this node's shard), and Strict means that when none
// of them accepts the task, Dispatch returns ErrResidencyDown instead of
// queuing locally.
type Placement struct {
	Shards []string
	Strict bool
}

type enqueueRequest struct {
	TaskType    tasks.TaskType  `json:"task_type"`
	Queue       tasks.Queue     `json:"queue"`
	Scope       tasks.Scope     `json:"scope"`
	TaskID      string          `json:"task_id,omitempty"`
	MaxRetry    *int            `json:"max_retry,omitempty"`
	TimeoutMs   int64           `json:"timeout_ms,omitempty"`
	ProcessInMs int64           `json:"process_in_ms,omitempty"`
	UniqueMs    int64           `json:"unique_ms,omitempty"`
	Payload     json.RawMessage `json:"payload"`
}

// Enqueued is the answer to a peer that sent a task.
type Enqueued struct {
	ID        string          `json:"id,omitempty"`
	Queue     tasks.Queue     `json:"queue"`
	State     tasks.TaskState `json:"state,omitempty"`
	Duplicate bool            `json:"duplicate,omitempty"`
}

// Handler queues the tasks that routers of other shards send to this one.
type Handler struct {
	raw tasks.RawEnqueuer
}

// NewHandler returns a Handler that queues tasks on raw.
func NewHandler(raw tasks.RawEnqueuer) *Handler {
	return &Handler{raw: raw}
}

// Enqueue queues the task that a peer router sent in body. A task the peer must
// correct is a *RefusedError. Any other error means the broker could not take
// the task, and the same task can succeed later.
func (h *Handler) Enqueue(ctx context.Context, body io.Reader) (Enqueued, error) {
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
		return Enqueued{}, stack.Wrap(fmt.Errorf("taskpeer: enqueue %s on queue %s: %w", req.TaskType, req.Queue, err))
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

// Directory finds a router in a shard. *node.Directory is one.
type Directory interface {
	Shard() string
	NodeInShard(ctx context.Context, shard string) (string, error)
}

// Dispatcher queues tasks onto the target shard's broker: directly via Tasks
// when the target matches this shard, or via a peer-forwarded RPC to a router
// in the target shard.
type Dispatcher struct {
	Tasks      tasks.Manager
	Directory  Directory
	Forwarder  *node.Forwarder
	Logger     *slog.Logger
	OnFallback func(shard, work, address string, err error)
}

// Dispatch queues a task following the placement policy in place.
func (d Dispatcher) Dispatch(ctx context.Context, place Placement, work string, task tasks.Task, opts ...tasks.Option) error {
	if d.Tasks == nil {
		return stack.Wrap(errors.New("taskpeer: task manager is not configured"))
	}
	here := ""
	if d.Directory != nil {
		here = d.Directory.Shard()
	}

	// Fast path: local shard (or single-shard deployment).
	if len(place.Shards) == 0 || (len(place.Shards) == 1 && (place.Shards[0] == "" || place.Shards[0] == here)) {
		return enqueueIdempotent(ctx, d.Tasks, task, opts...)
	}

	// Remote shard: serialize once and send via peer-forwarded internal RPC.
	resolved := tasks.ResolveOptions(task, opts...)
	payload, err := json.Marshal(task)
	if err != nil {
		return stack.Wrap(fmt.Errorf("taskpeer: marshal task %s: %w", task.TaskType(), err))
	}
	maxRetry := resolved.MaxRetry
	wire := enqueueRequest{
		TaskType:    task.TaskType(),
		Queue:       resolved.Queue,
		Scope:       task.Scope(),
		TaskID:      resolved.TaskID,
		MaxRetry:    &maxRetry,
		TimeoutMs:   resolved.Timeout.Milliseconds(),
		ProcessInMs: resolved.ProcessIn.Milliseconds(),
		UniqueMs:    resolved.UniqueTTL.Milliseconds(),
		Payload:     payload,
	}
	body, err := json.Marshal(wire)
	if err != nil {
		return stack.Wrap(err)
	}

	path := TaskEnqueuePath
	if resolved.Queue == tasks.QueueEvents {
		path = EventDispatchPath
	}

	for _, shard := range place.Shards {
		if shard == "" || shard == here {
			return enqueueIdempotent(ctx, d.Tasks, task, opts...)
		}
		if d.Directory == nil || d.Forwarder == nil {
			if place.Strict {
				return ErrResidencyDown
			}
			return enqueueIdempotent(ctx, d.Tasks, task, opts...)
		}
		address, lookupErr := d.Directory.NodeInShard(ctx, shard)
		if lookupErr != nil || address == "" {
			if !place.Strict {
				d.fallback(shard, work, address, lookupErr)
				return enqueueIdempotent(ctx, d.Tasks, task, opts...)
			}
			d.Logger.Warn("no node of target shard available for async dispatch",
				"shard", shard, "task_type", task.TaskType(), "error", lookupErr)
			continue
		}

		rpcCtx, cancel := context.WithTimeout(node.ToShard(ctx, shard), rpcTimeout)
		req, reqErr := http.NewRequestWithContext(rpcCtx, http.MethodPost, path, bytes.NewReader(body))
		if reqErr != nil {
			cancel()
			return stack.Wrap(reqErr)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, rpcErr := d.Forwarder.Ask(rpcCtx, address, req, body)
		cancel()

		if rpcErr == nil && resp != nil && resp.Status >= 200 && resp.Status < 300 {
			return nil
		}
		if rpcErr == nil && resp != nil {
			rpcErr = fmt.Errorf("shard %s returned HTTP %d", shard, resp.Status)
		}
		if !place.Strict {
			d.fallback(shard, work, address, rpcErr)
			return enqueueIdempotent(ctx, d.Tasks, task, opts...)
		}
		if status.Code(rpcErr) != codes.Unavailable {
			d.Logger.Warn("target shard rejected async dispatch",
				"shard", shard, "node", address, "task_type", task.TaskType(), "error", rpcErr)
		}
	}

	return ErrResidencyDown
}

func (d Dispatcher) fallback(shard, work, address string, err error) {
	if d.OnFallback != nil {
		d.OnFallback(shard, work, address, err)
	}
}

func enqueueIdempotent(ctx context.Context, m tasks.Manager, task tasks.Task, opts ...tasks.Option) error {
	_, err := m.Publish(ctx, task, opts...)
	if errors.Is(err, tasks.ErrTaskIDConflict) || errors.Is(err, tasks.ErrDuplicateTask) {
		return nil
	}
	return err
}
