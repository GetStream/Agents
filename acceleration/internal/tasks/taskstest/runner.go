// Package taskstest provides deterministic, Redis-free test helpers for code that
// enqueues or handles internal/tasks tasks, plus an isolated Redis helper for
// integration tests.
//
// By default, New(t) runs in Eager mode: when tested function F() enqueues task T(),
// T() is JSON-round-tripped, executed inline, and awaited before Enqueue returns. Every
// invocation's typed arguments, options, error, and optional recorded result are stored
// for assertion via Recorded[T](runner).
package taskstest

import (
	"container/heap"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
)

// Option configures a test Runner.
type Option func(*Runner)

// Manual switches the runner from Eager (execute & await inline on Enqueue) to Manual
// mode, where enqueued tasks wait in an in-memory priority queue until RunNext or Drain
// is called. Use Manual mode to test delays, retries, ordering, or pre-execution state.
func Manual() Option {
	return func(r *Runner) { r.manual = true }
}

// AllowUnregistered records enqueues whose task type has no registered handler without
// failing the test.
func AllowUnregistered() Option {
	return func(r *Runner) { r.allowUnregistered = true }
}

// RecordOnly records enqueues for the listed task types without invoking their handlers
// (even if registered), letting caller tests inspect task args in isolation.
func RecordOnly(list ...tasks.Task) Option {
	return func(r *Runner) {
		for _, task := range list {
			r.recordOnly[task.TaskType()] = tasks.ResolveOptions(task).Queue
		}
	}
}

// WithNow sets the starting fake clock time (primarily used with Manual mode).
func WithNow(t time.Time) Option {
	return func(r *Runner) { r.now = t }
}

// RawRecord stores one captured task enqueue / execution.
type RawRecord struct {
	ID           string
	TaskType     tasks.TaskType
	Payload      []byte
	Queue        tasks.Queue
	Scope        tasks.Scope
	Options      tasks.EnqueueOptions
	Attempt      int
	Ran          bool
	Err          error
	SkippedRetry bool
	Result       any
	Duration     time.Duration
}

// Record is the typed view of a RawRecord returned by Recorded[T].
type Record[T tasks.Task] struct {
	ID           string
	Args         T
	Queue        tasks.Queue
	Scope        tasks.Scope
	Options      tasks.EnqueueOptions
	Attempt      int
	Ran          bool
	Err          error
	SkippedRetry bool
	Result       any
	Duration     time.Duration
}

type queuedItem struct {
	id        string
	taskType  tasks.TaskType
	payload   []byte
	scope     tasks.Scope
	opts      tasks.EnqueueOptions
	uniqueKey string
	retried   int
	processAt time.Time
	seq       uint64
	index     int
}

type itemHeap []*queuedItem

func (h itemHeap) Len() int { return len(h) }
func (h itemHeap) Less(i, j int) bool {
	if h[i].processAt.Equal(h[j].processAt) {
		return h[i].seq < h[j].seq
	}
	return h[i].processAt.Before(h[j].processAt)
}
func (h itemHeap) Swap(i, j int) {
	h[i], h[j] = h[j], h[i]
	h[i].index = i
	h[j].index = j
}
func (h *itemHeap) Push(x any) {
	item := x.(*queuedItem)
	item.index = len(*h)
	*h = append(*h, item)
}
func (h *itemHeap) Pop() any {
	old := *h
	n := len(old)
	item := old[n-1]
	old[n-1] = nil
	item.index = -1
	*h = old[:n-1]
	return item
}

// Runner implements async.Dispatcher for unit and suite tests.
type Runner struct {
	t                 testing.TB
	registry          *tasks.Registry
	manual            bool
	allowUnregistered bool
	recordOnly        map[tasks.TaskType]tasks.Queue

	mu         sync.Mutex
	now        time.Time
	seq        uint64
	depth      int
	pending    itemHeap
	liveIDs    map[string]tasks.TaskState
	uniqueKeys map[string]time.Time
	records    []RawRecord
}

