// Package peer implements the peer-forwarded RPC transport for enqueueing async
// tasks onto another shard's broker.
package peer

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

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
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
var ErrResidencyDown = errors.New("tasks/peer: target residency shard unavailable")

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

type enqueueResponse struct {
	ID        string          `json:"id,omitempty"`
	Queue     tasks.Queue     `json:"queue"`
	State     tasks.TaskState `json:"state,omitempty"`
	Duplicate bool            `json:"duplicate,omitempty"`
}

// Handler receives peer-forwarded RPCs and queues each task on this shard's
// async broker. Only keyring-authenticated peers (node.Forwarded) may call it;
// every other caller gets 404.
type Handler struct {
	raw    tasks.RawEnqueuer
	logger *slog.Logger
}

// NewHandler returns an HTTP handler for TaskEnqueuePath and EventDispatchPath.
// A nil raw enqueuer refuses authenticated peer calls with 503.
func NewHandler(raw tasks.RawEnqueuer, logger *slog.Logger) *Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return &Handler{raw: raw, logger: logger}
}

// ServeHTTP handles a peer-forwarded enqueue request.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.Serve(w, r, writeError)
}

// Serve handles a peer-forwarded enqueue request and hands refusals to onError
// so a router can record refusal codes and reasons alongside the response.
func (h *Handler) Serve(w http.ResponseWriter, r *http.Request, onError func(http.ResponseWriter, apierr.APIError)) {
	if !node.Forwarded(r.Context()) {
		onError(w, apierr.NotFound("no such route"))
		return
	}
	if h.raw == nil {
		onError(w, apierr.Unavailable("this router has no async dispatcher, so it cannot take the task; send it to a router in the shard that runs async tasks"))
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, enqueueBodyLimit))
	if err != nil {
		onError(w, apierr.InvalidRequest("could not read the task"))
		return
	}
	var req enqueueRequest
	if err := json.Unmarshal(body, &req); err != nil {
		onError(w, apierr.InvalidRequest("the enqueue request body is not valid JSON; send a JSON object with at least task_type"))
		return
	}
	opts, failure := parseRequest(&req)
	if failure != nil {
		onError(w, *failure)
		return
	}

	info, err := h.raw.EnqueueRaw(r.Context(), req.TaskType, req.Payload, req.Scope, opts)
	if errors.Is(err, tasks.ErrTaskIDConflict) || errors.Is(err, tasks.ErrDuplicateTask) {
		writeJSON(w, enqueueResponse{
			ID:        req.TaskID,
			Queue:     req.Queue,
			Duplicate: true,
		})
		return
	}
	if errors.Is(err, tasks.ErrUnknownTaskType) {
		onError(w, apierr.InvalidRequest(fmt.Sprintf("unknown task type %q", req.TaskType)))
		return
	}
	if err != nil {
		h.logger.ErrorContext(r.Context(), "internal async enqueue failed",
			"task_type", req.TaskType, "queue", req.Queue, "error", err)
		onError(w, apierr.Unavailable("could not enqueue the task; try again, and if it keeps failing check that the shard's Redis is reachable"))
		return
	}
	writeJSON(w, enqueueResponse{
		ID:    info.ID,
		Queue: info.Queue,
		State: info.State,
	})
}

