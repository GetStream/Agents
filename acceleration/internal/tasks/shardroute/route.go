package shardroute

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/GetStream/Vision-Agents/acceleration/internal/node"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
)

// Directory finds a router in a shard. *node.Directory is one.
type Directory interface {
	Shard() string
	NodeInShard(ctx context.Context, shard string) (string, error)
}

// Options are what a routing Manager needs beyond the local one.
type Options struct {
	// Directory and Forwarder reach the routers of other shards. Without them every
	// task is queued here, and a strict one for another shard fails.
	Directory Directory
	Forwarder *node.Forwarder
	Logger    *slog.Logger
	// OnFallback is told of each task queued here because no router of its shard took it,
	// as api counts in shardFallbacks.
	OnFallback func(shard string, task tasks.Task, err error)
}

// NewManager wraps local so that a task placed in another shard (tasks.InShards) is queued
// by a router of that shard. Every other task, State and Cancel stay with local. It is nil
// when local is, so a caller's nil check still says the router has no queue.
func NewManager(local tasks.Manager, options Options) tasks.Manager {
	if local == nil {
		return nil
	}
	return &manager{Manager: local, options: options}
}

type manager struct {
	tasks.Manager
	options Options
}

// forwardTimeout bounds one ask to a router of another shard.
const forwardTimeout = 10 * time.Second

var errNoNode = errors.New("shardroute: no node of the shard is up")

// Publish queues t in the first of its shards that takes it. A task already queued
// there under the same id fails with tasks.ErrTaskIDConflict, as it does here.
func (m *manager) Publish(ctx context.Context, t tasks.Task, opts ...tasks.Option) (string, error) {
	resolved := tasks.ResolveOptions(t, opts...)
	here := ""
	if m.options.Directory != nil {
		here = m.options.Directory.Shard()
	}
	// The global queue is in the Redis every shard shares, so this node queues it itself.
	if t.Scope() == tasks.ScopeGlobal || len(resolved.Shards) == 0 ||
		(len(resolved.Shards) == 1 && (resolved.Shards[0] == "" || resolved.Shards[0] == here)) {
		return m.Manager.Publish(ctx, t, opts...)
	}
	if m.options.Directory == nil || m.options.Forwarder == nil {
		if resolved.Strict {
			return "", stack.Wrap(tasks.ErrShardUnavailable)
		}
		return m.Manager.Publish(ctx, t, opts...)
	}
	path, body, err := encode(t, resolved)
	if err != nil {
		return "", err
	}
	for _, shard := range resolved.Shards {
		if shard == "" || shard == here {
			return m.Manager.Publish(ctx, t, opts...)
		}
		id, err := m.forward(ctx, shard, path, body)
		if err == nil || errors.Is(err, tasks.ErrTaskIDConflict) {
			return id, err
		}
		if !resolved.Strict {
			m.options.OnFallback(shard, t, err)
			return m.Manager.Publish(ctx, t, opts...)
		}
		if status.Code(err) != codes.Unavailable {
			m.options.Logger.WarnContext(ctx, "a shard did not take a task",
				"shard", shard, "task_type", t.TaskType(), "error", err)
		}
	}
	return "", stack.Wrap(tasks.ErrShardUnavailable)
}

// forward asks a router of shard to queue the task in body.
func (m *manager) forward(ctx context.Context, shard, path string, body []byte) (string, error) {
	address, err := m.options.Directory.NodeInShard(ctx, shard)
	if err != nil {
		return "", err
	}
	if address == "" {
		return "", errNoNode
	}
	ctx, cancel := context.WithTimeout(node.ToShard(ctx, shard), forwardTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, path, bytes.NewReader(body))
	if err != nil {
		return "", stack.Wrap(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := m.options.Forwarder.Ask(ctx, address, req, body)
	if err != nil {
		return "", err
	}
	if resp.Status < 200 || resp.Status >= 300 {
		return "", fmt.Errorf("shardroute: shard %s answered HTTP %d", shard, resp.Status)
	}
	var accepted Accepted
	if err := json.Unmarshal(resp.Body, &accepted); err != nil {
		return "", stack.Wrap(fmt.Errorf("shardroute: read the answer of shard %s: %w", shard, err))
	}
	if accepted.Duplicate {
		return accepted.ID, stack.Wrap(tasks.ErrTaskIDConflict)
	}
	return accepted.ID, nil
}

// encode is the request that queues t with resolved on another shard, and its path.
func encode(t tasks.Task, resolved tasks.EnqueueOptions) (string, []byte, error) {
	// The request has no field for a retention, so the router of the other shard would drop it.
	if resolved.Retention > 0 {
		return "", nil, stack.Wrap(fmt.Errorf("shardroute: task %s sets a retention, and a task sent to another shard cannot carry one", t.TaskType()))
	}
	processIn := resolved.ProcessIn
	if !resolved.ProcessAt.IsZero() {
		processIn = max(time.Until(resolved.ProcessAt), 0)
	}
	payload, err := json.Marshal(t)
	if err != nil {
		return "", nil, stack.Wrap(fmt.Errorf("shardroute: marshal task %s: %w", t.TaskType(), err))
	}
	maxRetry := resolved.MaxRetry
	body, err := json.Marshal(enqueueRequest{
		TaskType:    t.TaskType(),
		Queue:       resolved.Queue,
		Scope:       t.Scope(),
		TaskID:      resolved.TaskID,
		MaxRetry:    &maxRetry,
		TimeoutMs:   resolved.Timeout.Milliseconds(),
		ProcessInMs: processIn.Milliseconds(),
		UniqueMs:    resolved.UniqueTTL.Milliseconds(),
		Payload:     payload,
	})
	if err != nil {
		return "", nil, stack.Wrap(err)
	}
	path := TaskEnqueuePath
	if resolved.Queue == tasks.QueueEvents {
		path = EventDispatchPath
	}
	return path, body, nil
}
