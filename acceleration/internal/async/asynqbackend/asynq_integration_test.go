//go:build integration

package asynqbackend_test

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"os"
	"runtime/pprof"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hibiken/asynq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/async"
	"github.com/GetStream/Vision-Agents/acceleration/internal/async/asynqbackend"
	"github.com/GetStream/Vision-Agents/acceleration/internal/config"
	_ "github.com/GetStream/Vision-Agents/acceleration/internal/testenv"
)

func redisAddrOrSkip(t *testing.T) string {
	t.Helper()
	addr := os.Getenv("ROUTER_REDIS_ADDR")
	if addr == "" {
		addr = os.Getenv("TEST_REDIS_ADDR")
	}
	if addr == "" {
		t.Skip("ROUTER_REDIS_ADDR / TEST_REDIS_ADDR not set")
	}
	conn, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		t.Skipf("redis at %s not reachable: %v", addr, err)
	}
	_ = conn.Close()
	return addr
}

// redisBackend is a started AsynqBackend whose queues carry a prefix of their own, so tests
// sharing one Redis (standalone or Cluster) never see each other's tasks.
type redisBackend struct {
	backend *asynqbackend.AsynqBackend
	prefix  string
}

// startRedisBackend stops the backend and deletes its queues when the test ends.
func startRedisBackend(t testing.TB, addr string, reg *async.Registry) *redisBackend {
	t.Helper()
	prefix := "test-" + rand.Text() + ":"
	cfg := config.Defaults().Async
	cfg.Backend = config.AsyncBackendAsynq
	cfg.Worker.Enabled = true
	cfg.Worker.Queues = []string{"all"}
	cfg.Worker.Concurrency = 4
	cfg.Worker.ShutdownTimeout = 5 * time.Second
	cfg.Scheduler.Enabled = false

	conn := asynqbackend.QueueRedis(config.Redis{Addr: addr}, nil)
	backend, err := asynqbackend.NewAsynqBackend(asynqbackend.AsynqOptions{
		Config:        cfg,
		Registry:      reg,
		GlobalRedis:   conn,
		ShardRedis:    conn,
		QueuePrefix:   prefix,
		CheckInterval: 50 * time.Millisecond,
		Metrics:       async.NewMetrics(nil),
	})
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	if err := backend.Start(ctx); err != nil {
		cancel()
		_ = backend.Close()
		t.Fatalf("start the backend: %v", err)
	}
	t.Cleanup(func() {
		cancel()
		if insp := backend.Inspector(async.ScopeShard); insp != nil {
			for q := range async.QueueCatalog {
				_ = insp.DeleteQueue(prefix+string(q), true)
			}
		}
		_ = backend.Close()
	})
	return &redisBackend{backend: backend, prefix: prefix}
}

// waitIdle waits until the queue has no pending and no active task.
func (r *redisBackend) waitIdle(ctx context.Context, queue async.Queue) error {
	insp := r.backend.Inspector(async.ScopeShard)
	if insp == nil {
		return fmt.Errorf("no inspector")
	}
	wireQ := r.prefix + string(queue)
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	for {
		info, err := insp.GetQueueInfo(wireQ)
		if err == asynq.ErrQueueNotFound {
			return nil
		}
		if err == nil && info.Pending == 0 && info.Active == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("wait idle %s: %w", queue, ctx.Err())
		case <-ticker.C:
		}
	}
}

type asynqFailingTask struct {
	ID string `json:"id"`
}

func (asynqFailingTask) TaskType() string   { return "test:asynq_failing" }
func (asynqFailingTask) Queue() async.Queue { return async.QueueMaintenance }
func (asynqFailingTask) Scope() async.Scope { return async.ScopeShard }

type asynqFailingHandler struct {
	fail atomic.Bool
	ran  atomic.Int32
}

