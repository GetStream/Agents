package taskstest_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks/taskstest"
)

const typeGreet tasks.TaskType = "test:greet"

type greetTask struct {
	Name string `json:"name"`
}

func (greetTask) TaskType() tasks.TaskType { return typeGreet }
func (greetTask) Queue() tasks.Queue       { return tasks.QueueEvents }
func (greetTask) Scope() tasks.Scope       { return tasks.ScopeShard }

func TestEagerModeAwaitsAndInspectsArgsAndResults(t *testing.T) {
	tr := taskstest.New(t)
	var sideEffect string
	tasks.RegisterFunc(tr.Registry(), func(ctx context.Context, task greetTask) error {
		sideEffect = "hello " + task.Name
		tasks.RecordResult(ctx, sideEffect)
		return nil
	})

	// Simulate F() which internally enqueues T().
	runF := func(ctx context.Context, d tasks.Dispatcher) error {
		_, err := tasks.Enqueue(ctx, d, greetTask{Name: "world"}, tasks.WithTaskID("greet-1"))
		return err
	}

	require.NoError(t, runF(context.Background(), tr))
	// T() was awaited before runF returned.
	assert.Equal(t, "hello world", sideEffect)

	recs := taskstest.Recorded[greetTask](tr)
	require.Len(t, recs, 1)
	assert.Equal(t, "world", recs[0].Args.Name)
	assert.Equal(t, "greet-1", recs[0].ID)
	assert.Equal(t, tasks.QueueEvents, recs[0].Queue)
	assert.True(t, recs[0].Ran)
	assert.NoError(t, recs[0].Err)
	assert.Equal(t, "hello world", recs[0].Result)
}

func TestManualModeStepsDelaysAndRetries(t *testing.T) {
	tr := taskstest.New(t, taskstest.Manual())
	calls := 0
	tasks.RegisterFunc(tr.Registry(), func(ctx context.Context, task greetTask) error {
		calls++
		if calls == 1 {
			return tasks.RetryAfter(errors.New("try again"), 30*time.Second)
		}
		tasks.RecordResult(ctx, "ok:"+task.Name)
		return nil
	})

	_, err := tasks.Enqueue(context.Background(), tr, greetTask{Name: "retry"}, tasks.WithProcessIn(10*time.Second))
	require.NoError(t, err)
	assert.Equal(t, 1, tr.PendingCount())

	// Not due yet.
	_, ran := tr.RunNext(context.Background())
	assert.False(t, ran)

	tr.Advance(10 * time.Second)
	rec, ran := tr.RunNext(context.Background())
	require.True(t, ran)
	require.Error(t, rec.Err)
	assert.Equal(t, 1, rec.Attempt)
	assert.Equal(t, 1, tr.PendingCount(), "re-queued for retry")

	tr.Advance(30 * time.Second)
	require.NoError(t, tr.Drain(context.Background()))
	assert.Equal(t, 0, tr.PendingCount())

	recs := taskstest.Recorded[greetTask](tr)
	require.Len(t, recs, 2)
	assert.Error(t, recs[0].Err)
	assert.NoError(t, recs[1].Err)
	assert.Equal(t, 2, recs[1].Attempt)
	assert.Equal(t, "ok:retry", recs[1].Result)
}

func TestRecordOnlyCapturesArgsWithoutRunningHandler(t *testing.T) {
	tr := taskstest.New(t, taskstest.RecordOnly(greetTask{}))
	called := false
	tasks.RegisterFunc(tr.Registry(), func(ctx context.Context, task greetTask) error {
		called = true
		return nil
	})

	_, err := tasks.Enqueue(context.Background(), tr, greetTask{Name: "captured"})
	require.NoError(t, err)
	assert.False(t, called)

	recs := taskstest.Recorded[greetTask](tr)
	require.Len(t, recs, 1)
	assert.Equal(t, "captured", recs[0].Args.Name)
	assert.False(t, recs[0].Ran)
}

func TestEagerModeRespectsDelayUniqueAndDetachesCallerCancel(t *testing.T) {
	tr := taskstest.New(t)
	var seenCtxErr error
	calls := 0
	tasks.RegisterFunc(tr.Registry(), func(ctx context.Context, _ greetTask) error {
		calls++
		seenCtxErr = ctx.Err()
		return nil
	})

	// Cancelled caller context does not cancel handler execution in eager mode.
	callerCtx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := tasks.Enqueue(callerCtx, tr, greetTask{Name: "detached"})
	require.NoError(t, err)
	assert.Equal(t, 1, calls)
	assert.NoError(t, seenCtxErr)

	// Delayed task stays pending even in eager mode and enforces unique key until drained.
	_, err = tasks.Enqueue(context.Background(), tr, greetTask{Name: "later"},
		tasks.WithProcessIn(5*time.Second),
		tasks.WithUnique(time.Minute),
	)
	require.NoError(t, err)
	assert.Equal(t, 1, tr.PendingCount())

	_, err = tasks.Enqueue(context.Background(), tr, greetTask{Name: "later"},
		tasks.WithProcessIn(5*time.Second),
		tasks.WithUnique(time.Minute),
	)
	require.ErrorIs(t, err, tasks.ErrDuplicateTask)

	tr.Advance(5 * time.Second)
	require.NoError(t, tr.Drain(context.Background()))
	assert.Equal(t, 2, calls)
	assert.Equal(t, 0, tr.PendingCount())
}

func TestManagerStateAndCancelByTaskType(t *testing.T) {
	tr := taskstest.New(t, taskstest.Manual())
	tasks.RegisterFunc(tr.Registry(), func(context.Context, greetTask) error { return nil })
	mgr := tasks.NewManager(tr)

	id, err := mgr.Publish(t.Context(), greetTask{Name: "a"}, tasks.WithTaskID("g-1"))
	require.NoError(t, err)

	state, err := mgr.State(t.Context(), typeGreet, id)
	require.NoError(t, err)
	require.Equal(t, tasks.StatePending, state)

	_, err = mgr.State(t.Context(), "test:unknown", id)
	require.ErrorIs(t, err, tasks.ErrUnknownTaskType)
	require.ErrorIs(t, mgr.Cancel(t.Context(), "test:unknown", id), tasks.ErrUnknownTaskType)

	require.NoError(t, mgr.Cancel(t.Context(), typeGreet, id))
	_, err = mgr.State(t.Context(), typeGreet, id)
	require.ErrorIs(t, err, tasks.ErrTaskNotFound)
}

func TestRecordOnlyAllowsStateAndCancelWithoutHandler(t *testing.T) {
	tr := taskstest.New(t, taskstest.RecordOnly(greetTask{}))
	mgr := tasks.NewManager(tr)

	_, err := mgr.State(t.Context(), typeGreet, "missing")
	require.ErrorIs(t, err, tasks.ErrTaskNotFound)
	require.NoError(t, mgr.Cancel(t.Context(), typeGreet, "missing"))
}
