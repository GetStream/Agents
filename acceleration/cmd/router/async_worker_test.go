package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/async"
	"github.com/GetStream/Vision-Agents/acceleration/internal/config"
)

func TestArgumentsAsyncWorkerSubcommand(t *testing.T) {
	path, cmd, rest := arguments([]string{"--config", "local.yaml", "async-worker", "--queues", "webhooks,maintenance", "--concurrency", "12"})
	assert.Equal(t, "local.yaml", path)
	assert.Equal(t, "async-worker", cmd)
	assert.Equal(t, []string{"--queues", "webhooks,maintenance", "--concurrency", "12"}, rest)
}

func TestValidateAsyncWorkerSettings(t *testing.T) {
	t.Run("refuses in_process backend", func(t *testing.T) {
		cfg := config.Defaults()
		cfg.Async.Backend = config.AsyncBackendInProcess
		err := validateAsyncWorkerSettings(&cfg)
		require.Error(t, err)
		assert.ErrorContains(t, err, "in_process")
	})

	t.Run("expands all without events queue", func(t *testing.T) {
		cfg := config.Defaults()
		cfg.Async.Backend = config.AsyncBackendAsynq
		cfg.Async.Worker.Queues = []string{"all"}
		require.NoError(t, validateAsyncWorkerSettings(&cfg))
		assert.NotContains(t, cfg.Async.Worker.Queues, string(async.QueueEvents))
		assert.Contains(t, cfg.Async.Worker.Queues, string(async.QueueWebhooks))
		assert.Contains(t, cfg.Async.Worker.Queues, string(async.QueueMaintenance))
	})

	t.Run("refuses explicit events queue", func(t *testing.T) {
		cfg := config.Defaults()
		cfg.Async.Backend = config.AsyncBackendAsynq
		cfg.Async.Worker.Queues = []string{"events", "webhooks"}
		err := validateAsyncWorkerSettings(&cfg)
		require.Error(t, err)
		assert.ErrorContains(t, err, "events")
	})
}

func TestWorkerHealthEndpointReturnsMinimalPayload(t *testing.T) {
	cfg := config.Defaults()
	cfg.Async.Backend = config.AsyncBackendInProcess
	cfg.Async.Worker.Enabled = true
	cfg.Async.Worker.Queues = []string{"webhooks", "maintenance"}
	cfg.Async.Worker.Concurrency = 4
	cfg.Async.Scheduler.Enabled = false

	reg := async.NewRegistry()
	rt, err := buildAsyncRuntime(cfg, nil, reg, false, slog.New(slog.DiscardHandler))
	require.NoError(t, err)
	require.NoError(t, rt.Start(context.Background()))
	defer rt.Close()

	srv, done, err := serveWorkerHealth("127.0.0.1:0", rt, cfg, slog.New(slog.DiscardHandler))
	require.NoError(t, err)
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
		<-done
	}()

	req, err := http.NewRequest(http.MethodGet, "http://example.invalid/health", nil)
	require.NoError(t, err)
	rw := newRecorder()
	srv.Handler.ServeHTTP(rw, req)
	require.Equal(t, http.StatusOK, rw.code)

	var body map[string]any
	require.NoError(t, json.Unmarshal(rw.body, &body))
	assert.Equal(t, map[string]any{"status": "ok"}, body, "health response must not expose internal config or errors")
}

type simpleRecorder struct {
	header http.Header
	code   int
	body   []byte
}

func newRecorder() *simpleRecorder {
	return &simpleRecorder{header: make(http.Header), code: http.StatusOK}
}

func (r *simpleRecorder) Header() http.Header        { return r.header }
func (r *simpleRecorder) WriteHeader(statusCode int) { r.code = statusCode }
func (r *simpleRecorder) Write(p []byte) (int, error) {
	r.body = append(r.body, p...)
	return len(p), nil
}
