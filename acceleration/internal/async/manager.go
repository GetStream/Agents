package async

import "context"

// Manager publishes tasks and cancels them. A controller or a domain service holds it
// instead of a Dispatcher.
type Manager interface {
	// Publish queues t and returns its id. A task already queued under the same id
	// (WithTaskID) fails with ErrTaskIDConflict, and a unique one (WithUnique) with
	// ErrDuplicateTask.
	Publish(ctx context.Context, t Task, opts ...Option) (string, error)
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

func (m manager) Cancel(ctx context.Context, t Task, id string) error {
	return m.dispatcher.Cancel(ctx, t.Scope(), ResolveOptions(t).Queue, id)
}
