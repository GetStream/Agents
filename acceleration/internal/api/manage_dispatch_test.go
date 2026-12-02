package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/chatinbound/tasks"
	"github.com/GetStream/Vision-Agents/acceleration/internal/node"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
	taskpeer "github.com/GetStream/Vision-Agents/acceleration/internal/tasks/peer"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks/taskstest"
)

func TestInternalEnqueueMountsPeerHandlerBehindPeerAuth(t *testing.T) {
	tr := taskstest.New(t, taskstest.Manual())
	var received []chatinboundtasks.DispatchMessage
	tasks.RegisterFunc(tr.Registry(), func(ctx context.Context, task chatinboundtasks.DispatchMessage) error {
		received = append(received, task)
		return nil
	})

	credential := []byte("peer-shared-secret")
	srv, err := NewServer(Options{
		Routers:   map[routing.Modality]routing.Inspector{routing.LLM: idleInspector{}},
		ManageKey: "secret-manage-key",
		Tasks:     tasks.NewManager(tr),
		TaskPeer:  taskpeer.NewHandler(tr, nil),
	})
	require.NoError(t, err)
	h := srv.Handler()

	payload, err := json.Marshal(chatinboundtasks.DispatchMessage{
		StreamAppPK: 101,
		MessageID:   "msg-1",
		Body:        []byte(`{"type":"message.new"}`),
	})
	require.NoError(t, err)
	body, err := json.Marshal(map[string]any{
		"task_type": chatinboundtasks.TypeDispatchMessage,
		"queue":     tasks.QueueEvents,
		"scope":     tasks.ScopeShard,
		"task_id":   "chatinbound:101:msg-1",
		"payload":   json.RawMessage(payload),
	})
	require.NoError(t, err)

	// Unauthenticated request -> 404
	req := httptest.NewRequest(http.MethodPost, taskpeer.EventDispatchPath, bytes.NewReader(body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	require.Equal(t, http.StatusNotFound, rec.Code)

	// Staff X-Manage-Key (even valid) -> 404 (peer-only route)
	req = httptest.NewRequest(http.MethodPost, taskpeer.TaskEnqueuePath, bytes.NewReader(body))
	req.Header.Set(manageKeyHeader, "secret-manage-key")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	require.Equal(t, http.StatusNotFound, rec.Code)

	// Spoofed X-Acceleration-Forwarded header -> 404
	req = httptest.NewRequest(http.MethodPost, taskpeer.EventDispatchPath, bytes.NewReader(body))
	req.Header.Set(node.ForwardedHeader, "1")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	require.Equal(t, http.StatusNotFound, rec.Code)

	// Authenticated peer forward via gRPC -> 200 and queued
	peerSrv := httptest.NewServer(node.Serve(h, [][]byte{credential}))
	t.Cleanup(peerSrv.Close)

	forwarder := node.NewForwarder(nil, credential)
	askReq, err := http.NewRequestWithContext(t.Context(), http.MethodPost, taskpeer.EventDispatchPath, bytes.NewReader(body))
	require.NoError(t, err)
	askReq.Header.Set("Content-Type", "application/json")
	resp, err := forwarder.Ask(t.Context(), peerSrv.Listener.Addr().String(), askReq, body)
	require.NoError(t, err)
	require.Equal(t, int32(http.StatusOK), resp.Status)

	require.NoError(t, tr.Drain(t.Context()))
	require.Len(t, received, 1)
	require.Equal(t, "msg-1", received[0].MessageID)
}

func TestInternalEnqueueWithoutTaskPeerAnswersUnavailable(t *testing.T) {
	credential := []byte("peer-shared-secret")
	srv, err := NewServer(Options{
		Routers: map[routing.Modality]routing.Inspector{routing.LLM: idleInspector{}},
	})
	require.NoError(t, err)
	peerSrv := httptest.NewServer(node.Serve(srv.Handler(), [][]byte{credential}))
	t.Cleanup(peerSrv.Close)

	body := []byte(`{"task_type":"chatinbound:dispatch_message","payload":{}}`)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, taskpeer.TaskEnqueuePath, bytes.NewReader(body))
	require.NoError(t, err)
	resp, err := node.NewForwarder(nil, credential).Ask(t.Context(), peerSrv.Listener.Addr().String(), req, body)
	require.NoError(t, err)
	require.Equal(t, int32(http.StatusServiceUnavailable), resp.Status)
	var env apierr.ErrorResponse
	require.NoError(t, json.Unmarshal(resp.Body, &env))
	require.Equal(t, "unavailable", env.Error.Code)
}

func TestDispatchToShardForwardsToTheTargetNodeAndCountsAFallback(t *testing.T) {
	credential := []byte("peer-secret")

	remote := taskstest.New(t, taskstest.Manual())
	var remoteMsg []chatinboundtasks.DispatchMessage
	tasks.RegisterFunc(remote.Registry(), func(_ context.Context, task chatinboundtasks.DispatchMessage) error {
		remoteMsg = append(remoteMsg, task)
		return nil
	})

	tr := taskstest.New(t, taskstest.Manual())
	var localMsg []chatinboundtasks.DispatchMessage
	tasks.RegisterFunc(tr.Registry(), func(_ context.Context, task chatinboundtasks.DispatchMessage) error {
		localMsg = append(localMsg, task)
		return nil
	})

	upSrv := httptest.NewServer(node.Serve(taskpeer.NewHandler(remote, nil), [][]byte{credential}))
	t.Cleanup(upSrv.Close)
	downSrv := httptest.NewServer(node.Serve(taskpeer.NewHandler(nil, nil), [][]byte{credential}))
	t.Cleanup(downSrv.Close)

	srv, err := NewServer(Options{
		Routers: map[routing.Modality]routing.Inspector{routing.LLM: idleInspector{}},
		Tasks:   tasks.NewManager(tr),
	})
	require.NoError(t, err)
	srv.forwarder = node.NewForwarder(nil, credential)

	// Strict dispatch to an up peer: task queued on remote, not local.
	err = srv.DispatchToShard(
		t.Context(),
		placement{shards: []string{"eu"}, strict: true},
		upSrv.Listener.Addr().String(),
		"chat inbound",
		chatinboundtasks.DispatchMessage{StreamAppPK: 1, MessageID: "m1"},
	)
	require.NoError(t, err)
	require.Equal(t, 0, tr.PendingCount())
	require.NoError(t, remote.Drain(t.Context()))
	require.Len(t, remoteMsg, 1)
	require.Equal(t, "m1", remoteMsg[0].MessageID)

	// Non-strict dispatch to a down peer: falls back locally, increments shardFallbacks.
	before := testutil.ToFloat64(shardFallbacks.WithLabelValues("eu", "chat inbound"))
	err = srv.DispatchToShard(
		t.Context(),
		placement{shards: []string{"eu"}, strict: false},
		downSrv.Listener.Addr().String(),
		"chat inbound",
		chatinboundtasks.DispatchMessage{StreamAppPK: 2, MessageID: "m2"},
	)
	require.NoError(t, err)
	require.Equal(t, before+1, testutil.ToFloat64(shardFallbacks.WithLabelValues("eu", "chat inbound")))
	require.NoError(t, tr.Drain(t.Context()))
	require.Len(t, localMsg, 1)
	require.Equal(t, "m2", localMsg[0].MessageID)
}


func TestDispatchToShardTranslatesResidencyDownToAPIError(t *testing.T) {
	tr := taskstest.New(t, taskstest.Manual())
	srv, err := NewServer(Options{
		Routers: map[routing.Modality]routing.Inspector{routing.LLM: idleInspector{}},
		Tasks:   tasks.NewManager(tr),
	})
	require.NoError(t, err)

	err = srv.DispatchToShard(
		t.Context(),
		placement{shards: []string{"eu"}, strict: true},
		"",
		"chat inbound",
		chatinboundtasks.DispatchMessage{StreamAppPK: 1, MessageID: "m1"},
	)
	require.Error(t, err)
	var apiErr APIError
	require.ErrorAs(t, err, &apiErr)
	require.Equal(t, errResidencyDown.Code, apiErr.Code)
}

func TestChatInboundInMemoryFenceAndHeardCache(t *testing.T) {
	tr := taskstest.New(t, taskstest.Manual())
	srv, err := NewServer(Options{
		Routers: map[routing.Modality]routing.Inspector{routing.LLM: idleInspector{}},
		Tasks:   tasks.NewManager(tr),
	})
	require.NoError(t, err)

	// Verify settlement fence (in-memory fallback when Redis is absent)
	origin := hookOrigin{app: 77, queuedMessage: "msg-fence-1"}
	answer, settled := srv.answerOnce(t.Context(), origin, messageEvent{ChannelID: "c1"})
	require.True(t, answer)
	require.True(t, settled)

	// Second call is fenced out
	answer, settled = srv.answerOnce(t.Context(), origin, messageEvent{ChannelID: "c1"})
	require.False(t, answer)
	require.True(t, settled)

	// Release allows retry
	srv.unanswered(t.Context(), origin)
	answer, settled = srv.answerOnce(t.Context(), origin, messageEvent{ChannelID: "c1"})
	require.True(t, answer)
	require.True(t, settled)

	// Heard cache round-trip
	require.Nil(t, srv.loadAsyncHeard(t.Context(), 77, "msg-fence-1"))
	srv.saveAsyncHeard(t.Context(), 77, "msg-fence-1", "transcribed hello")
	heard := srv.loadAsyncHeard(t.Context(), 77, "msg-fence-1")
	require.NotNil(t, heard)
	require.Equal(t, "transcribed hello", *heard)
}
