//go:build integration

package async_test

import (
	"context"
	"errors"
	"net"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/async"
	"github.com/GetStream/Vision-Agents/acceleration/internal/async/asynctest"
	"github.com/GetStream/Vision-Agents/acceleration/internal/config"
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

	rt := asynctest.Redis(t, config.Redis{Addr: addr}, nil, reg)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// Enqueue unknown task type is rejected before hitting Redis.
	_, err := rt.Dispatcher().EnqueueRaw(ctx, "test:does_not_exist", []byte(`{}`), async.ScopeShard, async.EnqueueOptions{
		Queue: async.QueueMaintenance,
	})
	require.ErrorIs(t, err, async.ErrUnknownTaskType)

	// Terminal failure via SkipRetry must not archive the task payload in Redis
	// and must let a later enqueue reuse the same TaskID.
	_, err = async.Enqueue(ctx, rt.Dispatcher(), asynqFailingTask{ID: "1"},
		async.WithTaskID("reuse-id-1"), async.WithMaxRetry(0))
	require.NoError(t, err)
	require.NoError(t, rt.WaitIdle(ctx, async.QueueMaintenance))
	require.Eventually(t, func() bool { return h.ran.Load() == 1 }, 5*time.Second, 25*time.Millisecond)

	insp := rt.Backend.Inspector(async.ScopeShard)
	require.NotNil(t, insp)
	info, err := insp.GetQueueInfo(rt.Prefix + string(async.QueueMaintenance))
	require.NoError(t, err)
	assert.Equal(t, 0, info.Archived, "terminal failure must not archive task payload in Redis")

	h.fail.Store(false)
	_, err = async.Enqueue(ctx, rt.Dispatcher(), asynqFailingTask{ID: "2"},
		async.WithTaskID("reuse-id-1"), async.WithMaxRetry(0))
	require.NoError(t, err)
	require.NoError(t, rt.WaitIdle(ctx, async.QueueMaintenance))
	require.Eventually(t, func() bool { return h.ran.Load() == 2 }, 5*time.Second, 25*time.Millisecond)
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
	conn := async.QueueRedis(config.Redis{Addr: addr}, nil)
	backend, err := async.NewAsynqBackend(async.AsynqOptions{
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
