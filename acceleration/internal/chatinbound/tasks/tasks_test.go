package chatinboundtasks_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/chatinbound/tasks"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks/taskstest"
)

type fakeDispatcher struct {
	handled []chatinboundtasks.DispatchMessage
}

func (f *fakeDispatcher) AnswerAsyncChatInbound(ctx context.Context, task chatinboundtasks.DispatchMessage) error {
	f.handled = append(f.handled, task)
	tasks.RecordResult(ctx, "answered:"+task.MessageID)
	return nil
}

func TestDispatchMessageTaskWithAsynctest(t *testing.T) {
	tr := taskstest.New(t)
	fake := &fakeDispatcher{}
	chatinboundtasks.Register(tr.Registry(), chatinboundtasks.Deps{Dispatcher: fake})

	_, err := tasks.Enqueue(context.Background(), tr, chatinboundtasks.DispatchMessage{
		StreamAppPK: 42,
		MessageID:   "msg-1",
		CustomerID:  "cust-1",
		Body:        []byte(`{"type":"message.new"}`),
	}, tasks.WithTaskID("chatinbound:42:msg-1"))
	require.NoError(t, err)

	require.Len(t, fake.handled, 1)
	recs := taskstest.Recorded[chatinboundtasks.DispatchMessage](tr)
	require.Len(t, recs, 1)
	assert.Equal(t, int64(42), recs[0].Args.StreamAppPK)
	assert.Equal(t, "msg-1", recs[0].Args.MessageID)
	assert.Equal(t, tasks.QueueEvents, recs[0].Queue)
	assert.Equal(t, tasks.ScopeShard, recs[0].Scope)
	assert.Equal(t, "answered:msg-1", recs[0].Result)
}
