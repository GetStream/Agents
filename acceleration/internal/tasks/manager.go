package tasks

import "context"

// Manager publishes, inspects, and cancels typed tasks. A controller or a domain service
// holds it instead of a Dispatcher.
type Manager interface {
	// Publish queues t and returns its id. A task already queued under the same id
	// (WithTaskID) fails with ErrTaskIDConflict, and a unique one (WithUnique) with
	// ErrDuplicateTask.
	Publish(ctx context.Context, t Task, opts ...Option) (string, error)
	// State reports the lifecycle state of a previously queued task. t only names the kind
	// of task, whose scope and queue say where to look; its fields are not read.
	State(ctx context.Context, t Task, id string) (TaskState, error)
	// Cancel removes a queued task, or stops a running one. t only names the kind of task,
	// whose scope and queue say where to look; its fields are not read.
	Cancel(ctx context.Context, t Task, id string) error
}

// NewManager returns the Manager over d. It is nil when d is, so a caller's nil check still
// says the router has no queue.
func NewManager(d Dispatcher) Manager {
	if d == nil {
		return nil
	}
	return manager{dispatcher: d}
}

type manager struct {
	dispatcher Dispatcher
}

func (m manager) Publish(ctx context.Context, t Task, opts ...Option) (string, error) {
	info, err := Enqueue(ctx, m.dispatcher, t, opts...)
	if err != nil {
		return "", err
	}
	return info.ID, nil
}

func (m manager) State(ctx context.Context, t Task, id string) (TaskState, error) {
	return m.dispatcher.TaskState(ctx, t.Scope(), ResolveOptions(t).Queue, id)
}

func (m manager) Cancel(ctx context.Context, t Task, id string) error {
	return m.dispatcher.Cancel(ctx, t.Scope(), ResolveOptions(t).Queue, id)
}