func parseRequest(req *enqueueRequest) (tasks.EnqueueOptions, *apierr.APIError) {
	if req.TaskType == "" {
		err := apierr.InvalidRequest("a task type is required")
		return tasks.EnqueueOptions{}, &err
	}
	if req.Queue == "" {
		req.Queue = tasks.QueueEvents
	}
	if !tasks.ValidQueue(string(req.Queue)) {
		err := apierr.InvalidRequest(fmt.Sprintf("unknown queue %q", req.Queue))
		return tasks.EnqueueOptions{}, &err
	}
	if req.Scope == "" {
		req.Scope = tasks.ScopeShard
	}
	if req.Scope != tasks.ScopeShard && req.Scope != tasks.ScopeGlobal {
		err := apierr.InvalidRequest(fmt.Sprintf("invalid scope %q", req.Scope))
		return tasks.EnqueueOptions{}, &err
	}
	if !tasks.QueueSupportsScope(req.Queue, req.Scope) {
		err := apierr.InvalidRequest(fmt.Sprintf("queue %q does not support scope %q", req.Queue, req.Scope))
		return tasks.EnqueueOptions{}, &err
	}

	opts := tasks.EnqueueOptions{
		Queue:    req.Queue,
		TaskID:   req.TaskID,
		MaxRetry: 3,
		Timeout:  2 * time.Minute,
	}
	if req.MaxRetry != nil {
		if *req.MaxRetry < 0 || *req.MaxRetry > maxRetryLimit {
			err := apierr.InvalidRequest("max_retry is out of range")
			return tasks.EnqueueOptions{}, &err
		}
		opts.MaxRetry = *req.MaxRetry
		opts.HasRetry = true
	}
	if req.TimeoutMs < 0 || req.TimeoutMs > maxTimeout.Milliseconds() {
		err := apierr.InvalidRequest("timeout_ms is out of range")
		return tasks.EnqueueOptions{}, &err
	}
	if req.TimeoutMs > 0 {
		opts.Timeout = time.Duration(req.TimeoutMs) * time.Millisecond
	}
	if req.ProcessInMs < 0 || req.ProcessInMs > maxProcessIn.Milliseconds() {
		err := apierr.InvalidRequest("process_in_ms is out of range")
		return tasks.EnqueueOptions{}, &err
	}
	if req.ProcessInMs > 0 {
		opts.ProcessIn = time.Duration(req.ProcessInMs) * time.Millisecond
	}
	if req.UniqueMs < 0 || req.UniqueMs > maxUniqueTTL.Milliseconds() {
		err := apierr.InvalidRequest("unique_ms is out of range")
		return tasks.EnqueueOptions{}, &err
	}
	if req.UniqueMs > 0 {
		opts.UniqueTTL = time.Duration(req.UniqueMs) * time.Millisecond
	}
	return opts, nil
}

// Dispatcher queues tasks onto the target shard's broker: directly via Tasks
// when the target matches this shard, or via a peer-forwarded RPC to a router
// in the target shard.
type Dispatcher struct {
	Tasks      tasks.Manager
	Directory  *node.Directory
	Forwarder  *node.Forwarder
	Logger     *slog.Logger
	OnFallback func(shard, work, address string, err error)
}

// Dispatch queues a task following the placement policy in place.
func (d Dispatcher) Dispatch(ctx context.Context, place Placement, targetNode, work string, task tasks.Task, opts ...tasks.Option) error {
	if d.Tasks == nil {
		return stack.Wrap(errors.New("tasks/peer: task manager is not configured"))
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
		return stack.Wrap(fmt.Errorf("tasks/peer: marshal task %s: %w", task.TaskType(), err))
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

	logger := d.Logger
	if logger == nil {
		logger = slog.Default()
	}

	for _, shard := range place.Shards {
		if shard == "" || shard == here {
			return enqueueIdempotent(ctx, d.Tasks, task, opts...)
		}
		address := targetNode
		if d.Forwarder == nil || (address == "" && d.Directory == nil) {
			if place.Strict {
				return ErrResidencyDown
			}
			return enqueueIdempotent(ctx, d.Tasks, task, opts...)
		}
		if address == "" {
			var lookupErr error
			address, lookupErr = d.Directory.NodeInShard(ctx, shard)
			if lookupErr != nil || address == "" {
				if !place.Strict {
					d.fallback(shard, work, address, lookupErr)
					return enqueueIdempotent(ctx, d.Tasks, task, opts...)
				}
				logger.Warn("no node of target shard available for async dispatch",
					"shard", shard, "task_type", task.TaskType(), "error", lookupErr)
				continue
			}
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
			logger.Warn("target shard rejected async dispatch",
				"shard", shard, "node", address, "task_type", task.TaskType(), "error", rpcErr)
		}
		targetNode = "" // fall back to any healthy node on subsequent shards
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

func writeError(w http.ResponseWriter, failure apierr.APIError) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(failure.Status())
	_ = json.NewEncoder(w).Encode(failure) // client disconnect during error write cannot be recovered
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value) // client disconnect during response write cannot be recovered
}