func (h *asynqFailingHandler) Handle(_ context.Context, _ asynqFailingTask) error {
	h.ran.Add(1)
	if h.fail.Load() {
		return async.SkipRetry(errors.New("permanent test failure"))
	}
	return nil
}

func TestAsynqTerminalFailureDoesNotArchiveAndAllowsTaskIDReuse(t *testing.T) {
	addr := redisAddrOrSkip(t)
	reg := async.NewRegistry()
	h := &asynqFailingHandler{}
	h.fail.Store(true)
	async.Register(reg, h)

	rt := startRedisBackend(t, addr, reg)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// Enqueue unknown task type is rejected before hitting Redis.
	_, err := rt.backend.EnqueueRaw(ctx, "test:does_not_exist", []byte(`{}`), async.ScopeShard, async.EnqueueOptions{
		Queue: async.QueueMaintenance,
	})
	require.ErrorIs(t, err, async.ErrUnknownTaskType)

	// Terminal failure via SkipRetry must not archive the task payload in Redis
	// and must let a later enqueue reuse the same TaskID.
	_, err = async.Enqueue(ctx, rt.backend, asynqFailingTask{ID: "1"},
		async.WithTaskID("reuse-id-1"), async.WithMaxRetry(0))
	require.NoError(t, err)
	require.NoError(t, rt.waitIdle(ctx, async.QueueMaintenance))
	require.Eventually(t, func() bool { return h.ran.Load() == 1 }, 5*time.Second, 25*time.Millisecond)

	insp := rt.backend.Inspector(async.ScopeShard)
	require.NotNil(t, insp)
	info, err := insp.GetQueueInfo(rt.prefix + string(async.QueueMaintenance))
	require.NoError(t, err)
	assert.Equal(t, 0, info.Archived, "terminal failure must not archive task payload in Redis")

	h.fail.Store(false)
	_, err = async.Enqueue(ctx, rt.backend, asynqFailingTask{ID: "2"},
		async.WithTaskID("reuse-id-1"), async.WithMaxRetry(0))
	require.NoError(t, err)
	require.NoError(t, rt.waitIdle(ctx, async.QueueMaintenance))
	require.Eventually(t, func() bool { return h.ran.Load() == 2 }, 5*time.Second, 25*time.Millisecond)
}

// Code outside the backend matches async's errors, so asynq's must arrive as those.
func TestAsynqPublishedTasksConflictWithTheErrorsOfTask(t *testing.T) {
	addr := redisAddrOrSkip(t)
	reg := async.NewRegistry()
	async.Register(reg, &asynqFailingHandler{})
	rt := startRedisBackend(t, addr, reg)
	ctx := t.Context()
	tasks := async.NewManager(rt.backend)
	later := async.WithProcessIn(time.Hour)

	_, err := tasks.Publish(ctx, asynqFailingTask{ID: "1"}, async.WithTaskID("conflict-id"), later)
	require.NoError(t, err)
	_, err = tasks.Publish(ctx, asynqFailingTask{ID: "1"}, async.WithTaskID("conflict-id"), later)
	require.ErrorIs(t, err, async.ErrTaskIDConflict)

	_, err = tasks.Publish(ctx, asynqFailingTask{ID: "2"}, async.WithUnique(time.Minute), later)
	require.NoError(t, err)
	_, err = tasks.Publish(ctx, asynqFailingTask{ID: "2"}, async.WithUnique(time.Minute), later)
	require.ErrorIs(t, err, async.ErrDuplicateTask)
}

func TestAsynqACancelledTaskFreesItsID(t *testing.T) {
	addr := redisAddrOrSkip(t)
	reg := async.NewRegistry()
	async.Register(reg, &asynqFailingHandler{})
	rt := startRedisBackend(t, addr, reg)
	ctx := t.Context()
	tasks := async.NewManager(rt.backend)
	later := async.WithProcessIn(time.Hour)

	id, err := tasks.Publish(ctx, asynqFailingTask{ID: "1"}, async.WithTaskID("cancelled-id"), later)
	require.NoError(t, err)
	require.NoError(t, tasks.Cancel(ctx, asynqFailingTask{}, id))

	_, err = tasks.Publish(ctx, asynqFailingTask{ID: "1"}, async.WithTaskID("cancelled-id"), later)
	require.NoError(t, err)
}

