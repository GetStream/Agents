package asynqbackend

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/hibiken/asynq"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/GetStream/Vision-Agents/acceleration/internal/config"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
)

// RuntimeOptions wires a Runtime from config.Async.
type RuntimeOptions struct {
	Config        config.Async
	Registry      *tasks.Registry
	GlobalRedis   asynq.RedisConnOpt
	ShardRedis    asynq.RedisConnOpt
	QueuePrefix   string
	CheckInterval time.Duration
	Metrics       *tasks.Metrics
	Registerer    prometheus.Registerer
	Logger        *slog.Logger
}

type backend interface {
	tasks.Dispatcher
	tasks.DepthProvider
	Start(ctx context.Context) error
	StopClaiming()
	StopWorkers() error
	Running() int
	Healthy(ctx context.Context) error
}

// Runtime owns the configured async backend (asynq or in_process), task registry,
// Prometheus queue-depth collector, and worker lifecycle.
type Runtime struct {
	cfg        config.Async
	registry   *tasks.Registry
	backend    backend
	manager    tasks.Manager
	collector  *tasks.QueueDepthCollector
	registerer prometheus.Registerer
}

// NewRuntime builds a Runtime from opts.Config.Backend ("asynq" or "in_process").
func NewRuntime(opts RuntimeOptions) (*Runtime, error) {
	if opts.Registry == nil {
		opts.Registry = tasks.NewRegistry()
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Metrics == nil {
		opts.Metrics = tasks.DefaultMetrics()
	}
	var b backend
	var err error
	switch opts.Config.Backend {
	case "", config.AsyncBackendAsynq:
		b, err = New(Options{
			Config:        opts.Config,
			Registry:      opts.Registry,
			GlobalRedis:   opts.GlobalRedis,
			ShardRedis:    opts.ShardRedis,
			QueuePrefix:   opts.QueuePrefix,
			CheckInterval: opts.CheckInterval,
			Metrics:       opts.Metrics,
			Logger:        opts.Logger,
		})
	case config.AsyncBackendInProcess:
		b, err = tasks.NewInProcBackend(tasks.InProcOptions{
			Config:   opts.Config,
			Registry: opts.Registry,
			Metrics:  opts.Metrics,
			Logger:   opts.Logger,
		})
	default:
		return nil, fmt.Errorf("tasks: unsupported backend %q (want %s or %s)",
			opts.Config.Backend, config.AsyncBackendAsynq, config.AsyncBackendInProcess)
	}
	if err != nil {
		return nil, err
	}

	rt := &Runtime{
		cfg:        opts.Config,
		registry:   opts.Registry,
		backend:    b,
		manager:    tasks.NewManager(b),
		collector:  tasks.NewQueueDepthCollector(b),
		registerer: opts.Registerer,
	}
	if rt.registerer != nil {
		_ = rt.registerer.Register(rt.collector)
	}
	return rt, nil
}

// Manager returns the typed task manager backed by this runtime.
func (r *Runtime) Manager() tasks.Manager {
	if r == nil {
		return nil
	}
	return r.manager
}

// Dispatcher returns the underlying Dispatcher (used for raw peer-forwarded enqueue and backend tests).
func (r *Runtime) Dispatcher() tasks.Dispatcher { return r.backend }

// Registry returns the task registry for registering handlers before Start.
func (r *Runtime) Registry() *tasks.Registry { return r.registry }

// Backend returns the active backend name ("asynq" or "in_process").
func (r *Runtime) Backend() string { return r.cfg.Backend }

// Start begins worker pools and periodic schedulers.
func (r *Runtime) Start(ctx context.Context) error { return r.backend.Start(ctx) }

// StopClaiming stops pulling new tasks during graceful shutdown drain.
func (r *Runtime) StopClaiming() { r.backend.StopClaiming() }

// StopWorkers stops claiming new tasks and waits for in-flight tasks to finish while
// keeping enqueue clients open so services shutting down after this call can still
// finish cleanly. Safe to call before Close().
func (r *Runtime) StopWorkers() error {
	if r == nil || r.backend == nil {
		return nil
	}
	return r.backend.StopWorkers()
}

// Running returns the number of tasks currently executing in this process.
func (r *Runtime) Running() int {
	if r == nil || r.backend == nil {
		return 0
	}
	return r.backend.Running()
}

// Healthy reports whether the async backend is ready to accept/process tasks.
func (r *Runtime) Healthy(ctx context.Context) error {
	if r == nil || r.backend == nil {
		return nil
	}
	return r.backend.Healthy(ctx)
}

// Close shuts down workers, unregisters the depth collector, and closes backend clients.
func (r *Runtime) Close() error {
	if r == nil {
		return nil
	}
	if r.registerer != nil && r.collector != nil {
		r.registerer.Unregister(r.collector)
	}
	if r.backend == nil {
		return nil
	}
	return r.backend.Close()
}
