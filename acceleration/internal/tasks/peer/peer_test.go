package peer

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/node"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks/taskstest"
)

type sampleEventTask struct {
	ID string `json:"id"`
}

func (sampleEventTask) TaskType() tasks.TaskType { return "test:peer_event" }
func (sampleEventTask) Queue() tasks.Queue       { return tasks.QueueEvents }
func (sampleEventTask) Scope() tasks.Scope       { return tasks.ScopeShard }

type sampleMaintenanceTask struct {
	ID string `json:"id"`
}

func (sampleMaintenanceTask) TaskType() tasks.TaskType { return "test:peer_maintenance" }
func (sampleMaintenanceTask) Queue() tasks.Queue       { return tasks.QueueMaintenance }
func (sampleMaintenanceTask) Scope() tasks.Scope       { return tasks.ScopeGlobal }

type PeerSuite struct {
	suite.Suite
	credential []byte
	runner     *taskstest.Runner
	received   []sampleEventTask
	maint      []sampleMaintenanceTask
	handler    *Handler
	peerSrv    *httptest.Server
	forwarder  *node.Forwarder
	mu         sync.Mutex
	paths      []string
}

func TestPeerSuite(t *testing.T) {
	suite.Run(t, new(PeerSuite))
}

func (s *PeerSuite) SetupTest() {
	s.credential = []byte("peer-shared-secret")
	s.runner = taskstest.New(s.T(), taskstest.Manual())
	s.received = nil
	s.maint = nil
	s.paths = nil

	tasks.RegisterFunc(s.runner.Registry(), func(_ context.Context, task sampleEventTask) error {
		s.received = append(s.received, task)
		return nil
	})
	tasks.RegisterFunc(s.runner.Registry(), func(_ context.Context, task sampleMaintenanceTask) error {
		s.maint = append(s.maint, task)
		return nil
	})

	s.handler = NewHandler(s.runner, slog.New(slog.DiscardHandler))
	wrapped := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.paths = append(s.paths, r.URL.Path)
		s.mu.Unlock()
		s.handler.ServeHTTP(w, r)
	})
	s.peerSrv = httptest.NewServer(node.Serve(wrapped, [][]byte{s.credential}))
	s.T().Cleanup(s.peerSrv.Close)
	s.forwarder = node.NewForwarder(slog.New(slog.DiscardHandler), s.credential)
}

func (s *PeerSuite) ask(path string, body []byte) *node.ForwardResponse {
	s.T().Helper()
	req, err := http.NewRequestWithContext(s.T().Context(), http.MethodPost, path, bytes.NewReader(body))
	s.Require().NoError(err)
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.forwarder.Ask(s.T().Context(), s.peerSrv.Listener.Addr().String(), req, body)
	s.Require().NoError(err)
	return resp
}

func (s *PeerSuite) decodeError(body []byte) apierr.ErrorResponse {
	s.T().Helper()
	var env apierr.ErrorResponse
	s.Require().NoError(json.Unmarshal(body, &env))
	return env
}

func (s *PeerSuite) TestUnauthenticatedCallerReceivesNotFoundEnvelope() {
	body := []byte(`{"task_type":"test:peer_event","payload":{"id":"1"}}`)
	req := httptest.NewRequest(http.MethodPost, EventDispatchPath, bytes.NewReader(body))
	req.Header.Set(node.ForwardedHeader, "1")
	rec := httptest.NewRecorder()

	s.handler.ServeHTTP(rec, req)

	s.Equal(http.StatusNotFound, rec.Code)
	env := s.decodeError(rec.Body.Bytes())
	s.Equal("not_found", env.Error.Code)
	s.Equal(0, s.runner.PendingCount())
}

func (s *PeerSuite) TestNilRawEnqueuerAnswersUnavailable() {
	srv := httptest.NewServer(node.Serve(NewHandler(nil, slog.New(slog.DiscardHandler)), [][]byte{s.credential}))
	s.T().Cleanup(srv.Close)

	body := []byte(`{"task_type":"test:peer_event","payload":{"id":"1"}}`)
	req, err := http.NewRequestWithContext(s.T().Context(), http.MethodPost, TaskEnqueuePath, bytes.NewReader(body))
	s.Require().NoError(err)
	resp, err := s.forwarder.Ask(s.T().Context(), srv.Listener.Addr().String(), req, body)
	s.Require().NoError(err)
	s.Equal(int32(http.StatusServiceUnavailable), resp.Status)
	s.Equal("unavailable", s.decodeError(resp.Body).Error.Code)
}