type asynqPeriodicTask struct{}

func (asynqPeriodicTask) TaskType() string   { return "test:asynq_periodic" }
func (asynqPeriodicTask) Queue() async.Queue { return async.QueueMaintenance }
func (asynqPeriodicTask) Scope() async.Scope { return async.ScopeShard }

type asynqPeriodicHandler struct {
	ran atomic.Int32
}

func (h *asynqPeriodicHandler) Handle(_ context.Context, _ asynqPeriodicTask) error {
	h.ran.Add(1)
	return nil
}

func TestAsynqSchedulerRunsStartupPassImmediately(t *testing.T) {
	addr := redisAddrOrSkip(t)
	reg := async.NewRegistry()
	h := &asynqPeriodicHandler{}
	async.Register(reg, h)
	async.RegisterPeriodic(reg, "@every 24h", asynqPeriodicTask{})

	cfg := config.Defaults().Async
	cfg.Backend = config.AsyncBackendAsynq
	cfg.Worker.Enabled = true
	cfg.Worker.Queues = []string{"maintenance"}
	cfg.Worker.Concurrency = 2
	cfg.Worker.ShutdownTimeout = 5 * time.Second
	cfg.Scheduler.Enabled = true

	prefix := "test-sched-" + time.Now().Format("150405.000") + ":"
	conn := asynqbackend.QueueRedis(config.Redis{Addr: addr}, nil)
	backend, err := asynqbackend.NewAsynqBackend(asynqbackend.AsynqOptions{
		Config:        cfg,
		Registry:      reg,
		GlobalRedis:   conn,
		ShardRedis:    conn,
		QueuePrefix:   prefix,
		CheckInterval: 50 * time.Millisecond,
		Metrics:       async.NewMetrics(nil),
	})
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	require.NoError(t, backend.Start(ctx))
	t.Cleanup(func() {
		cancel()
		_ = backend.StopWorkers()
		if insp := backend.Inspector(async.ScopeShard); insp != nil {
			_ = insp.DeleteQueue(prefix+string(async.QueueMaintenance), true)
		}
		_ = backend.Close()
	})

	require.Eventually(t, func() bool { return h.ran.Load() >= 1 }, 5*time.Second, 25*time.Millisecond,
		"periodic job must execute a startup pass immediately instead of waiting 24h")
}

type asynqHeldShardTask struct{}

func (asynqHeldShardTask) TaskType() string   { return "test:asynq_held_shard" }
func (asynqHeldShardTask) Queue() async.Queue { return async.QueueImageDraw }
func (asynqHeldShardTask) Scope() async.Scope { return async.ScopeShard }

type asynqHeldGlobalTask struct{}

func (asynqHeldGlobalTask) TaskType() string   { return "test:asynq_held_global" }
func (asynqHeldGlobalTask) Queue() async.Queue { return async.QueueKnowledge }
func (asynqHeldGlobalTask) Scope() async.Scope { return async.ScopeGlobal }

// AsynqStopSuite stops a backend where every queue has its own worker pool. A pool sleeps for up
// to idleSleep after it polls an empty queue, and it can only stop when that sleep ends.
type AsynqStopSuite struct {
	suite.Suite
	backend *asynqbackend.AsynqBackend
	// releaseShard and releaseGlobal let the held task of a scope end.
	releaseShard, releaseGlobal func()
}

// asynq sleeps between half its check interval and one and a half of it.
const (
	checkInterval = 2 * time.Second
	idleSleep     = 3 * time.Second
)

func TestAsynqStopSuite(t *testing.T) {
	suite.Run(t, new(AsynqStopSuite))
}

