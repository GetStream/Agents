// Package shardroute queues a task in the shard it belongs to. NewManager wraps a
// tasks.Manager so that a task published with tasks.InShards for another shard is sent to
// a router of that shard, and Receiver is what that router queues it with.
package shardroute

import (
	"encoding/json"
	"time"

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

// Enqueued is the answer to a router that sent a task.
type Enqueued struct {
	ID        string          `json:"id,omitempty"`
	Queue     tasks.Queue     `json:"queue"`
	State     tasks.TaskState `json:"state,omitempty"`
	Duplicate bool            `json:"duplicate,omitempty"`
}

// RefusedError is a task the sending router must correct before it sends it again.
// Message is written for that router and holds no internal detail.
type RefusedError struct {
	Message string
}

func (e *RefusedError) Error() string { return e.Message }