const maxEagerDepth = 32

func uniqueDigest(q tasks.Queue, taskType tasks.TaskType, payload []byte) string {
	h := sha256.New()
	h.Write([]byte(q))
	h.Write([]byte{0})
	h.Write([]byte(taskType))
	h.Write([]byte{0})
	h.Write(payload)
	return hex.EncodeToString(h.Sum(nil))
}

// New creates a Runner in Eager mode by default (pass Manual() for deferred execution).
func New(t testing.TB, opts ...Option) *Runner {
	t.Helper()
	r := &Runner{
		t:          t,
		registry:   tasks.NewRegistry(),
		recordOnly: make(map[tasks.TaskType]tasks.Queue),
		now:        time.Now().UTC(),
		liveIDs:    make(map[string]tasks.TaskState),
		uniqueKeys: make(map[string]time.Time),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(r)
		}
	}
	return r
}

// Registry returns the test runner's task registry for registering handlers.
func (r *Runner) Registry() *tasks.Registry { return r.registry }

// EnqueueRaw implements async.Dispatcher.
func (r *Runner) EnqueueRaw(ctx context.Context, taskType tasks.TaskType, payload []byte, scope tasks.Scope, opts tasks.EnqueueOptions) (tasks.TaskInfo, error) {
	r.mu.Lock()
	_, isRecordOnly := r.recordOnly[taskType]
	if !isRecordOnly && !r.registry.Has(taskType) {
		r.mu.Unlock()
		return tasks.TaskInfo{}, fmt.Errorf("%w: %q", tasks.ErrUnknownTaskType, taskType)
	}
	id := opts.TaskID
	if id == "" {
		id = uuid.NewString()
	}
	idKey := string(opts.Queue) + ":" + id
	if state, exists := r.liveIDs[idKey]; exists && state != tasks.StateCompleted && state != tasks.StateArchived {
		r.mu.Unlock()
		return tasks.TaskInfo{}, tasks.ErrTaskIDConflict
	}

	var ukey string
	if opts.UniqueTTL > 0 {
		for k, exp := range r.uniqueKeys {
			if !r.now.Before(exp) {
				delete(r.uniqueKeys, k)
			}
		}
		ukey = uniqueDigest(opts.Queue, taskType, payload)
		if exp, exists := r.uniqueKeys[ukey]; exists && r.now.Before(exp) {
			r.mu.Unlock()
			return tasks.TaskInfo{}, tasks.ErrDuplicateTask
		}
		r.uniqueKeys[ukey] = r.now.Add(opts.UniqueTTL)
	}

	cp := make([]byte, len(payload))
	copy(cp, payload)

	runAt := r.now
	state := tasks.StatePending
	delayed := false
	if opts.ProcessIn > 0 {
		runAt = r.now.Add(opts.ProcessIn)
		state = tasks.StateScheduled
		delayed = true
	} else if !opts.ProcessAt.IsZero() && opts.ProcessAt.After(r.now) {
		runAt = opts.ProcessAt
		state = tasks.StateScheduled
		delayed = true
	}

	r.seq++
	item := &queuedItem{
		id:        id,
		taskType:  taskType,
		payload:   cp,
		scope:     scope,
		opts:      opts,
		uniqueKey: ukey,
		processAt: runAt,
		seq:       r.seq,
		index:     -1,
	}
	info := tasks.TaskInfo{
		ID:            id,
		Queue:         opts.Queue,
		Type:          taskType,
		State:         state,
		MaxRetry:      opts.MaxRetry,
		NextProcessAt: runAt,
	}

	if isRecordOnly {
		r.records = append(r.records, RawRecord{
			ID:       id,
			TaskType: taskType,
			Payload:  cp,
			Queue:    opts.Queue,
			Scope:    scope,
			Options:  opts,
			Ran:      false,
		})
		r.mu.Unlock()
		return info, nil
	}

	if r.manual || delayed {
		r.liveIDs[idKey] = state
		heap.Push(&r.pending, item)
		r.mu.Unlock()
		return info, nil
	}

	// Eager mode: execute inline on a fresh context (not the caller's request context,
	// matching production where handlers run in a background worker) and await completion.
	if r.depth >= maxEagerDepth {
		if ukey != "" {
			delete(r.uniqueKeys, ukey)
		}
		r.mu.Unlock()
		return tasks.TaskInfo{}, fmt.Errorf("taskstest: eager recursion depth exceeded %d on %s", maxEagerDepth, taskType)
	}
	r.liveIDs[idKey] = tasks.StateActive
	r.depth++
	r.mu.Unlock()

	execCtx := context.Background()
	if r.t != nil {
		execCtx = context.WithoutCancel(r.t.Context())
	}
	rec := r.executeItem(execCtx, item)

	r.mu.Lock()
	r.depth--
	delete(r.liveIDs, idKey)
	if ukey != "" {
		delete(r.uniqueKeys, ukey)
	}
	r.records = append(r.records, rec)
	r.mu.Unlock()

	return info, nil
}

