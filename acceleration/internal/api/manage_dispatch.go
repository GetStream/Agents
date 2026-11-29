package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/GetStream/Vision-Agents/acceleration/internal/async"
	"github.com/GetStream/Vision-Agents/acceleration/internal/node"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
)

const (
	// internalTaskEnqueuePath is the peer-only RPC for queueing a shard-scoped or global
	// async task on the receiving shard's broker.
	internalTaskEnqueuePath = "/internal/tasks/enqueue"
	// internalEventDispatchPath is the peer-only RPC alias for dispatching events onto the
	// receiving shard's events queue.
	internalEventDispatchPath = "/internal/events/dispatch"

	internalEnqueueBodyLimit = 2 << 20
	internalRPCTimeout       = 10 * time.Second

	internalMaxRetryLimit = 20
	internalMaxTimeout    = 30 * time.Minute
	internalMaxProcessIn  = 24 * time.Hour
	internalMaxUniqueTTL  = 24 * time.Hour
)

type internalEnqueueRequest struct {
	TaskType    string          `json:"task_type"`
	Queue       async.Queue     `json:"queue"`
	Scope       async.Scope     `json:"scope"`
	TaskID      string          `json:"task_id,omitempty"`
	MaxRetry    *int            `json:"max_retry,omitempty"`
	TimeoutMs   int64           `json:"timeout_ms,omitempty"`
	ProcessInMs int64           `json:"process_in_ms,omitempty"`
	UniqueMs    int64           `json:"unique_ms,omitempty"`
	Payload     json.RawMessage `json:"payload"`
}

type internalEnqueueResponse struct {
	ID        string          `json:"id,omitempty"`
	Queue     async.Queue     `json:"queue"`
	State     async.TaskState `json:"state,omitempty"`
	Duplicate bool            `json:"duplicate,omitempty"`
}

// handleInternalEnqueue receives a peer-forwarded RPC and queues the task on this shard's
// async dispatcher. Only keyring-authenticated peers (node.Forwarded) may call it; every
// other caller, including staff manage keys, gets 404.
func (s *Server) handleInternalEnqueue(w http.ResponseWriter, r *http.Request) {
	if !node.Forwarded(r.Context()) {
		writeError(w, notFound("no such route"))
		return
	}
	if s.async == nil {
		writeError(w, unavailable("this router has no async dispatcher, so it cannot take the task; send it to a router in the shard that runs async tasks"))
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, internalEnqueueBodyLimit))
	if err != nil {
		writeError(w, invalidRequest("could not read the task"))
		return
	}
	var req internalEnqueueRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeError(w, invalidRequest("the enqueue request body is not valid JSON; send a JSON object with at least task_type"))
		return
	}
	if req.TaskType == "" {
		writeError(w, invalidRequest("a task type is required"))
		return
	}
	if req.Queue == "" {
		req.Queue = async.QueueEvents
	}
	if !async.ValidQueue(string(req.Queue)) {
		writeError(w, invalidRequest(fmt.Sprintf("unknown queue %q", req.Queue)))
		return
	}
	if req.Scope == "" {
		req.Scope = async.ScopeShard
	}
	if req.Scope != async.ScopeShard && req.Scope != async.ScopeGlobal {
		writeError(w, invalidRequest(fmt.Sprintf("invalid scope %q", req.Scope)))
		return
	}
	if !async.QueueSupportsScope(req.Queue, req.Scope) {
		writeError(w, invalidRequest(fmt.Sprintf("queue %q does not support scope %q", req.Queue, req.Scope)))
		return
	}

	opts := async.EnqueueOptions{
		Queue:    req.Queue,
		TaskID:   req.TaskID,
		MaxRetry: 3,
		Timeout:  2 * time.Minute,
	}
	if req.MaxRetry != nil {
		if *req.MaxRetry < 0 || *req.MaxRetry > internalMaxRetryLimit {
			writeError(w, invalidRequest("max_retry is out of range"))
			return
		}
		opts.MaxRetry = *req.MaxRetry
		opts.HasRetry = true
	}
	if req.TimeoutMs < 0 || req.TimeoutMs > internalMaxTimeout.Milliseconds() {
		writeError(w, invalidRequest("timeout_ms is out of range"))
		return
	}
	if req.TimeoutMs > 0 {
		opts.Timeout = time.Duration(req.TimeoutMs) * time.Millisecond
	}
	if req.ProcessInMs < 0 || req.ProcessInMs > internalMaxProcessIn.Milliseconds() {
		writeError(w, invalidRequest("process_in_ms is out of range"))
		return
	}
	if req.ProcessInMs > 0 {
		opts.ProcessIn = time.Duration(req.ProcessInMs) * time.Millisecond
	}
	if req.UniqueMs < 0 || req.UniqueMs > internalMaxUniqueTTL.Milliseconds() {
		writeError(w, invalidRequest("unique_ms is out of range"))
		return
	}
	if req.UniqueMs > 0 {
		opts.UniqueTTL = time.Duration(req.UniqueMs) * time.Millisecond
	}

	info, err := s.async.EnqueueRaw(r.Context(), req.TaskType, req.Payload, req.Scope, opts)
	if errors.Is(err, async.ErrTaskIDConflict) || errors.Is(err, async.ErrDuplicateTask) {
		writeJSON(w, internalEnqueueResponse{
			ID:        req.TaskID,
			Queue:     req.Queue,
			Duplicate: true,
		})
		return
	}
	if errors.Is(err, async.ErrUnknownTaskType) {
		writeError(w, invalidRequest(fmt.Sprintf("unknown task type %q", req.TaskType)))
		return
	}
	if err != nil {
		s.logger.ErrorContext(r.Context(), "internal async enqueue failed",
			"task_type", req.TaskType, "queue", req.Queue, "error", err)
		writeError(w, unavailable("could not enqueue the task; try again, and if it keeps failing check that the shard's Redis is reachable"))
		return
	}
	writeJSON(w, internalEnqueueResponse{
		ID:    info.ID,
		Queue: info.Queue,
		State: info.State,
	})
}