func (s *PeerSuite) TestInvalidJSONBodyIsRefused() {
	resp := s.ask(TaskEnqueuePath, []byte(`{not json`))
	s.Equal(int32(http.StatusBadRequest), resp.Status)
	s.Equal("invalid_request", s.decodeError(resp.Body).Error.Code)
}

func (s *PeerSuite) TestMissingTaskTypeIsRefused() {
	resp := s.ask(TaskEnqueuePath, []byte(`{"queue":"events","payload":{}}`))
	s.Equal(int32(http.StatusBadRequest), resp.Status)
	s.Equal("invalid_request", s.decodeError(resp.Body).Error.Code)
}

func (s *PeerSuite) TestUnknownQueueIsRefused() {
	body, err := json.Marshal(enqueueRequest{
		TaskType: sampleEventTask{}.TaskType(),
		Queue:    tasks.Queue("no_such_queue"),
		Scope:    tasks.ScopeShard,
		Payload:  []byte(`{"id":"1"}`),
	})
	s.Require().NoError(err)
	resp := s.ask(TaskEnqueuePath, body)
	s.Equal(int32(http.StatusBadRequest), resp.Status)
}

func (s *PeerSuite) TestInvalidScopeIsRefused() {
	body, err := json.Marshal(enqueueRequest{
		TaskType: sampleEventTask{}.TaskType(),
		Queue:    tasks.QueueEvents,
		Scope:    tasks.Scope("mars"),
		Payload:  []byte(`{"id":"1"}`),
	})
	s.Require().NoError(err)
	resp := s.ask(TaskEnqueuePath, body)
	s.Equal(int32(http.StatusBadRequest), resp.Status)
}

func (s *PeerSuite) TestUnsupportedQueueScopeCombinationIsRefused() {
	body, err := json.Marshal(enqueueRequest{
		TaskType: sampleEventTask{}.TaskType(),
		Queue:    tasks.QueueEvents,
		Scope:    tasks.ScopeGlobal,
		Payload:  []byte(`{"id":"1"}`),
	})
	s.Require().NoError(err)
	resp := s.ask(TaskEnqueuePath, body)
	s.Equal(int32(http.StatusBadRequest), resp.Status)
}

func (s *PeerSuite) TestOutOfRangeMaxRetryIsRefused() {
	tooMany := maxRetryLimit + 1
	body, err := json.Marshal(enqueueRequest{
		TaskType: sampleEventTask{}.TaskType(),
		Queue:    tasks.QueueEvents,
		Scope:    tasks.ScopeShard,
		MaxRetry: &tooMany,
		Payload:  []byte(`{"id":"1"}`),
	})
	s.Require().NoError(err)
	resp := s.ask(TaskEnqueuePath, body)
	s.Equal(int32(http.StatusBadRequest), resp.Status)
}

func (s *PeerSuite) TestOutOfRangeTimeoutIsRefused() {
	body, err := json.Marshal(enqueueRequest{
		TaskType:  sampleEventTask{}.TaskType(),
		Queue:     tasks.QueueEvents,
		Scope:     tasks.ScopeShard,
		TimeoutMs: maxTimeout.Milliseconds() + 1,
		Payload:   []byte(`{"id":"1"}`),
	})
	s.Require().NoError(err)
	resp := s.ask(TaskEnqueuePath, body)
	s.Equal(int32(http.StatusBadRequest), resp.Status)
}

func (s *PeerSuite) TestOutOfRangeProcessInIsRefused() {
	body, err := json.Marshal(enqueueRequest{
		TaskType:    sampleEventTask{}.TaskType(),
		Queue:       tasks.QueueEvents,
		Scope:       tasks.ScopeShard,
		ProcessInMs: maxProcessIn.Milliseconds() + 1,
		Payload:     []byte(`{"id":"1"}`),
	})
	s.Require().NoError(err)
	resp := s.ask(TaskEnqueuePath, body)
	s.Equal(int32(http.StatusBadRequest), resp.Status)
}