func (r *Runner) executeItem(ctx context.Context, item *queuedItem) RawRecord {
	rec := RawRecord{
		ID:       item.id,
		TaskType: item.taskType,
		Payload:  item.payload,
		Queue:    item.opts.Queue,
		Scope:    item.scope,
		Options:  item.opts,
		Attempt:  item.retried + 1,
	}
	handler, _, _, ok := r.registry.Lookup(item.taskType)
	if !ok {
		if r.allowUnregistered {
			return rec
		}
		err := fmt.Errorf("taskstest: no handler registered for task %q", item.taskType)
		rec.Err = err
		r.t.Errorf("%v", err)
		return rec
	}

	meta := tasks.Meta{
		TaskID:   item.id,
		TaskType: item.taskType,
		Queue:    item.opts.Queue,
		Scope:    item.scope,
		Retried:  item.retried,
		MaxRetry: item.opts.MaxRetry,
	}
	runCtx := tasks.WithMeta(ctx, meta)
	runCtx = tasks.WithResultRecorder(runCtx, func(v any) {
		rec.Result = v
	})
	var cancel context.CancelFunc
	if item.opts.Timeout > 0 {
		runCtx, cancel = context.WithTimeout(runCtx, item.opts.Timeout)
		defer cancel()
	}

	start := time.Now()
	err := handler(runCtx, item.payload, meta)
	rec.Duration = time.Since(start)
	rec.Ran = true
	rec.Err = err
	rec.SkippedRetry = tasks.IsSkipRetry(err)
	return rec
}

func (r *Runner) lookupQueue(taskType tasks.TaskType) (tasks.Queue, bool) {
	if _, _, queue, ok := r.registry.Lookup(taskType); ok {
		return queue, true
	}
	queue, ok := r.recordOnly[taskType]
	return queue, ok
}

// TaskState implements async.Dispatcher.
func (r *Runner) TaskState(_ context.Context, taskType tasks.TaskType, taskID string) (tasks.TaskState, error) {
	queue, ok := r.lookupQueue(taskType)
	if !ok {
		return tasks.StateUnknown, fmt.Errorf("%w: %q", tasks.ErrUnknownTaskType, taskType)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	state, ok := r.liveIDs[string(queue)+":"+taskID]
	if !ok {
		return tasks.StateUnknown, tasks.ErrTaskNotFound
	}
	return state, nil
}

// Cancel implements async.Dispatcher.
func (r *Runner) Cancel(_ context.Context, taskType tasks.TaskType, taskID string) error {
	queue, ok := r.lookupQueue(taskType)
	if !ok {
		return fmt.Errorf("%w: %q", tasks.ErrUnknownTaskType, taskType)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.liveIDs, string(queue)+":"+taskID)
	for i, item := range r.pending {
		if item.opts.Queue == queue && item.id == taskID {
			if item.uniqueKey != "" {
				delete(r.uniqueKeys, item.uniqueKey)
			}
			heap.Remove(&r.pending, i)
			break
		}
	}
	return nil
}

// Close implements async.Dispatcher.
func (r *Runner) Close() error { return nil }

// Advance moves the fake clock forward by d (used in Manual mode for ProcessIn / retries).
func (r *Runner) Advance(d time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.now = r.now.Add(d)
}

// PendingCount returns how many tasks are waiting in Manual mode.
func (r *Runner) PendingCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.pending)
}

