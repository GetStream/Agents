package asynqbackend

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/hibiken/asynq"
	"github.com/redis/rueidis"

	"github.com/GetStream/Vision-Agents/acceleration/internal/config"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
)

// QueueRedis returns the asynq Redis connection option matching how rueidis connected
// (standalone vs Redis Cluster). asynq does not auto-detect cluster mode and would hit
// MOVED errors on a cluster if given RedisClientOpt.
func QueueRedis(redis config.Redis, shared rueidis.Client) asynq.RedisConnOpt {
	if shared != nil && shared.Mode() == rueidis.ClientModeCluster {
		return asynq.RedisClusterClientOpt{
			Addrs:    []string{redis.Addr},
			Username: redis.Username,
			Password: redis.Password,
		}
	}
	return asynq.RedisClientOpt{
		Addr:     redis.Addr,
		Username: redis.Username,
		Password: redis.Password,
	}
}

// ShardRedis returns the shard's Redis config, or the shared config when no separate
// shard Redis is configured.
func ShardRedis(redis config.Redis) config.Redis {
	if redis.Shard.Addr == "" {
		return redis
	}
	return config.Redis{
		Addr:     redis.Shard.Addr,
		Username: redis.Shard.Username,
		Password: redis.Shard.Password,
	}
}

// Options configures the Redis-backed asynq runtime.
type Options struct {
	Config      config.Async
	Registry    *tasks.Registry
	GlobalRedis asynq.RedisConnOpt
	ShardRedis  asynq.RedisConnOpt
	// QueuePrefix optionally prefixes every Redis queue name (used by tests to isolate
	// themselves without colliding on Redis DB numbers).
	QueuePrefix string
	// CheckInterval overrides asynq polling and default retry intervals (used in tests).
	CheckInterval time.Duration
	Metrics       *tasks.Metrics
	Logger        *slog.Logger
}

type asynqScope struct {
	scope      tasks.Scope
	conn       asynq.RedisConnOpt
	client     *asynq.Client
	inspector  *asynq.Inspector
	servers    []*asynq.Server
	scheduler  *asynq.Scheduler
	queues     map[tasks.Queue]int
	wireQueues []string
}

// Backend runs async tasks on Redis via hibiken/asynq, supporting separate shard and
// global Redis instances, per-queue concurrency groups, and cron scheduling.
type Backend struct {
	cfg       config.Async
	registry  *tasks.Registry
	prefix    string
	checkInt  time.Duration
	metrics   *tasks.Metrics
	logger    *slog.Logger
	global    *asynqScope
	shard     *asynqScope
	sameRedis bool
	inFlight  atomic.Int64
	mu        sync.Mutex
	started   bool
	closed    bool
}

