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
	// Shard is the shard this router is in.
	Shard() string
	// NodeInShard is the address of a router of shard, empty when none is up.
	NodeInShard(ctx context.Context, shard string) (string, error)
}

// Options are what a routing Manager needs beyond the local one.
type Options struct {
	// Directory and Forwarder reach the routers of other shards. Without them every
	// task is queued here, and a strict one for another shard fails.
	Directory Directory
	Forwarder *node.Forwarder
	// Logger is required.
	Logger *slog.Logger
	// OnFallback is required. It is told of each task that is queued here because the
	// router at address, in shard, did not take it; address is empty when shard had no
	// router up.
	OnFallback func(shard, address string, task tasks.Task, err error)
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

// answerLimit is how much of a router's refusal goes into the error, which is logged.
const answerLimit = 200

var (
	errNoRouter = errors.New("shardroute: no router of the shard is up")
	// errRetention is a task that sets a retention, which the request has no field for.
	errRetention = errors.New("shardroute: a task sent to another shard cannot set a retention")
)

// Publish queues t in its shards (tasks.InShards). A strict task tries each shard in
// order and fails with tasks.ErrShardUnavailable when none takes it. A task that is not
// strict is queued here as soon as its first shard does not take it. A task the other
// shard already holds, under the same task id or inside its unique TTL, fails with
// tasks.ErrTaskIDConflict.
func (m *manager) Publish(ctx context.Context, t tasks.Task, opts ...tasks.Option) (string, error) {
	resolved := tasks.ResolveOptions(t, opts...)
	here := ""
	if m.options.Directory != nil {
		here = m.options.Directory.Shard()
	}
	// The global queue is in the Redis every shard shares, so this router queues it itself.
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
	var path string
	var body []byte
	for _, shard := range resolved.Shards {
		if shard == "" || shard == here {
			return m.Manager.Publish(ctx, t, opts...)
		}
		if body == nil {
			var err error
			if path, body, err = encode(t, resolved); err != nil {
				return "", err
			}
		}
		address, id, err := m.forward(ctx, shard, path, body)
		if err == nil || errors.Is(err, tasks.ErrTaskIDConflict) {
			return id, err
		}
		// A refusal falls back too: during a rolling deploy an older router may not know a
		// task type that this one can queue.
		if !resolved.Strict {
			m.options.OnFallback(shard, address, t, err)
			return m.Manager.Publish(ctx, t, opts...)
		}
		if status.Code(err) != codes.Unavailable {
			m.options.Logger.WarnContext(ctx, "a shard did not take a task",
				"shard", shard, "node", address, "task_type", t.TaskType(), "error", err)
		}
	}
	return "", stack.Wrap(tasks.ErrShardUnavailable)
}

// forward asks a router of shard to queue the task in body, and says which router it asked.
func (m *manager) forward(ctx context.Context, shard, path string, body []byte) (string, string, error) {
	address, err := m.options.Directory.NodeInShard(ctx, shard)
	if err != nil {
		return "", "", stack.Wrap(err)
	}
	if address == "" {
		return "", "", stack.Wrap(errNoRouter)
	}
	ctx, cancel := context.WithTimeout(node.ToShard(ctx, shard), forwardTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, path, bytes.NewReader(body))
	if err != nil {
		return address, "", stack.Wrap(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := m.options.Forwarder.Ask(ctx, address, req, body)
	if err != nil {
		return address, "", err
	}
	if resp.Status < 200 || resp.Status >= 300 {
		answer := resp.Body
		if len(answer) > answerLimit {
			answer = answer[:answerLimit]
		}
		return address, "", stack.Wrap(fmt.Errorf("shardroute: the router of shard %s answered HTTP %d: %s", shard, resp.Status, answer))
	}
	var accepted Accepted
	if err := json.Unmarshal(resp.Body, &accepted); err != nil {
		return address, "", stack.Wrap(fmt.Errorf("shardroute: read the answer of shard %s: %w", shard, err))
	}
	if accepted.Duplicate {
		return address, accepted.ID, stack.Wrap(tasks.ErrTaskIDConflict)
	}
	return address, accepted.ID, nil
}

// encode returns the path and the body of the request that queues t on another shard.
func encode(t tasks.Task, resolved tasks.EnqueueOptions) (string, []byte, error) {
	if resolved.Retention > 0 {
		return "", nil, stack.Wrap(fmt.Errorf("%w: task %s", errRetention, t.TaskType()))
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