// RunNext executes the earliest due task in Manual mode and returns its RawRecord.
// Returns (zero, false) if no task is currently due.
func (r *Runner) RunNext(ctx context.Context) (RawRecord, bool) {
	r.mu.Lock()
	if len(r.pending) == 0 || r.pending[0].processAt.After(r.now) {
		r.mu.Unlock()
		return RawRecord{}, false
	}
	item := heap.Pop(&r.pending).(*queuedItem)
	idKey := string(item.opts.Queue) + ":" + item.id
	r.liveIDs[idKey] = tasks.StateActive
	r.mu.Unlock()

	rec := r.executeItem(ctx, item)

	r.mu.Lock()
	r.records = append(r.records, rec)
	if rec.Err != nil && !rec.SkippedRetry && item.retried < item.opts.MaxRetry {
		item.retried++
		delay := 15 * time.Second
		if custom, ok := tasks.RetryDelayOf(rec.Err); ok {
			delay = custom
		}
		item.processAt = r.now.Add(delay)
		r.liveIDs[idKey] = tasks.StateRetry
		heap.Push(&r.pending, item)
	} else {
		delete(r.liveIDs, idKey)
		if item.uniqueKey != "" {
			delete(r.uniqueKeys, item.uniqueKey)
		}
	}
	r.mu.Unlock()
	return rec, true
}

// Drain runs all currently due tasks in Manual mode (including nested tasks enqueued
// during execution) until none are due. Returns the first terminal error encountered, if any.
func (r *Runner) Drain(ctx context.Context) error {
	var firstErr error
	for steps := 0; steps < 1000; steps++ {
		rec, ok := r.RunNext(ctx)
		if !ok {
			return firstErr
		}
		if rec.Err != nil && firstErr == nil {
			firstErr = rec.Err
		}
	}
	return errors.New("taskstest: Drain exceeded 1000 steps (possible infinite retry loop)")
}

// RawRecords returns a copy of all recorded task invocations.
func (r *Runner) RawRecords() []RawRecord {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]RawRecord, len(r.records))
	copy(out, r.records)
	return out
}

// Reset clears all recorded invocations and pending manual tasks.
func (r *Runner) Reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.records = nil
	r.pending = nil
	r.liveIDs = make(map[string]tasks.TaskState)
	r.uniqueKeys = make(map[string]time.Time)
}

// Recorded returns all captured invocations of task type T with decoded Args, options,
// execution status, error, and optional recorded result.
func Recorded[T tasks.Task](r *Runner) []Record[T] {
	var zero T
	wantType := zero.TaskType()
	raw := r.RawRecords()
	var out []Record[T]
	for _, rec := range raw {
		if rec.TaskType != wantType {
			continue
		}
		var args T
		if len(rec.Payload) > 0 {
			if err := json.Unmarshal(rec.Payload, &args); err != nil {
				r.t.Errorf("taskstest: unmarshal recorded %s: %v", wantType, err)
			}
		}
		out = append(out, Record[T]{
			ID:           rec.ID,
			Args:         args,
			Queue:        rec.Queue,
			Scope:        rec.Scope,
			Options:      rec.Options,
			Attempt:      rec.Attempt,
			Ran:          rec.Ran,
			Err:          rec.Err,
			SkippedRetry: rec.SkippedRetry,
			Result:       rec.Result,
			Duration:     rec.Duration,
		})
	}
	return out
}
