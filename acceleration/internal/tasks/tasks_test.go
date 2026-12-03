package tasks_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/config"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks/asynqbackend"
)

const typeSample tasks.TaskType = "test:sample"

type sampleTask struct {
	ID    string `json:"id"`
	Value int    `json:"value"`
}

func (sampleTask) TaskType() tasks.TaskType { return typeSample }
func (sampleTask) Queue() tasks.Queue       { return tasks.QueueEvents }
func (sampleTask) Scope() tasks.Scope       { return tasks.ScopeShard }
func (sampleTask) TaskOptions() []tasks.Option {
	return []tasks.Option{
		tasks.WithMaxRetry(2),
		tasks.WithTimeout(5 * time.Second),
	}
}

func TestParseQueuesAndSplitGroups(t *testing.T) {
	shardQueues, err := tasks.ParseQueues([]string{"all"}, tasks.ScopeShard)
	require.NoError(t, err)
	assert.Contains(t, shardQueues, tasks.QueueEvents)
	assert.Contains(t, shardQueues, tasks.QueueKnowledgeFiles)
	assert.NotContains(t, shardQueues, tasks.QueueKnowledge, "global-only queue excluded from shard scope")

	globalQueues, err := tasks.ParseQueues([]string{"all"}, tasks.ScopeGlobal)
	require.NoError(t, err)
	assert.Contains(t, globalQueues, tasks.QueueKnowledge)
	assert.NotContains(t, globalQueues, tasks.QueueEvents)

	weighted, err := tasks.ParseQueues([]string{"events:20", "knowledge-files:1"}, tasks.ScopeShard)
	require.NoError(t, err)
	assert.Equal(t, map[tasks.Queue]int{
		tasks.QueueEvents:         20,
		tasks.QueueKnowledgeFiles: 1,
	}, weighted)

	groups := tasks.SplitQueueGroups(weighted, map[string]int{"knowledge-files": 2}, 16)
	require.Len(t, groups, 2)
	assert.Equal(t, "general", groups[0].Name)
	assert.Equal(t, 16, groups[0].Concurrency)
	assert.Equal(t, map[tasks.Queue]int{tasks.QueueEvents: 20}, groups[0].Queues)
	assert.Equal(t, "knowledge-files", groups[1].Name)
	assert.Equal(t, 2, groups[1].Concurrency)
}

func TestInProcBackendExecutesRetriesAndExportsMetrics(t *testing.T) {
	reg := tasks.NewRegistry()
	var attempts atomic.Int32
	done := make(chan string, 1)

	tasks.RegisterFunc(reg, func(ctx context.Context, task sampleTask) error {
		n := attempts.Add(1)
		retried, ok := tasks.RetryCount(ctx)
		assert.True(t, ok)
		if n == 1 {
			assert.Equal(t, 0, retried)
			return tasks.RetryAfter(errors.New("transient"), 20*time.Millisecond)
		}
		assert.Equal(t, 1, retried)
		done <- task.ID
		return nil
	})

	promReg := prometheus.NewPedanticRegistry()
	cfg := config.Defaults().Async
	cfg.Backend = config.AsyncBackendInProcess
	cfg.Worker.Concurrency = 4
	cfg.Scheduler.Enabled = false

	rt, err := asynqbackend.NewRuntime(asynqbackend.RuntimeOptions{
		Config:     cfg,
		Registry:   reg,
		Metrics:    tasks.NewMetrics(promReg),
		Registerer: promReg,
	})
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	require.NoError(t, rt.Start(ctx))
	defer func() { require.NoError(t, rt.Close()) }()

	info, err := tasks.Enqueue(ctx, rt.Dispatcher(), sampleTask{ID: "abc", Value: 42}, tasks.WithTaskID("task-abc"))
	require.NoError(t, err)
	assert.Equal(t, "task-abc", info.ID)

	select {
	case got := <-done:
		assert.Equal(t, "abc", got)
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for in-process task completion")
	}

	assert.Equal(t, int32(2), attempts.Load())
	mfs, err := promReg.Gather()
	require.NoError(t, err)
	names := make(map[string]bool, len(mfs))
	for _, mf := range mfs {
		names[mf.GetName()] = true
	}
	assert.True(t, names["router_async_tasks_enqueued_total"])
	assert.True(t, names["router_async_tasks_total"])
	assert.True(t, names["router_async_task_duration_seconds"])
}

func TestRuntimeRefusesDisabledBackend(t *testing.T) {
	cfg := config.Defaults().Async
	cfg.Backend = "disabled"
	_, err := asynqbackend.NewRuntime(asynqbackend.RuntimeOptions{Config: cfg})
	require.Error(t, err)
	assert.ErrorContains(t, err, "unsupported backend")
}

type simTask struct {
	ID string `json:"id"`
}

func (simTask) TaskType() tasks.TaskType { return "test:sim" }
func (simTask) Queue() tasks.Queue       { return tasks.QueueSimulations }
func (simTask) Scope() tasks.Scope       { return tasks.ScopeShard }