// New constructs a Backend. Call Start() to begin processing workers
// and periodic schedules.
func New(opts Options) (*Backend, error) {
	if opts.Registry == nil {
		return nil, errors.New("tasks: registry is required")
	}
	if opts.GlobalRedis == nil && opts.ShardRedis == nil {
		return nil, errors.New("tasks: at least one Redis connection is required for asynq backend")
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Metrics == nil {
		opts.Metrics = tasks.DefaultMetrics()
	}
	globalConn := opts.GlobalRedis
	shardConn := opts.ShardRedis
	sameRedis := false
	if globalConn == nil {
		globalConn = shardConn
		sameRedis = true
	} else if shardConn == nil {
		shardConn = globalConn
		sameRedis = true
	}

	b := &Backend{
		cfg:       opts.Config,
		registry:  opts.Registry,
		prefix:    opts.QueuePrefix,
		checkInt:  opts.CheckInterval,
		metrics:   opts.Metrics,
		logger:    opts.Logger,
		sameRedis: sameRedis,
	}

	var err error
	if b.global, err = b.buildScope(tasks.ScopeGlobal, globalConn); err != nil {
		return nil, err
	}
	if sameRedis {
		// Still track shard queues distinctly when global & shard share one Redis.
		if b.shard, err = b.buildScope(tasks.ScopeShard, shardConn); err != nil {
			_ = b.global.closeClients()
			return nil, err
		}
	} else {
		if b.shard, err = b.buildScope(tasks.ScopeShard, shardConn); err != nil {
			_ = b.global.closeClients()
			return nil, err
		}
	}
	return b, nil
}

func (b *Backend) wireQueue(q tasks.Queue) string {
	return b.prefix + string(q)
}

func (b *Backend) scopeEnabled(scope tasks.Scope) bool {
	switch b.cfg.Scope {
	case "", config.AsyncScopeBoth:
		return true
	case config.AsyncScopeShard:
		return scope == tasks.ScopeShard
	case config.AsyncScopeGlobal:
		return scope == tasks.ScopeGlobal
	default:
		return false
	}
}

func (b *Backend) buildScope(scope tasks.Scope, conn asynq.RedisConnOpt) (*asynqScope, error) {
	sc := &asynqScope{
		scope:     scope,
		conn:      conn,
		client:    asynq.NewClient(conn),
		inspector: asynq.NewInspector(conn),
	}
	if !b.cfg.Worker.Enabled || !b.scopeEnabled(scope) {
		return sc, nil
	}
	queues, err := tasks.ParseQueues(b.cfg.Worker.Queues, scope)
	if err != nil {
		_ = sc.closeClients()
		return nil, err
	}
	// When the global and shard scopes share one Redis (a single-shard deployment), two servers
	// would poll the same queue names, for example webhooks and maintenance. So the shard
	// server runs the queues that exist in both scopes and the global server skips them.
	if b.sameRedis && scope == tasks.ScopeGlobal {
		for q := range queues {
			if tasks.QueueSupportsScope(q, tasks.ScopeShard) {
				delete(queues, q)
			}
		}
	}
	sc.queues = queues
	for _, q := range slices.Sorted(maps.Keys(queues)) {
		sc.wireQueues = append(sc.wireQueues, b.wireQueue(q))
	}

	groups := tasks.SplitQueueGroups(queues, b.cfg.Worker.QueueConcurrency, b.cfg.Worker.Concurrency)
	for _, grp := range groups {
		wireWeights := make(map[string]int, len(grp.Queues))
		for q, w := range grp.Queues {
			wireWeights[b.wireQueue(q)] = w
		}
		shutdownTimeout := b.cfg.Worker.ShutdownTimeout
		if shutdownTimeout <= 0 {
			shutdownTimeout = 30 * time.Second
		}
		asynqCfg := asynq.Config{
			Concurrency:     grp.Concurrency,
			Queues:          wireWeights,
			StrictPriority:  b.cfg.Worker.StrictPriority,
			ShutdownTimeout: shutdownTimeout,
			LogLevel:        asynq.WarnLevel,
			RetryDelayFunc: func(n int, err error, t *asynq.Task) time.Duration {
				if delay, ok := tasks.RetryDelayOf(err); ok {
					return delay
				}
				if b.checkInt > 0 {
					return b.checkInt
				}
				return asynq.DefaultRetryDelayFunc(n, err, t)
			},
		}
		if b.checkInt > 0 {
			asynqCfg.TaskCheckInterval = b.checkInt
			asynqCfg.DelayedTaskCheckInterval = b.checkInt
		}
		sc.servers = append(sc.servers, asynq.NewServer(conn, asynqCfg))
	}
	return sc, nil
}

func (sc *asynqScope) closeClients() error {
	if sc == nil {
		return nil
	}
	return errors.Join(sc.inspector.Close(), sc.client.Close())
}

func (b *Backend) forScope(scope tasks.Scope) *asynqScope {
	if scope == tasks.ScopeGlobal {
		return b.global
	}
	return b.shard
}

// EnqueueRaw implements Dispatcher.
func (b *Backend) EnqueueRaw(ctx context.Context, taskType tasks.TaskType, payload []byte, scope tasks.Scope, opts tasks.EnqueueOptions) (tasks.TaskInfo, error) {
	if !b.registry.Has(taskType) {
		return tasks.TaskInfo{}, fmt.Errorf("%w: %q", tasks.ErrUnknownTaskType, taskType)
	}
	sc := b.forScope(scope)
	if sc == nil || sc.client == nil {
		return tasks.TaskInfo{}, fmt.Errorf("tasks: no Redis client configured for scope %s", scope)
	}
	wireQ := b.wireQueue(opts.Queue)
	aopts := []asynq.Option{
		asynq.Queue(wireQ),
		asynq.MaxRetry(opts.MaxRetry),
	}
	if opts.Timeout > 0 {
		aopts = append(aopts, asynq.Timeout(opts.Timeout))
	}
	if opts.TaskID != "" {
		aopts = append(aopts, asynq.TaskID(opts.TaskID))
	}
	if opts.ProcessIn > 0 {
		aopts = append(aopts, asynq.ProcessIn(opts.ProcessIn))
	} else if !opts.ProcessAt.IsZero() {
		aopts = append(aopts, asynq.ProcessAt(opts.ProcessAt))
	}
	if opts.UniqueTTL > 0 {
		aopts = append(aopts, asynq.Unique(opts.UniqueTTL))
	}
	if opts.Retention > 0 {
		aopts = append(aopts, asynq.Retention(opts.Retention))
	}

	info, err := sc.client.EnqueueContext(ctx, asynq.NewTask(taskType.String(), payload), aopts...)
	if errors.Is(err, asynq.ErrTaskIDConflict) && opts.TaskID != "" && sc.inspector != nil {
		// If a prior build left this TaskID archived or completed in Redis, remove that
		// terminal record and re-enqueue so deterministic IDs never stay blocked for 90 days.
		if existing, getErr := sc.inspector.GetTaskInfo(wireQ, opts.TaskID); getErr == nil &&
			(existing.State == asynq.TaskStateArchived || existing.State == asynq.TaskStateCompleted) {
			if delErr := sc.inspector.DeleteTask(wireQ, opts.TaskID); delErr == nil || errors.Is(delErr, asynq.ErrTaskNotFound) {
				info, err = sc.client.EnqueueContext(ctx, asynq.NewTask(taskType.String(), payload), aopts...)
			}
		}
	}
	// Callers match async's errors, which know nothing of asynq; asynq's own
	// stay in the chain for code in this package.
	switch {
	case errors.Is(err, asynq.ErrTaskIDConflict):
		return tasks.TaskInfo{}, fmt.Errorf("%w: %w", tasks.ErrTaskIDConflict, err)
	case errors.Is(err, asynq.ErrDuplicateTask):
		return tasks.TaskInfo{}, fmt.Errorf("%w: %w", tasks.ErrDuplicateTask, err)
	case err != nil:
		return tasks.TaskInfo{}, err
	}
	b.metrics.ObserveEnqueue(opts.Queue, taskType, scope)
	return fromAsynqInfo(info, opts.Queue), nil
}

// TaskState implements Dispatcher.
func (b *Backend) TaskState(_ context.Context, taskType tasks.TaskType, taskID string) (tasks.TaskState, error) {
	_, scope, queue, ok := b.registry.Lookup(taskType)
	if !ok {
		return tasks.StateUnknown, fmt.Errorf("%w: %q", tasks.ErrUnknownTaskType, taskType)
	}
	sc := b.forScope(scope)
	if sc == nil || sc.inspector == nil {
		return tasks.StateUnknown, tasks.ErrTaskNotFound
	}
	info, err := sc.inspector.GetTaskInfo(b.wireQueue(queue), taskID)
	if errors.Is(err, asynq.ErrTaskNotFound) {
		return tasks.StateUnknown, fmt.Errorf("%w: %w", tasks.ErrTaskNotFound, err)
	}
	if err != nil {
		return tasks.StateUnknown, err
	}
	return mapAsynqState(info.State), nil
}

// Cancel implements Dispatcher.
func (b *Backend) Cancel(_ context.Context, taskType tasks.TaskType, taskID string) error {
	_, scope, queue, ok := b.registry.Lookup(taskType)
	if !ok {
		return fmt.Errorf("%w: %q", tasks.ErrUnknownTaskType, taskType)
	}
	sc := b.forScope(scope)
	if sc == nil || sc.inspector == nil {
		return nil
	}
	// Try deleting queued task first; if active, cancel processing.
	err := sc.inspector.DeleteTask(b.wireQueue(queue), taskID)
	if err == nil || errors.Is(err, asynq.ErrTaskNotFound) {
		return nil
	}
	return sc.inspector.CancelProcessing(taskID)
}

// Start begins all configured asynq servers and periodic schedulers.
func (b *Backend) Start(_ context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.started {
		return nil
	}
	for _, sc := range []*asynqScope{b.shard, b.global} {
		if sc == nil {
			continue
		}
		if len(sc.servers) > 0 {
			mux := b.buildMux(sc.scope)
			for _, srv := range sc.servers {
				if err := srv.Start(mux); err != nil {
					b.shutdownLocked()
					return fmt.Errorf("tasks: start %s worker: %w", sc.scope, err)
				}
			}
			b.logger.Info("async worker started",
				"backend", config.AsyncBackendAsynq,
				"scope", sc.scope,
				"queues", sc.queues,
				"pools", len(sc.servers),
			)
		}
		if b.cfg.Scheduler.Enabled && b.scopeEnabled(sc.scope) {
			if err := b.startScheduler(sc); err != nil {
				b.shutdownLocked()
				return err
			}
		}
	}
	b.started = true
	return nil
}

func (b *Backend) buildMux(scope tasks.Scope) *asynq.ServeMux {
	mux := asynq.NewServeMux()
	for _, taskType := range b.registry.TaskTypes() {
		handler, _, defaultQueue, ok := b.registry.Lookup(taskType)
		if !ok {
			continue
		}
		tt := taskType
		h := handler
		dq := defaultQueue
		mux.HandleFunc(tt.String(), func(ctx context.Context, t *asynq.Task) error {
			b.inFlight.Add(1)
			defer b.inFlight.Add(-1)
			retried, _ := asynq.GetRetryCount(ctx)
			maxRetry, _ := asynq.GetMaxRetry(ctx)
			taskID, _ := asynq.GetTaskID(ctx)
			meta := tasks.Meta{
				TaskID:   taskID,
				TaskType: tt,
				Queue:    dq,
				Scope:    scope,
				Retried:  retried,
				MaxRetry: maxRetry,
			}
			err := tasks.Execute(ctx, h, t.Payload(), meta, b.logger, b.metrics)
			if err != nil && (tasks.IsSkipRetry(err) || meta.Retried >= meta.MaxRetry) {
				// Terminal failures are already logged, metered, and sent to Sentry by async.Execute.
				// Returning nil lets asynq delete the task immediately instead of retaining its
				// payload in Redis's archive for 90 days or blocking future enqueues of its TaskID.
				return nil
			}
			return err
		})
	}
	return mux
}

func (b *Backend) startScheduler(sc *asynqScope) error {
	entries := b.registry.Periodics(sc.scope)
	if len(entries) == 0 {
		return nil
	}
	scheduler := asynq.NewScheduler(sc.conn, &asynq.SchedulerOpts{
		Location: time.UTC,
		LogLevel: asynq.WarnLevel,
	})
	for _, entry := range entries {
		aopts := []asynq.Option{
			asynq.Queue(b.wireQueue(entry.Options.Queue)),
			asynq.MaxRetry(entry.Options.MaxRetry),
		}
		if entry.Options.Timeout > 0 {
			aopts = append(aopts, asynq.Timeout(entry.Options.Timeout))
		}
		uniqueTTL := entry.Options.UniqueTTL
		if uniqueTTL <= 0 {
			// Deduplicate identical periodic runs enqueued by multiple pods within the same tick.
			uniqueTTL = 55 * time.Second
		}
		aopts = append(aopts, asynq.Unique(uniqueTTL))
		if _, err := scheduler.Register(entry.Spec, asynq.NewTask(entry.TaskType.String(), entry.Payload), aopts...); err != nil {
			return fmt.Errorf("tasks: register periodic %s (%s): %w", entry.TaskType, entry.Spec, err)
		}
	}
	if err := scheduler.Start(); err != nil {
		return fmt.Errorf("tasks: start %s scheduler: %w", sc.scope, err)
	}
	sc.scheduler = scheduler
	// Enqueue one initial pass of each periodic task at startup (deduplicated via Unique so
	// multiple pods starting together collapse to a single run), matching the previous loops
	// that swept immediately before waiting one interval.
	startCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, entry := range entries {
		opts := entry.Options
		if opts.UniqueTTL <= 0 {
			opts.UniqueTTL = 55 * time.Second
		}
		if _, err := b.EnqueueRaw(startCtx, entry.TaskType, entry.Payload, entry.Scope, opts); err != nil &&
			!errors.Is(err, tasks.ErrDuplicateTask) && !errors.Is(err, tasks.ErrTaskIDConflict) {
			b.logger.Warn("could not enqueue startup periodic task",
				"task_type", entry.TaskType, "scope", entry.Scope, "error", err)
		}
	}
	b.logger.Info("async scheduler started", "scope", sc.scope, "jobs", len(entries))
	return nil
}

// Running returns the number of tasks currently executing in this process.
func (b *Backend) Running() int {
	return int(b.inFlight.Load())
}

// QueueDepths inspects active queues for Prometheus metrics.
func (b *Backend) QueueDepths() []tasks.QueueDepth {
	var out []tasks.QueueDepth
	for _, sc := range []*asynqScope{b.shard, b.global} {
		if sc == nil || sc.inspector == nil {
			continue
		}
		queues := slices.Sorted(maps.Keys(sc.queues))
		if len(queues) == 0 {
			// A pod with worker.enabled=false has no queues in this scope, so there is nothing to report.
			continue
		}
		for _, q := range queues {
			info, err := sc.inspector.GetQueueInfo(b.wireQueue(q))
			if err != nil {
				if errors.Is(err, asynq.ErrQueueNotFound) ||
					strings.Contains(err.Error(), "does not exist") ||
					strings.Contains(err.Error(), "not found") {
					out = append(out, tasks.QueueDepth{Queue: q, Scope: sc.scope})
				}
				continue
			}
			out = append(out, tasks.QueueDepth{
				Queue:     q,
				Scope:     sc.scope,
				Pending:   info.Pending,
				Active:    info.Active,
				Retry:     info.Retry,
				Scheduled: info.Scheduled,
				Archived:  info.Archived,
			})
		}
	}
	return out
}

// Healthy verifies Redis connectivity via the inspector.
func (b *Backend) Healthy(_ context.Context) error {
	for _, sc := range []*asynqScope{b.shard, b.global} {
		if sc == nil || sc.inspector == nil {
			continue
		}
		if _, err := sc.inspector.Queues(); err != nil {
			return fmt.Errorf("tasks: %s redis unhealthy: %w", sc.scope, err)
		}
	}
	return nil
}

// StopClaiming stops pulling new tasks from Redis while allowing active tasks to finish.
func (b *Backend) StopClaiming() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.stopLocked((*asynq.Server).Stop)
}

