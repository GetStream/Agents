//go:build integration

package api

import (
	"context"
	"log/slog"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/GetStream/Vision-Agents/acceleration/internal/chatinbound/tasks"
	"github.com/GetStream/Vision-Agents/acceleration/internal/node"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks/taskpeer"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks/taskstest"
)

// TaskDispatchSuite runs DispatchToShard against a real node directory.
type TaskDispatchSuite struct {
	RouterSuite
}

func TestTaskDispatchSuite(t *testing.T) {
	runSuite(t, new(TaskDispatchSuite))
}

// queuesHere has the suite's router queue its own tasks on a runner the test reads.
func (s *TaskDispatchSuite) queuesHere() *taskstest.Runner {
	local := taskstest.New(s.T(), taskstest.Manual())
	tasks.RegisterFunc(local.Registry(), func(context.Context, chatinboundtasks.DispatchMessage) error { return nil })
	original := s.router.tasks
	s.router.tasks = tasks.NewManager(local)
	s.T().Cleanup(func() { s.router.tasks = original })
	return local
}

func (s *TaskDispatchSuite) TestATaskForAnotherShardIsQueuedByARouterOfThatShard() {
	local := s.queuesHere()
	remote := taskstest.New(s.T(), taskstest.Manual())
	tasks.RegisterFunc(remote.Registry(), func(context.Context, chatinboundtasks.DispatchMessage) error { return nil })
	peer, err := NewServer(Options{Routers: s.modalities, TaskPeer: taskpeer.NewHandler(remote), Logger: slog.New(slog.DiscardHandler)})
	s.Require().NoError(err)
	_, accepted := s.sealer.Derive(node.CredentialPurpose)
	listener := httptest.NewServer(node.Serve(peer.Handler(), accepted))
	s.T().Cleanup(listener.Close)
	shard := "taskpeer-" + uuid.NewString()
	s.nodeDirectory(listener, shard, slog.New(slog.DiscardHandler))

	err = s.router.DispatchToShard(s.T().Context(), placement{shards: []string{shard}, strict: true}, "chat inbound",
		chatinboundtasks.DispatchMessage{StreamAppPK: 1, MessageID: "m1"})

	s.Require().NoError(err)
	s.Equal(1, remote.PendingCount())
	s.Equal(0, local.PendingCount())
}

func (s *TaskDispatchSuite) TestATaskForAShardWithNoRouterUpIsQueuedHereAndCounted() {
	local := s.queuesHere()
	shard := "taskpeer-" + uuid.NewString()
	before := testutil.ToFloat64(shardFallbacks.WithLabelValues(shard, "chat inbound"))

	err := s.router.DispatchToShard(s.T().Context(), placement{shards: []string{shard}}, "chat inbound",
		chatinboundtasks.DispatchMessage{StreamAppPK: 1, MessageID: "m2"})

	s.Require().NoError(err)
	s.Equal(1, local.PendingCount())
	s.Equal(before+1, testutil.ToFloat64(shardFallbacks.WithLabelValues(shard, "chat inbound")))
}