func TestInProcStartContextCancellationDoesNotCancelRunningTask(t *testing.T) {
	reg := tasks.NewRegistry()
	started := make(chan struct{})
	release := make(chan struct{})
	finished := make(chan error, 1)

	tasks.RegisterFunc(reg, func(ctx context.Context, _ sampleTask) error {
		close(started)
		select {
		case <-release:
			finished <- ctx.Err()
			return nil
		case <-ctx.Done():
			finished <- ctx.Err()
			return ctx.Err()
		}
	})

	cfg := config.Defaults().Async
	cfg.Backend = config.AsyncBackendInProcess
	cfg.Worker.Concurrency = 2
	cfg.Worker.ShutdownTimeout = 2 * time.Second
	cfg.Scheduler.Enabled = false

	rt, err := asynqbackend.NewRuntime(asynqbackend.RuntimeOptions{Config: cfg, Registry: reg})
	require.NoError(t, err)

	startCtx, cancelStart := context.WithCancel(context.Background())
	require.NoError(t, rt.Start(startCtx))
	_, err = tasks.Enqueue(context.Background(), rt.Dispatcher(), sampleTask{ID: "drain-1"})
	require.NoError(t, err)

	<-started
	cancelStart() // Simulates SIGTERM cancelling the lifecycle context.

	stopDone := make(chan error, 1)
	go func() { stopDone <- rt.StopWorkers() }()

	// Task must still be alive while StopWorkers waits.
	select {
	case err := <-finished:
		t.Fatalf("task terminated early on startCtx cancel: %v", err)
	case <-time.After(80 * time.Millisecond):
	}

	close(release)
	require.NoError(t, <-finished)
	require.NoError(t, <-stopDone)
	require.NoError(t, rt.Close())
}

func TestInProcCappedQueueDoesNotStarveGeneralPool(t *testing.T) {
	reg := tasks.NewRegistry()
	simStarted := make(chan struct{}, 2)
	releaseSim := make(chan struct{})
	generalRan := make(chan struct{}, 1)

	tasks.RegisterFunc(reg, func(ctx context.Context, _ simTask) error {
		simStarted <- struct{}{}
		<-releaseSim
		return nil
	})
	tasks.RegisterFunc(reg, func(ctx context.Context, _ sampleTask) error {
		generalRan <- struct{}{}
		return nil
	})

	cfg := config.Defaults().Async
	cfg.Backend = config.AsyncBackendInProcess
	cfg.Worker.Concurrency = 1
	cfg.Worker.QueueConcurrency = map[string]int{"simulations": 2}
	cfg.Scheduler.Enabled = false

	rt, err := asynqbackend.NewRuntime(asynqbackend.RuntimeOptions{Config: cfg, Registry: reg})
	require.NoError(t, err)
	require.NoError(t, rt.Start(context.Background()))
	defer func() {
		close(releaseSim)
		_ = rt.Close()
	}()

	_, err = tasks.Enqueue(context.Background(), rt.Dispatcher(), simTask{ID: "s1"})
	require.NoError(t, err)
	<-simStarted

	_, err = tasks.Enqueue(context.Background(), rt.Dispatcher(), sampleTask{ID: "g1"})
	require.NoError(t, err)

	select {
	case <-generalRan:
	case <-time.After(2 * time.Second):
		t.Fatal("general pool task starved by capped queue")
	}
}

func TestInProcUniqueReleasedOnCompletionAndRefusesUnservedQueue(t *testing.T) {
	reg := tasks.NewRegistry()
	ran := make(chan string, 2)
	tasks.RegisterFunc(reg, func(_ context.Context, task sampleTask) error {
		ran <- task.ID
		return nil
	})
	tasks.RegisterFunc(reg, func(_ context.Context, _ simTask) error {
		return nil
	})

	cfg := config.Defaults().Async
	cfg.Backend = config.AsyncBackendInProcess
	cfg.Worker.Queues = []string{"events"}
	cfg.Scheduler.Enabled = false

	rt, err := asynqbackend.NewRuntime(asynqbackend.RuntimeOptions{Config: cfg, Registry: reg})
	require.NoError(t, err)
	require.NoError(t, rt.Start(context.Background()))
	defer func() { _ = rt.Close() }()

	// Enqueueing to a queue this in-process runtime does not serve must error.
	_, err = tasks.Enqueue(context.Background(), rt.Dispatcher(), simTask{ID: "s1"})
	require.Error(t, err)

	// Completing a unique task releases its lock immediately (does not wait full TTL).
	_, err = tasks.Enqueue(context.Background(), rt.Dispatcher(), sampleTask{ID: "u1"}, tasks.WithUnique(time.Minute))
	require.NoError(t, err)
	assert.Equal(t, "u1", <-ran)

	// The handler sends on ran while it is still running, and the backend releases the lock after the handler
	// returns (InProcBackend.runOne). So the second enqueue may see the lock held for a moment. It retries
	// until the lock is released. The 5s deadline is far below the 1 minute lock TTL, so a backend that
	// releases the lock only at the TTL fails here.
	var second error
	require.Eventually(t, func() bool {
		_, second = tasks.Enqueue(context.Background(), rt.Dispatcher(), sampleTask{ID: "u1"}, tasks.WithUnique(time.Minute))
		return !errors.Is(second, tasks.ErrDuplicateTask)
	}, 5*time.Second, time.Millisecond)
	require.NoError(t, second)
	assert.Equal(t, "u1", <-ran)
}