// stopLocked shuts down each scope's scheduler, calls stop on every worker server and waits until
// all of them have stopped. The servers stop at the same time. An idle server takes up to 1.5 s
// to stop, and the router closes its listener only when every server has stopped, so stopping
// them one after another would add those waits up.
func (b *Backend) stopLocked(stop func(*asynq.Server)) {
	var stopping sync.WaitGroup
	for _, sc := range []*asynqScope{b.shard, b.global} {
		if sc == nil {
			continue
		}
		if sc.scheduler != nil {
			sc.scheduler.Shutdown()
			sc.scheduler = nil
		}
		for _, srv := range sc.servers {
			stopping.Go(func() { stop(srv) })
		}
	}
	stopping.Wait()
}

// StopWorkers stops schedulers and worker servers and waits for in-flight tasks to finish
// without closing enqueue clients.
func (b *Backend) StopWorkers() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.stopWorkersLocked()
	return nil
}

func (b *Backend) stopWorkersLocked() {
	b.stopLocked((*asynq.Server).Shutdown)
	for _, sc := range []*asynqScope{b.shard, b.global} {
		if sc != nil {
			sc.servers = nil
		}
	}
}

// Close stops claiming new tasks, waits for in-flight tasks to finish, and closes Redis clients.
func (b *Backend) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return nil
	}
	b.closed = true
	return b.shutdownLocked()
}

