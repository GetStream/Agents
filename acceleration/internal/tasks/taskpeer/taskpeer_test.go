package taskpeer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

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

// shards is a Directory that knows a fixed node for each shard.
type shards struct {
	here  string
	nodes map[string]string
}

func (d shards) Shard() string { return d.here }

func (d shards) NodeInShard(_ context.Context, shard string) (string, error) {
	return d.nodes[shard], nil
}

type failingEnqueuer struct {
	err error
}

func (f failingEnqueuer) EnqueueRaw(context.Context, tasks.TaskType, []byte, tasks.Scope, tasks.EnqueueOptions) (tasks.TaskInfo, error) {
	return tasks.TaskInfo{}, f.err
}

type TaskPeerSuite struct {
	suite.Suite
	credential []byte
	runner     *taskstest.Runner
	received   []sampleEventTask
	maint      []sampleMaintenanceTask
	handler    *Handler
	forwarder  *node.Forwarder
	local      *taskstest.Runner
	localGot   []sampleEventTask
	mu         sync.Mutex
	paths      []string
}

func TestTaskPeerSuite(t *testing.T) {
	suite.Run(t, new(TaskPeerSuite))
}

func (s *TaskPeerSuite) SetupTest() {
	s.credential = []byte("peer-shared-secret")
	s.runner = taskstest.New(s.T(), taskstest.Manual())
	s.received, s.maint, s.paths, s.localGot = nil, nil, nil, nil
	tasks.RegisterFunc(s.runner.Registry(), func(_ context.Context, task sampleEventTask) error {
		s.received = append(s.received, task)
		return nil
	})
	tasks.RegisterFunc(s.runner.Registry(), func(_ context.Context, task sampleMaintenanceTask) error {
		s.maint = append(s.maint, task)
		return nil
	})
	s.handler = NewHandler(s.runner)
	s.forwarder = node.NewForwarder(slog.New(slog.DiscardHandler), s.credential)

	s.local = taskstest.New(s.T(), taskstest.Manual())
	tasks.RegisterFunc(s.local.Registry(), func(_ context.Context, task sampleEventTask) error {
		s.localGot = append(s.localGot, task)
		return nil
	})
	tasks.RegisterFunc(s.local.Registry(), func(context.Context, sampleMaintenanceTask) error { return nil })
}

// peerRouter is a router of another shard that queues what it is sent on h, answering 200
// for a queued task and 503 for any failure, as the router's own route does.
func (s *TaskPeerSuite) peerRouter(h *Handler) string {
	served := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.paths = append(s.paths, r.URL.Path)
		s.mu.Unlock()
		enqueued, err := h.Enqueue(r.Context(), r.Body)
		if err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		s.NoError(json.NewEncoder(w).Encode(enqueued))
	})
	srv := httptest.NewServer(node.Serve(served, [][]byte{s.credential}))
	s.T().Cleanup(srv.Close)
	return srv.Listener.Addr().String()
}

func (s *TaskPeerSuite) dispatcher(nodes map[string]string) (Dispatcher, *[]string) {
	var fallbacks []string
	return Dispatcher{
		Tasks:     tasks.NewManager(s.local),
		Directory: shards{here: "us", nodes: nodes},
		Forwarder: s.forwarder,
		Logger:    slog.New(slog.DiscardHandler),
		OnFallback: func(shard, work, _ string, _ error) {
			fallbacks = append(fallbacks, shard+"/"+work)
		},
	}, &fallbacks
}

func (s *TaskPeerSuite) enqueue(body string) (Enqueued, error) {
	return s.handler.Enqueue(s.T().Context(), strings.NewReader(body))
}

func (s *TaskPeerSuite) refused(body string) {
	s.T().Helper()
	_, err := s.enqueue(body)
	_, ok := errors.AsType[*RefusedError](err)
	s.True(ok, "want a refusal, got %v", err)
	s.Equal(0, s.runner.PendingCount())
}

func (s *TaskPeerSuite) TestATaskThatIsNotJSONIsRefused() {
	s.refused(`{not json`)
}

func (s *TaskPeerSuite) TestATaskWithNoTypeIsRefused() {
	s.refused(`{"queue":"events","payload":{}}`)
}

func (s *TaskPeerSuite) TestATaskOnAnUnknownQueueIsRefused() {
	s.refused(`{"task_type":"test:peer_event","queue":"no_such_queue","payload":{"id":"1"}}`)
}

func (s *TaskPeerSuite) TestATaskWithAnUnknownScopeIsRefused() {
	s.refused(`{"task_type":"test:peer_event","scope":"mars","payload":{"id":"1"}}`)
}

func (s *TaskPeerSuite) TestATaskWhoseQueueDoesNotTakeItsScopeIsRefused() {
	s.refused(`{"task_type":"test:peer_event","queue":"events","scope":"global","payload":{"id":"1"}}`)
}

func (s *TaskPeerSuite) TestATaskOfAnUnknownTypeIsRefused() {
	s.refused(`{"task_type":"no:such_task","payload":{}}`)
}