func (s *PeerSuite) TestOutOfRangeUniqueTTLIsRefused() {
	body, err := json.Marshal(enqueueRequest{
		TaskType: sampleEventTask{}.TaskType(),
		Queue:    tasks.QueueEvents,
		Scope:    tasks.ScopeShard,
		UniqueMs: maxUniqueTTL.Milliseconds() + 1,
		Payload:  []byte(`{"id":"1"}`),
	})
	s.Require().NoError(err)
	resp := s.ask(TaskEnqueuePath, body)
	s.Equal(int32(http.StatusBadRequest), resp.Status)
}

func (s *PeerSuite) TestUnknownTaskTypeIsRefused() {
	body, err := json.Marshal(enqueueRequest{
		TaskType: "no:such_task",
		Queue:    tasks.QueueEvents,
		Scope:    tasks.ScopeShard,
		Payload:  []byte(`{}`),
	})
	s.Require().NoError(err)
	resp := s.ask(TaskEnqueuePath, body)
	s.Equal(int32(http.StatusBadRequest), resp.Status)
}

func (s *PeerSuite) TestAuthenticatedPeerEnqueuesAndDeduplicatesTaskID() {
	body, err := json.Marshal(enqueueRequest{
		TaskType: sampleEventTask{}.TaskType(),
		Queue:    tasks.QueueEvents,
		Scope:    tasks.ScopeShard,
		TaskID:   "evt-1",
		Payload:  []byte(`{"id":"evt-1"}`),
	})
	s.Require().NoError(err)

	resp1 := s.ask(EventDispatchPath, body)
	s.Require().Equal(int32(http.StatusOK), resp1.Status)
	var out1 enqueueResponse
	s.Require().NoError(json.Unmarshal(resp1.Body, &out1))
	s.Equal(tasks.QueueEvents, out1.Queue)
	s.False(out1.Duplicate)
	s.Equal(1, s.runner.PendingCount())

	resp2 := s.ask(TaskEnqueuePath, body)
	s.Require().Equal(int32(http.StatusOK), resp2.Status)
	var out2 enqueueResponse
	s.Require().NoError(json.Unmarshal(resp2.Body, &out2))
	s.True(out2.Duplicate)

	s.Require().NoError(s.runner.Drain(s.T().Context()))
	s.Require().Len(s.received, 1)
	s.Equal("evt-1", s.received[0].ID)
}

func (s *PeerSuite) TestDispatchQueuesLocallyWhenNoRemoteShardIsNamed() {
	local := taskstest.New(s.T(), taskstest.Manual())
	var got []sampleEventTask
	tasks.RegisterFunc(local.Registry(), func(_ context.Context, task sampleEventTask) error {
		got = append(got, task)
		return nil
	})

	d := Dispatcher{Tasks: tasks.NewManager(local), Logger: slog.New(slog.DiscardHandler)}
	err := d.Dispatch(s.T().Context(), Placement{}, "", "chat inbound", sampleEventTask{ID: "local-1"}, tasks.WithTaskID("dup-local"))
	s.Require().NoError(err)
	// Duplicate TaskID is idempotent on the local fast path too.
	err = d.Dispatch(s.T().Context(), Placement{}, "", "chat inbound", sampleEventTask{ID: "local-1"}, tasks.WithTaskID("dup-local"))
	s.Require().NoError(err)

	s.Require().NoError(local.Drain(s.T().Context()))
	s.Require().Len(got, 1)
	s.Equal("local-1", got[0].ID)
}