func (b *Backend) shutdownLocked() error {
	b.stopWorkersLocked()
	var errs []error
	for _, sc := range []*asynqScope{b.shard, b.global} {
		if sc == nil {
			continue
		}
		if err := sc.closeClients(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Inspector returns the underlying asynq.Inspector for scope (used by tests).
func (b *Backend) Inspector(scope tasks.Scope) *asynq.Inspector {
	sc := b.forScope(scope)
	if sc == nil {
		return nil
	}
	return sc.inspector
}

func fromAsynqInfo(info *asynq.TaskInfo, queue tasks.Queue) tasks.TaskInfo {
	if info == nil {
		return tasks.TaskInfo{Queue: queue}
	}
	return tasks.TaskInfo{
		ID:            info.ID,
		Queue:         queue,
		Type:          tasks.TaskType(info.Type),
		State:         mapAsynqState(info.State),
		MaxRetry:      info.MaxRetry,
		Retried:       info.Retried,
		NextProcessAt: info.NextProcessAt,
	}
}

func mapAsynqState(state asynq.TaskState) tasks.TaskState {
	switch state {
	case asynq.TaskStateActive:
		return tasks.StateActive
	case asynq.TaskStatePending:
		return tasks.StatePending
	case asynq.TaskStateScheduled:
		return tasks.StateScheduled
	case asynq.TaskStateRetry:
		return tasks.StateRetry
	case asynq.TaskStateArchived:
		return tasks.StateArchived
	case asynq.TaskStateCompleted:
		return tasks.StateCompleted
	default:
		return tasks.StateUnknown
	}
}