func (s *TaskPeerSuite) TestOptionsAboveTheirLimitsAreRefused() {
	s.refused(`{"task_type":"test:peer_event","max_retry":21,"payload":{"id":"1"}}`)
	s.refused(`{"task_type":"test:peer_event","timeout_ms":1800001,"payload":{"id":"1"}}`)
	s.refused(`{"task_type":"test:peer_event","process_in_ms":86400001,"payload":{"id":"1"}}`)
	s.refused(`{"task_type":"test:peer_event","unique_ms":86400001,"payload":{"id":"1"}}`)
}

func (s *TaskPeerSuite) TestNegativeOptionsAreRefused() {
	s.refused(`{"task_type":"test:peer_event","max_retry":-1,"payload":{"id":"1"}}`)
	s.refused(`{"task_type":"test:peer_event","timeout_ms":-1,"payload":{"id":"1"}}`)
	s.refused(`{"task_type":"test:peer_event","process_in_ms":-1,"payload":{"id":"1"}}`)
	s.refused(`{"task_type":"test:peer_event","unique_ms":-1,"payload":{"id":"1"}}`)
}

func (s *TaskPeerSuite) TestATaskLargerThanTheLimitIsRefusedBeforeItIsQueued() {
	prefix := `{"task_type":"test:peer_event","pad":"`
	suffix := `","payload":{"id":"1"}}`
	s.refused(prefix + strings.Repeat("a", enqueueBodyLimit+1-len(prefix)-len(suffix)) + suffix)
}

func (s *TaskPeerSuite) TestATaskTheBrokerCannotTakeIsAFailureNotARefusal() {
	s.handler = NewHandler(failingEnqueuer{err: errors.New("dial tcp 10.0.0.5:6379: connection refused")})

	_, err := s.enqueue(`{"task_type":"test:peer_event","payload":{"id":"1"}}`)

	s.Require().Error(err)
	_, refused := errors.AsType[*RefusedError](err)
	s.False(refused)
}

func (s *TaskPeerSuite) TestATaskIsQueuedOnceForItsTaskID() {
	body := `{"task_type":"test:peer_event","task_id":"evt-1","payload":{"id":"evt-1"}}`

	first, err := s.enqueue(body)
	s.Require().NoError(err)
	s.Equal(tasks.QueueEvents, first.Queue)
	s.False(first.Duplicate)
	second, err := s.enqueue(body)
	s.Require().NoError(err)
	s.True(second.Duplicate)

	s.Require().NoError(s.runner.Drain(s.T().Context()))
	s.Require().Len(s.received, 1)
	s.Equal("evt-1", s.received[0].ID)
}

func (s *TaskPeerSuite) TestATaskNamingNoQueueScopeOrOptionsGetsTheDefaults() {
	_, err := s.enqueue(`{"task_type":"test:peer_event","payload":{"id":"d"}}`)
	s.Require().NoError(err)
	s.Require().NoError(s.runner.Drain(s.T().Context()))

	recs := taskstest.Recorded[sampleEventTask](s.runner)
	s.Require().Len(recs, 1)
	s.Equal(tasks.QueueEvents, recs[0].Options.Queue)
	s.Equal(tasks.ScopeShard, recs[0].Scope)
	s.Equal(3, recs[0].Options.MaxRetry)
	s.False(recs[0].Options.HasRetry)
	s.Equal(2*time.Minute, recs[0].Options.Timeout)
}

func (s *TaskPeerSuite) TestATaskWithNoShardIsQueuedHereOnceForItsTaskID() {
	d, _ := s.dispatcher(nil)

	s.Require().NoError(d.Dispatch(s.T().Context(), Placement{}, "chat inbound", sampleEventTask{ID: "local-1"}, tasks.WithTaskID("dup-local")))
	s.Require().NoError(d.Dispatch(s.T().Context(), Placement{}, "chat inbound", sampleEventTask{ID: "local-1"}, tasks.WithTaskID("dup-local")))

	s.Require().NoError(s.local.Drain(s.T().Context()))
	s.Require().Len(s.localGot, 1)
	s.Equal("local-1", s.localGot[0].ID)
}

func (s *TaskPeerSuite) TestTasksForAnotherShardAreQueuedByTheNodeItsDirectoryNames() {
	d, _ := s.dispatcher(map[string]string{"eu": s.peerRouter(s.handler)})
	eu := Placement{Shards: []string{"eu"}, Strict: true}

	s.Require().NoError(d.Dispatch(s.T().Context(), eu, "chat inbound", sampleEventTask{ID: "remote-evt"}, tasks.WithTaskID("remote-evt-id")))
	s.Require().NoError(d.Dispatch(s.T().Context(), eu, "chat inbound", sampleEventTask{ID: "remote-evt"}, tasks.WithTaskID("remote-evt-id")))
	s.Require().NoError(d.Dispatch(s.T().Context(), eu, "maintenance", sampleMaintenanceTask{ID: "remote-maint"}))

	s.Equal(0, s.local.PendingCount())
	s.Require().NoError(s.runner.Drain(s.T().Context()))
	s.Require().Len(s.received, 1)
	s.Equal("remote-evt", s.received[0].ID)
	s.Require().Len(s.maint, 1)
	s.Equal("remote-maint", s.maint[0].ID)
	s.Equal([]string{EventDispatchPath, EventDispatchPath, TaskEnqueuePath}, s.paths)
}

