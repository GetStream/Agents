// Package shardroute queues a task in the shard it belongs to. NewManager wraps a
// tasks.Manager so that a task published with tasks.InShards for another shard is sent to
// a router of that shard, and Receiver accepts the task on that router.
package shardroute

import (
	"encoding/json"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
)

const (
	// TaskEnqueuePath is where a router of another shard sends a task, unless the task
	// is on the events queue. The router serves it to its peers only, with Receiver.Accept.
	TaskEnqueuePath = "/internal/tasks/enqueue"
	// EventDispatchPath is where a router of another shard sends a task on the events
	// queue. Receiver.Accept serves it as well.
	EventDispatchPath = "/internal/events/dispatch"

	bodyLimit = 2 << 20

	maxRetries   = 20
	maxTimeout   = 30 * time.Minute
	maxProcessIn = 24 * time.Hour
	maxUniqueTTL = 24 * time.Hour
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

// Accepted is the answer to a router that sent a task. Duplicate says the task was
// already queued, and this one was not.
type Accepted struct {
	ID        string          `json:"id,omitempty"`
	Queue     tasks.Queue     `json:"queue"`
	State     tasks.TaskState `json:"state,omitempty"`
	Duplicate bool            `json:"duplicate,omitempty"`
}

// RefusedError says why a router refused a task. The sending router must correct the
// task before it sends it again. Message is written for that router and holds no
// internal detail.
type RefusedError struct {
	Message string
}

func (e *RefusedError) Error() string { return e.Message }