func (s *AsynqStopSuite) SetupTest() {
	conn := asynqbackend.QueueRedis(config.Redis{Addr: redisAddrOrSkip(s.T())}, nil)
	shard, global := make(chan struct{}), make(chan struct{})
	s.releaseShard = sync.OnceFunc(func() { close(shard) })
	s.releaseGlobal = sync.OnceFunc(func() { close(global) })
	reg := async.NewRegistry()
	async.RegisterFunc(reg, func(context.Context, asynqHeldShardTask) error {
		<-shard
		return nil
	})
	async.RegisterFunc(reg, func(context.Context, asynqHeldGlobalTask) error {
		<-global
		return nil
	})
	cfg := config.Defaults().Async
	cfg.Scheduler.Enabled = false
	for q := range async.QueueCatalog {
		cfg.Worker.QueueConcurrency[string(q)] = 1
	}
	prefix := "test-stop-" + rand.Text() + ":"
	backend, err := asynqbackend.NewAsynqBackend(asynqbackend.AsynqOptions{
		Config: cfg, Registry: reg, GlobalRedis: conn, ShardRedis: conn, QueuePrefix: prefix,
		CheckInterval: checkInterval, Metrics: async.NewMetrics(nil),
	})
	s.Require().NoError(err)
	s.T().Cleanup(func() {
		s.releaseShard()
		s.releaseGlobal()
		for q := range async.QueueCatalog {
			_ = backend.Inspector(async.ScopeShard).DeleteQueue(prefix+string(q), true)
		}
		s.NoError(backend.Close())
	})
	s.Require().NoError(backend.Start(s.T().Context()))
	s.backend = backend
}

// Defect: the pools are stopped one after another, so a router that was told to stop keeps
// taking requests and other nodes' calls for the sum of their sleeps.
func (s *AsynqStopSuite) TestStopClaimingWaitsForOnePollNotForOneAfterAnother() {
	s.waitUntilEveryPoolSleeps()
	started := time.Now()
	s.backend.StopClaiming()
	s.Less(time.Since(started), idleSleep*5/4)
}

// Defect: the same wait adds up in a router that ends before it stopped claiming.
func (s *AsynqStopSuite) TestStopWorkersWaitsForOnePollNotForOneAfterAnother() {
	s.waitUntilEveryPoolSleeps()
	started := time.Now()
	s.Require().NoError(s.backend.StopWorkers())
	s.Less(time.Since(started), idleSleep*5/4)
}

// Defect: StopClaiming waits for the running tasks, so the drain starts late. Or StopWorkers
// returns while the global task still runs, so the router closes what that task uses.
func (s *AsynqStopSuite) TestOnlyStopWorkersWaitsForARunningGlobalTask() {
	s.stopsOnlyAfterBothTasksEnd(s.releaseShard, s.releaseGlobal)
}

// Defect: the same as above, with the shard task still running.
func (s *AsynqStopSuite) TestOnlyStopWorkersWaitsForARunningShardTask() {
	s.stopsOnlyAfterBothTasksEnd(s.releaseGlobal, s.releaseShard)
}

func (s *AsynqStopSuite) stopsOnlyAfterBothTasksEnd(releaseFirst, releaseLast func()) {
	_, err := async.Enqueue(s.T().Context(), s.backend, asynqHeldShardTask{})
	s.Require().NoError(err)
	_, err = async.Enqueue(s.T().Context(), s.backend, asynqHeldGlobalTask{})
	s.Require().NoError(err)
	s.Require().Eventually(func() bool { return s.backend.Running() == 2 }, 2*idleSleep, 10*time.Millisecond)

	s.backend.StopClaiming()
	s.Require().Equal(2, s.backend.Running())

	stopped := make(chan struct{})
	go func() {
		_ = s.backend.StopWorkers()
		close(stopped)
	}()
	s.Never(func() bool { return isClosed(stopped) }, time.Second, 10*time.Millisecond, "both tasks still run")
	releaseFirst()
	s.Never(func() bool { return isClosed(stopped) }, time.Second, 10*time.Millisecond, "one task still runs")
	releaseLast()
	s.Eventually(func() bool { return isClosed(stopped) }, idleSleep, 10*time.Millisecond)
	s.Zero(s.backend.Running())
}