func (s *PeerSuite) TestDispatchForwardsEventAndNonEventTasksToTargetNode() {
	local := taskstest.New(s.T(), taskstest.Manual())
	d := Dispatcher{
		Tasks:     tasks.NewManager(local),
		Forwarder: s.forwarder,
		Logger:    slog.New(slog.DiscardHandler),
	}
	target := s.peerSrv.Listener.Addr().String()

	err := d.Dispatch(
		s.T().Context(),
		Placement{Shards: []string{"eu"}, Strict: true},
		target,
		"chat inbound",
		sampleEventTask{ID: "remote-evt"},
		tasks.WithTaskID("remote-evt-id"),
		tasks.WithMaxRetry(5),
		tasks.WithTimeout(30*time.Second),
	)
	s.Require().NoError(err)
	// Repeat dispatch with the same TaskID succeeds idempotently.
	err = d.Dispatch(
		s.T().Context(),
		Placement{Shards: []string{"eu"}, Strict: true},
		target,
		"chat inbound",
		sampleEventTask{ID: "remote-evt"},
		tasks.WithTaskID("remote-evt-id"),
	)
	s.Require().NoError(err)

	err = d.Dispatch(
		s.T().Context(),
		Placement{Shards: []string{"eu"}, Strict: true},
		target,
		"maintenance",
		sampleMaintenanceTask{ID: "remote-maint"},
	)
	s.Require().NoError(err)

	s.Equal(0, local.PendingCount())
	s.Require().NoError(s.runner.Drain(s.T().Context()))
	s.Require().Len(s.received, 1)
	s.Equal("remote-evt", s.received[0].ID)
	s.Require().Len(s.maint, 1)
	s.Equal("remote-maint", s.maint[0].ID)

	s.mu.Lock()
	paths := append([]string(nil), s.paths...)
	s.mu.Unlock()
	s.Equal([]string{EventDispatchPath, EventDispatchPath, TaskEnqueuePath}, paths)
}

func (s *PeerSuite) TestDispatchNonStrictFallsBackLocallyWhenPeerRejects() {
	local := taskstest.New(s.T(), taskstest.Manual())
	var got []sampleEventTask
	tasks.RegisterFunc(local.Registry(), func(_ context.Context, task sampleEventTask) error {
		got = append(got, task)
		return nil
	})
	downSrv := httptest.NewServer(node.Serve(NewHandler(nil, slog.New(slog.DiscardHandler)), [][]byte{s.credential}))
	s.T().Cleanup(downSrv.Close)

	var fallbackShard, fallbackWork string
	var fallbackErr error
	d := Dispatcher{
		Tasks:     tasks.NewManager(local),
		Forwarder: s.forwarder,
		Logger:    slog.New(slog.DiscardHandler),
		OnFallback: func(shard, work, _ string, err error) {
			fallbackShard, fallbackWork, fallbackErr = shard, work, err
		},
	}

	err := d.Dispatch(
		s.T().Context(),
		Placement{Shards: []string{"eu"}, Strict: false},
		downSrv.Listener.Addr().String(),
		"message webhook",
		sampleEventTask{ID: "fallback-1"},
	)
	s.Require().NoError(err)
	s.Equal("eu", fallbackShard)
	s.Equal("message webhook", fallbackWork)
	s.Error(fallbackErr)

	s.Require().NoError(local.Drain(s.T().Context()))
	s.Require().Len(got, 1)
	s.Equal("fallback-1", got[0].ID)
}

func (s *PeerSuite) TestDispatchStrictReturnsErrResidencyDownWhenPeerRejects() {
	local := taskstest.New(s.T(), taskstest.Manual())
	downSrv := httptest.NewServer(node.Serve(NewHandler(nil, slog.New(slog.DiscardHandler)), [][]byte{s.credential}))
	s.T().Cleanup(downSrv.Close)

	fallbackCalled := false
	d := Dispatcher{
		Tasks:     tasks.NewManager(local),
		Forwarder: s.forwarder,
		Logger:    slog.New(slog.DiscardHandler),
		OnFallback: func(_, _, _ string, _ error) {
			fallbackCalled = true
		},
	}

	err := d.Dispatch(
		s.T().Context(),
		Placement{Shards: []string{"eu"}, Strict: true},
		downSrv.Listener.Addr().String(),
		"message webhook",
		sampleEventTask{ID: "strict-1"},
	)
	s.Require().ErrorIs(err, ErrResidencyDown)
	s.False(fallbackCalled)
	s.Equal(0, local.PendingCount())
}