func (s *TaskPeerSuite) TestATaskForAnotherShardArrivesWithItsOptionsAndScope() {
	d, _ := s.dispatcher(map[string]string{"eu": s.peerRouter(s.handler)})

	err := d.Dispatch(s.T().Context(), Placement{Shards: []string{"eu"}, Strict: true}, "maintenance",
		sampleMaintenanceTask{ID: "opts-1"},
		tasks.WithMaxRetry(5),
		tasks.WithTimeout(30*time.Second),
		tasks.WithProcessIn(time.Minute),
		tasks.WithUnique(time.Hour),
	)
	s.Require().NoError(err)
	s.runner.Advance(time.Minute)
	s.Require().NoError(s.runner.Drain(s.T().Context()))

	recs := taskstest.Recorded[sampleMaintenanceTask](s.runner)
	s.Require().Len(recs, 1)
	s.Equal(tasks.ScopeGlobal, recs[0].Scope)
	s.Equal(5, recs[0].Options.MaxRetry)
	s.True(recs[0].Options.HasRetry)
	s.Equal(30*time.Second, recs[0].Options.Timeout)
	s.Equal(time.Minute, recs[0].Options.ProcessIn)
	s.Equal(time.Hour, recs[0].Options.UniqueTTL)
}

func (s *TaskPeerSuite) TestAShardThatRefusesTheTaskLeavesItHereWhenPlacementIsNotStrict() {
	down := s.peerRouter(NewHandler(failingEnqueuer{err: errors.New("redis down")}))
	d, fallbacks := s.dispatcher(map[string]string{"eu": down})

	s.Require().NoError(d.Dispatch(s.T().Context(), Placement{Shards: []string{"eu"}}, "message webhook", sampleEventTask{ID: "fallback-1"}))

	s.Equal([]string{"eu/message webhook"}, *fallbacks)
	s.Require().NoError(s.local.Drain(s.T().Context()))
	s.Require().Len(s.localGot, 1)
	s.Equal("fallback-1", s.localGot[0].ID)
}

func (s *TaskPeerSuite) TestAShardThatRefusesTheTaskIsResidencyDownWhenPlacementIsStrict() {
	down := s.peerRouter(NewHandler(failingEnqueuer{err: errors.New("redis down")}))
	d, fallbacks := s.dispatcher(map[string]string{"eu": down})

	err := d.Dispatch(s.T().Context(), Placement{Shards: []string{"eu"}, Strict: true}, "message webhook", sampleEventTask{ID: "strict-1"})

	s.Require().ErrorIs(err, ErrResidencyDown)
	s.Empty(*fallbacks)
	s.Equal(0, s.local.PendingCount())
}

func (s *TaskPeerSuite) TestAStrictTaskGoesOnToTheNextShardWhenOneHasNoNode() {
	d, fallbacks := s.dispatcher(map[string]string{"de": s.peerRouter(s.handler)})

	s.Require().NoError(d.Dispatch(s.T().Context(), Placement{Shards: []string{"eu", "de"}, Strict: true}, "chat inbound", sampleEventTask{ID: "next-1"}))

	s.Empty(*fallbacks)
	s.Equal(0, s.local.PendingCount())
	s.Equal(1, s.runner.PendingCount())
}

func (s *TaskPeerSuite) TestAShardWithNoNodeLeavesTheTaskHereWhenPlacementIsNotStrict() {
	d, fallbacks := s.dispatcher(nil)

	s.Require().NoError(d.Dispatch(s.T().Context(), Placement{Shards: []string{"eu"}}, "chat inbound", sampleEventTask{ID: "none-1"}))

	s.Equal([]string{"eu/chat inbound"}, *fallbacks)
	s.Equal(1, s.local.PendingCount())
}

func (s *TaskPeerSuite) TestWithoutADirectoryAStrictTaskForAnotherShardIsResidencyDown() {
	d, _ := s.dispatcher(nil)
	d.Directory = nil

	err := d.Dispatch(s.T().Context(), Placement{Shards: []string{"eu"}, Strict: true}, "chat inbound", sampleEventTask{ID: "x"})

	s.Require().ErrorIs(err, ErrResidencyDown)
	s.Equal(0, s.local.PendingCount())
}

func (s *TaskPeerSuite) TestWithoutATaskManagerNothingIsDispatched() {
	d, _ := s.dispatcher(nil)
	d.Tasks = nil

	s.Require().Error(d.Dispatch(s.T().Context(), Placement{}, "chat inbound", sampleEventTask{ID: "x"}))
}

func (s *TaskPeerSuite) TestARefusalNamesTheValueThePeerSent() {
	_, err := s.handler.Enqueue(s.T().Context(), bytes.NewReader([]byte(`{"task_type":"test:peer_event","queue":"nope","payload":{}}`)))
	refused, ok := errors.AsType[*RefusedError](err)
	s.Require().True(ok)
	s.Equal(`unknown queue "nope"`, refused.Message)
}