func TestInProcPeriodicRunsOnStartAndRejectsBadCron(t *testing.T) {
	t.Run("runs immediately at start", func(t *testing.T) {
		reg := tasks.NewRegistry()
		ran := make(chan struct{}, 2)
		tasks.RegisterFunc(reg, func(_ context.Context, _ sampleTask) error {
			select {
			case ran <- struct{}{}:
			default:
			}
			return nil
		})
		require.NoError(t, tasks.RegisterPeriodic(reg, "@hourly", sampleTask{}))

		cfg := config.Defaults().Async
		cfg.Backend = config.AsyncBackendInProcess
		cfg.Scheduler.Enabled = true

		rt, err := asynqbackend.NewRuntime(asynqbackend.RuntimeOptions{Config: cfg, Registry: reg})
		require.NoError(t, err)
		require.NoError(t, rt.Start(context.Background()))
		defer func() { _ = rt.Close() }()

		select {
		case <-ran:
		case <-time.After(2 * time.Second):
			t.Fatal("periodic task did not run on startup")
		}
	})

	t.Run("unsupported cron spec fails Start", func(t *testing.T) {
		reg := tasks.NewRegistry()
		tasks.RegisterFunc(reg, func(_ context.Context, _ sampleTask) error { return nil })
		require.NoError(t, tasks.RegisterPeriodic(reg, "*/5 * * * *", sampleTask{}))

		cfg := config.Defaults().Async
		cfg.Backend = config.AsyncBackendInProcess
		cfg.Scheduler.Enabled = true

		rt, err := asynqbackend.NewRuntime(asynqbackend.RuntimeOptions{Config: cfg, Registry: reg})
		require.NoError(t, err)
		err = rt.Start(context.Background())
		require.Error(t, err)
		assert.ErrorContains(t, err, "unsupported")
	})
}

func TestInProcCancelPreventsRetry(t *testing.T) {
	reg := tasks.NewRegistry()
	started := make(chan struct{})
	proceed := make(chan struct{})
	var attempts atomic.Int32

	tasks.RegisterFunc(reg, func(_ context.Context, _ sampleTask) error {
		if attempts.Add(1) == 1 {
			close(started)
			<-proceed
		}
		return tasks.RetryAfter(errors.New("retry me"), 10*time.Millisecond)
	})

	cfg := config.Defaults().Async
	cfg.Backend = config.AsyncBackendInProcess
	cfg.Scheduler.Enabled = false

	rt, err := asynqbackend.NewRuntime(asynqbackend.RuntimeOptions{Config: cfg, Registry: reg})
	require.NoError(t, err)
	require.NoError(t, rt.Start(context.Background()))
	defer func() { _ = rt.Close() }()

	_, err = tasks.Enqueue(context.Background(), rt.Dispatcher(), sampleTask{ID: "c1"}, tasks.WithTaskID("cancel-1"))
	require.NoError(t, err)

	<-started
	require.NoError(t, rt.Dispatcher().Cancel(context.Background(), typeSample, "cancel-1"))
	close(proceed)

	time.Sleep(80 * time.Millisecond)
	assert.Equal(t, int32(1), attempts.Load(), "cancelled task must not be re-enqueued")
}

func TestRuntimeManagerPublishesInspectsAndCancels(t *testing.T) {
	reg := tasks.NewRegistry()
	started := make(chan struct{})
	release := make(chan struct{})

	tasks.RegisterFunc(reg, func(_ context.Context, _ sampleTask) error {
		close(started)
		<-release
		return nil
	})

	cfg := config.Defaults().Async
	cfg.Backend = config.AsyncBackendInProcess
	cfg.Scheduler.Enabled = false

	rt, err := asynqbackend.NewRuntime(asynqbackend.RuntimeOptions{Config: cfg, Registry: reg})
	require.NoError(t, err)
	require.NoError(t, rt.Start(t.Context()))
	defer func() { _ = rt.Close() }()

	mgr := rt.Manager()
	require.NotNil(t, mgr)
	require.Equal(t, mgr, rt.Manager(), "Runtime.Manager returns the same shared instance")

	id, err := mgr.Publish(t.Context(), sampleTask{ID: "m1"}, tasks.WithTaskID("mgr-1"))
	require.NoError(t, err)
	require.Equal(t, "mgr-1", id)

	<-started
	state, err := mgr.State(t.Context(), typeSample, "mgr-1")
	require.NoError(t, err)
	require.Equal(t, tasks.StateActive, state)

	_, err = mgr.State(t.Context(), "test:unregistered", "mgr-1")
	require.ErrorIs(t, err, tasks.ErrUnknownTaskType)
	require.ErrorIs(t, mgr.Cancel(t.Context(), "test:unregistered", "mgr-1"), tasks.ErrUnknownTaskType)

	require.NoError(t, mgr.Cancel(t.Context(), typeSample, "mgr-1"))
	close(release)
}