func (s *PeerSuite) TestDispatchReturnsErrorWhenTaskManagerIsNil() {
	d := Dispatcher{Logger: slog.New(slog.DiscardHandler)}
	err := d.Dispatch(s.T().Context(), Placement{}, "", "chat inbound", sampleEventTask{ID: "x"})
	s.Require().Error(err)
}

func (s *PeerSuite) TestEnqueueFailureAnswersUnavailableWithoutLeakingInternalError() {
	broken := failingEnqueuer{err: errors.New("redis://10.0.0.5:6379 dial tcp refused")}
	srv := httptest.NewServer(node.Serve(NewHandler(broken, slog.New(slog.DiscardHandler)), [][]byte{s.credential}))
	s.T().Cleanup(srv.Close)

	body, err := json.Marshal(enqueueRequest{
		TaskType: sampleEventTask{}.TaskType(),
		Queue:    tasks.QueueEvents,
		Scope:    tasks.ScopeShard,
		Payload:  []byte(`{"id":"1"}`),
	})
	s.Require().NoError(err)
	req, err := http.NewRequestWithContext(s.T().Context(), http.MethodPost, TaskEnqueuePath, bytes.NewReader(body))
	s.Require().NoError(err)
	resp, err := s.forwarder.Ask(s.T().Context(), srv.Listener.Addr().String(), req, body)
	s.Require().NoError(err)
	s.Equal(int32(http.StatusServiceUnavailable), resp.Status)
	s.NotContains(string(resp.Body), "10.0.0.5")
	s.Equal("unavailable", s.decodeError(resp.Body).Error.Code)
}

type failingEnqueuer struct {
	err error
}

func (f failingEnqueuer) EnqueueRaw(_ context.Context, _ tasks.TaskType, _ []byte, _ tasks.Scope, _ tasks.EnqueueOptions) (tasks.TaskInfo, error) {
	return tasks.TaskInfo{}, f.err
}
func (s *PeerSuite) TestDispatchedTaskArrivesWithTheOptionsAndScopeItWasSentWith() {
	local := taskstest.New(s.T(), taskstest.Manual())
	tasks.RegisterFunc(local.Registry(), func(_ context.Context, _ sampleMaintenanceTask) error { return nil })

	d := Dispatcher{
		Tasks:     tasks.NewManager(local),
		Forwarder: s.forwarder,
		Logger:    slog.New(slog.DiscardHandler),
	}

	err := d.Dispatch(
		s.T().Context(),
		Placement{Shards: []string{"eu"}, Strict: true},
		s.peerSrv.Listener.Addr().String(),
		"chat inbound",
		sampleMaintenanceTask{ID: "opts-1"},
		tasks.WithMaxRetry(5),
		tasks.WithTimeout(30*time.Second),
		tasks.WithProcessIn(1*time.Minute),
		tasks.WithUnique(1*time.Hour),
	)
	s.Require().NoError(err)
	s.Equal(0, local.PendingCount()) // queued on remote, not local

	s.runner.Advance(1 * time.Minute)
	s.Require().NoError(s.runner.Drain(s.T().Context()))

	recs := taskstest.Recorded[sampleMaintenanceTask](s.runner)
	s.Require().Len(recs, 1)
	s.Equal(tasks.ScopeGlobal, recs[0].Scope)
	s.Equal(5, recs[0].Options.MaxRetry)
	s.True(recs[0].Options.HasRetry)
	s.Equal(30*time.Second, recs[0].Options.Timeout)
	s.Equal(1*time.Minute, recs[0].Options.ProcessIn)
	s.Equal(1*time.Hour, recs[0].Options.UniqueTTL)
}