// waitUntilEveryPoolSleeps waits until each pool has polled its empty queue and is asleep in
// that poll. A pool that has not polled yet returns from the stop at once, so a timing check
// started earlier would pass without timing the wait.
func (s *AsynqStopSuite) waitUntilEveryPoolSleeps() {
	pools := 0
	for q := range async.QueueCatalog {
		for _, scope := range []async.Scope{async.ScopeShard, async.ScopeGlobal} {
			if async.QueueSupportsScope(q, scope) {
				pools++
			}
		}
	}
	s.Require().Eventually(func() bool {
		var stacks strings.Builder
		s.NoError(pprof.Lookup("goroutine").WriteTo(&stacks, 2))
		sleeping := 0
		for stack := range strings.SplitSeq(stacks.String(), "\n\n") {
			if strings.Contains(stack, "time.Sleep(") && strings.Contains(stack, "asynq.(*processor).exec(") {
				sleeping++
			}
		}
		return sleeping == pools
	}, idleSleep, 5*time.Millisecond, "every asynq pool should be asleep in its poll sleep before the stop is timed; a pool that has not polled yet stops at once")
}

func isClosed(done <-chan struct{}) bool {
	select {
	case <-done:
		return true
	default:
		return false
	}
}

// AsynqSchedulerStopSuite stops a backend whose scheduler enqueues a task every second.
type AsynqSchedulerStopSuite struct {
	suite.Suite
}

func TestAsynqSchedulerStopSuite(t *testing.T) {
	suite.Run(t, new(AsynqSchedulerStopSuite))
}

// Defect: StopClaiming leaves the scheduler running, so a router that was told to stop keeps
// putting its periodic tasks into the queue.
func (s *AsynqSchedulerStopSuite) TestStopClaimingStopsTheScheduler() {
	reg := async.NewRegistry()
	h := &asynqPeriodicHandler{}
	async.Register(reg, h)
	s.Require().NoError(async.RegisterPeriodic(reg, "@every 1s", asynqPeriodicTask{}))
	cfg := config.Defaults().Async
	cfg.Scheduler.Enabled = true
	conn := asynqbackend.QueueRedis(config.Redis{Addr: redisAddrOrSkip(s.T())}, nil)
	prefix := "test-sched-stop-" + rand.Text() + ":"
	queue := prefix + string(async.QueueMaintenance)
	backend, err := asynqbackend.NewAsynqBackend(asynqbackend.AsynqOptions{
		Config: cfg, Registry: reg, GlobalRedis: conn, ShardRedis: conn, QueuePrefix: prefix,
		CheckInterval: 50 * time.Millisecond, Metrics: async.NewMetrics(nil),
	})
	s.Require().NoError(err)
	s.T().Cleanup(func() {
		_ = backend.Inspector(async.ScopeShard).DeleteQueue(queue, true)
		s.NoError(backend.Close())
	})
	s.Require().NoError(backend.Start(s.T().Context()))
	s.Require().Eventually(func() bool { return h.ran.Load() >= 1 }, 5*time.Second, 10*time.Millisecond)

	backend.StopClaiming()
	insp := backend.Inspector(async.ScopeShard)
	_, err = insp.DeleteAllPendingTasks(queue)
	s.Require().NoError(err)
	s.Never(func() bool {
		info, err := insp.GetQueueInfo(queue)
		return err != nil || info.Pending > 0
	}, 2500*time.Millisecond, 50*time.Millisecond, "the scheduler still enqueues")
}