// DispatchToShard queues task onto the target shard's broker: directly via s.async when the
// target matches this shard, or via a peer-forwarded RPC to a router in the target shard.
func (s *Server) DispatchToShard(ctx context.Context, place placement, targetNode string, work string, task async.Task, opts ...async.Option) error {
	if s.async == nil {
		return stack.Wrap(errors.New("api: async dispatcher is not configured"))
	}
	here := ""
	if s.directory != nil {
		here = s.directory.Shard()
	}

	// Fast path: local shard (or single-shard deployment).
	if len(place.shards) == 0 || (len(place.shards) == 1 && (place.shards[0] == "" || place.shards[0] == here)) {
		return enqueueIdempotent(ctx, s.async, task, opts...)
	}

	// Remote shard: serialize once and send via peer-forwarded internal RPC.
	resolved := async.ResolveOptions(task, opts...)
	payload, err := json.Marshal(task)
	if err != nil {
		return stack.Wrap(fmt.Errorf("api: marshal task %s: %w", task.TaskType(), err))
	}
	maxRetry := resolved.MaxRetry
	wire := internalEnqueueRequest{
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

	path := internalTaskEnqueuePath
	if resolved.Queue == async.QueueEvents {
		path = internalEventDispatchPath
	}

	for _, shard := range place.shards {
		if shard == "" || shard == here {
			return enqueueIdempotent(ctx, s.async, task, opts...)
		}
		if s.directory == nil || s.forwarder == nil {
			if place.strict {
				return errResidencyDown
			}
			return enqueueIdempotent(ctx, s.async, task, opts...)
		}
		address := targetNode
		if address == "" {
			var lookupErr error
			address, lookupErr = s.directory.NodeInShard(ctx, shard)
			if lookupErr != nil || address == "" {
				if !place.strict {
					s.doneHere(shard, work, address, lookupErr)
					return enqueueIdempotent(ctx, s.async, task, opts...)
				}
				s.logger.Warn("no node of target shard available for async dispatch",
					"shard", shard, "task_type", task.TaskType(), "error", lookupErr)
				continue
			}
		}

		rpcCtx, cancel := context.WithTimeout(node.ToShard(ctx, shard), internalRPCTimeout)
		req, reqErr := http.NewRequestWithContext(rpcCtx, http.MethodPost, path, bytes.NewReader(body))
		if reqErr != nil {
			cancel()
			return stack.Wrap(reqErr)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, rpcErr := s.forwarder.Ask(rpcCtx, address, req, body)
		cancel()

		if rpcErr == nil && resp != nil && resp.Status >= 200 && resp.Status < 300 {
			return nil
		}
		if rpcErr == nil && resp != nil {
			rpcErr = fmt.Errorf("shard %s returned HTTP %d", shard, resp.Status)
		}
		if !place.strict {
			s.doneHere(shard, work, address, rpcErr)
			return enqueueIdempotent(ctx, s.async, task, opts...)
		}
		if status.Code(rpcErr) != codes.Unavailable {
			s.logger.Warn("target shard rejected async dispatch",
				"shard", shard, "node", address, "task_type", task.TaskType(), "error", rpcErr)
		}
		targetNode = "" // fall back to any healthy node on subsequent shards
	}

	return errResidencyDown
}

func enqueueIdempotent(ctx context.Context, d async.Dispatcher, task async.Task, opts ...async.Option) error {
	_, err := async.Enqueue(ctx, d, task, opts...)
	if errors.Is(err, async.ErrTaskIDConflict) || errors.Is(err, async.ErrDuplicateTask) {
		return nil
	}
	return err
}