func (s *PeerSuite) TestARequestNamingNoQueueScopeOrOptionsGetsTheDefaults() {
	resp := s.ask(TaskEnqueuePath, []byte(`{"task_type":"test:peer_event","payload":{"id":"d"}}`))
	s.Require().Equal(int32(http.StatusOK), resp.Status)

	s.Require().NoError(s.runner.Drain(s.T().Context()))
	recs := taskstest.Recorded[sampleEventTask](s.runner)
	s.Require().Len(recs, 1)
	s.Equal(tasks.QueueEvents, recs[0].Options.Queue)
	s.Equal(tasks.ScopeShard, recs[0].Scope)
	s.Equal(3, recs[0].Options.MaxRetry)
	s.False(recs[0].Options.HasRetry)
	s.Equal(2*time.Minute, recs[0].Options.Timeout)
}

func (s *PeerSuite) TestNegativeOptionsAreRefused() {
	for _, tc := range []struct {
		name string
		body []byte
	}{
		{"max_retry", []byte(`{"task_type":"test:peer_event","queue":"events","scope":"shard","max_retry":-1,"payload":{"id":"1"}}`)},
		{"timeout_ms", []byte(`{"task_type":"test:peer_event","queue":"events","scope":"shard","timeout_ms":-1,"payload":{"id":"1"}}`)},
		{"process_in_ms", []byte(`{"task_type":"test:peer_event","queue":"events","scope":"shard","process_in_ms":-1,"payload":{"id":"1"}}`)},
		{"unique_ms", []byte(`{"task_type":"test:peer_event","queue":"events","scope":"shard","unique_ms":-1,"payload":{"id":"1"}}`)},
	} {
		s.Run(tc.name, func() {
			resp := s.ask(TaskEnqueuePath, tc.body)
			s.Equal(int32(http.StatusBadRequest), resp.Status)
			s.Equal("invalid_request", s.decodeError(resp.Body).Error.Code)
			s.Equal(0, s.runner.PendingCount())
		})
	}
}


func (s *PeerSuite) TestSuccessResponseHasCacheControlNoStore() {
	resp := s.ask(EventDispatchPath, []byte(`{"task_type":"test:peer_event","payload":{"id":"cc-1"}}`))
	s.Require().Equal(int32(http.StatusOK), resp.Status)
	// ForwardResponse carries the headers node.Forwarder received.
	var cacheControl string
	for _, h := range resp.GetHeaders() {
		if h.GetName() == "Cache-Control" {
			cacheControl = h.GetValues()[0]
		}
	}
	s.Equal("no-store", cacheControl)
}

func (s *PeerSuite) TestOversizedBodyIsRefused() {
	// Connect directly via gRPC with a large max-send-message-size: the gRPC client's
	// default equals enqueueBodyLimit, preventing a body larger than that from reaching
	// the handler before MaxBytesReader can act.
	conn, err := grpc.NewClient(
		s.peerSrv.Listener.Addr().String(),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(
			grpc.MaxCallRecvMsgSize(math.MaxInt32),
			grpc.MaxCallSendMsgSize(math.MaxInt32),
		),
	)
	s.Require().NoError(err)
	defer conn.Close()

	// "x-acceleration-node-credential" is the metadata key node.Forwarder sends
	// (forward.go credentialKey constant).
	credential := hex.EncodeToString(s.credential)
	ctx := metadata.AppendToOutgoingContext(s.T().Context(), "x-acceleration-node-credential", credential)

	// Build a JSON body of enqueueBodyLimit+1 bytes: valid structure padded so that
	// removing MaxBytesReader would let the full body be read and the task enqueued.
	prefix := `{"task_type":"test:peer_event","pad":"`
	suffix := `","queue":"events","scope":"shard","payload":{"id":"1"}}`
	pad := bytes.Repeat([]byte("a"), enqueueBodyLimit+1-len(prefix)-len(suffix))
	body := append(append([]byte(prefix), pad...), []byte(suffix)...)

	resp, err := node.NewNodeClient(conn).Forward(ctx, &node.ForwardRequest{
		Method:  http.MethodPost,
		Url:     TaskEnqueuePath,
		Headers: []*node.Header{{Name: "Content-Type", Values: []string{"application/json"}}},
		Body:    body,
	})
	s.Require().NoError(err)
	s.Equal(int32(http.StatusBadRequest), resp.Status)
	s.Equal("invalid_request", s.decodeError(resp.Body).Error.Code)
	s.Equal(0, s.runner.PendingCount())
}
