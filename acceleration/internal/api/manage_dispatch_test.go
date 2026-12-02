package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/chatinbound/tasks"
	"github.com/GetStream/Vision-Agents/acceleration/internal/node"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks/taskstest"
)

func TestInternalEnqueueAcceptsOnlyPeerForwardedRequests(t *testing.T) {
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
		RawTasks:  tr,
	})
	require.NoError(t, err)
	h := srv.Handler()

	payload, err := json.Marshal(chatinboundtasks.DispatchMessage{
		StreamAppPK: 101,
		MessageID:   "msg-1",
		Body:        []byte(`{"type":"message.new"}`),
	})
	require.NoError(t, err)
	body, err := json.Marshal(internalEnqueueRequest{
		TaskType: chatinboundtasks.TypeDispatchMessage,
		Queue:    tasks.QueueEvents,
		Scope:    tasks.ScopeShard,
		TaskID:   "chatinbound:101:msg-1",
		Payload:  payload,
	})
	require.NoError(t, err)

	// Unauthenticated request -> 404
	req := httptest.NewRequest(http.MethodPost, internalEventDispatchPath, bytes.NewReader(body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusNotFound, rec.Code)

	// Staff X-Manage-Key (even valid) -> 404 (peer-only route)
	req = httptest.NewRequest(http.MethodPost, internalTaskEnqueuePath, bytes.NewReader(body))
	req.Header.Set(manageKeyHeader, "secret-manage-key")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusNotFound, rec.Code)

	// Spoofed X-Acceleration-Forwarded header -> 404
	req = httptest.NewRequest(http.MethodPost, internalEventDispatchPath, bytes.NewReader(body))
	req.Header.Set(node.ForwardedHeader, "1")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusNotFound, rec.Code)

	// Authenticated peer forward via gRPC -> 200 and queued
	peerSrv := httptest.NewServer(node.Serve(h, [][]byte{credential}))
	t.Cleanup(peerSrv.Close)

	forwarder := node.NewForwarder(nil, credential)
	askReq, err := http.NewRequestWithContext(context.Background(), http.MethodPost, internalEventDispatchPath, bytes.NewReader(body))
	require.NoError(t, err)
	askReq.Header.Set("Content-Type", "application/json")
	resp, err := forwarder.Ask(context.Background(), peerSrv.Listener.Addr().String(), askReq, body)
	require.NoError(t, err)
	require.Equal(t, int32(http.StatusOK), resp.Status)

	var enqueueResp internalEnqueueResponse
	require.NoError(t, json.Unmarshal(resp.Body, &enqueueResp))
	assert.Equal(t, tasks.QueueEvents, enqueueResp.Queue)
	assert.False(t, enqueueResp.Duplicate)
	assert.Equal(t, 1, tr.PendingCount())

	// Duplicate TaskID via peer forward -> 200 idempotent
	askReq2, err := http.NewRequestWithContext(context.Background(), http.MethodPost, internalTaskEnqueuePath, bytes.NewReader(body))
	require.NoError(t, err)
	resp2, err := forwarder.Ask(context.Background(), peerSrv.Listener.Addr().String(), askReq2, body)
	require.NoError(t, err)
	require.Equal(t, int32(http.StatusOK), resp2.Status)
	var dupResp internalEnqueueResponse
	require.NoError(t, json.Unmarshal(resp2.Body, &dupResp))
	assert.True(t, dupResp.Duplicate)

	// Unknown task type -> 400
	unknownBody, err := json.Marshal(internalEnqueueRequest{
		TaskType: "no:such_task",
		Queue:    tasks.QueueEvents,
		Scope:    tasks.ScopeShard,
		Payload:  []byte(`{}`),
	})
	require.NoError(t, err)
	askReq3, err := http.NewRequestWithContext(context.Background(), http.MethodPost, internalTaskEnqueuePath, bytes.NewReader(unknownBody))
	require.NoError(t, err)
	resp3, err := forwarder.Ask(context.Background(), peerSrv.Listener.Addr().String(), askReq3, unknownBody)
	require.NoError(t, err)
	assert.Equal(t, int32(http.StatusBadRequest), resp3.Status)

	// Out-of-range options -> 400
	tooMany := 99
	badOptsBody, err := json.Marshal(internalEnqueueRequest{
		TaskType: chatinboundtasks.TypeDispatchMessage,
		Queue:    tasks.QueueEvents,
		Scope:    tasks.ScopeShard,
		MaxRetry: &tooMany,
		Payload:  payload,
	})
	require.NoError(t, err)
	askReq4, err := http.NewRequestWithContext(context.Background(), http.MethodPost, internalTaskEnqueuePath, bytes.NewReader(badOptsBody))
	require.NoError(t, err)
	resp4, err := forwarder.Ask(context.Background(), peerSrv.Listener.Addr().String(), askReq4, badOptsBody)
	require.NoError(t, err)
	assert.Equal(t, int32(http.StatusBadRequest), resp4.Status)

	// Drain executes handler once
	require.NoError(t, tr.Drain(context.Background()))
	require.Len(t, received, 1)
	assert.Equal(t, "msg-1", received[0].MessageID)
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
	answer, settled := srv.answerOnce(context.Background(), origin, messageEvent{ChannelID: "c1"})
	assert.True(t, answer)
	assert.True(t, settled)

	// Second call is fenced out
	answer, settled = srv.answerOnce(context.Background(), origin, messageEvent{ChannelID: "c1"})
	assert.False(t, answer)
	assert.True(t, settled)

	// Release allows retry
	srv.unanswered(context.Background(), origin)
	answer, settled = srv.answerOnce(context.Background(), origin, messageEvent{ChannelID: "c1"})
	assert.True(t, answer)
	assert.True(t, settled)

	// Heard cache round-trip
	assert.Nil(t, srv.loadAsyncHeard(context.Background(), 77, "msg-fence-1"))
	srv.saveAsyncHeard(context.Background(), 77, "msg-fence-1", "transcribed hello")
	heard := srv.loadAsyncHeard(context.Background(), 77, "msg-fence-1")
	require.NotNil(t, heard)
	assert.Equal(t, "transcribed hello", *heard)
}
