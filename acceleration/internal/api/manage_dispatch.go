package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
	taskpeer "github.com/GetStream/Vision-Agents/acceleration/internal/tasks/peer"
)

func (s *Server) serveTaskPeer(w http.ResponseWriter, r *http.Request) {
	handler := s.taskPeer
	if handler == nil {
		handler = taskpeer.NewHandler(nil, s.logger)
	}
	handler.Serve(w, r, writeError)
}

// DispatchToShard queues task onto the target shard's broker: directly via s.tasks when the
// target matches this shard, or via a peer-forwarded RPC to a router in the target shard.
func (s *Server) DispatchToShard(ctx context.Context, place placement, targetNode string, work string, task tasks.Task, opts ...tasks.Option) error {
	d := taskpeer.Dispatcher{
		Tasks:      s.tasks,
		Directory:  s.directory,
		Forwarder:  s.forwarder,
		Logger:     s.logger,
		OnFallback: s.doneHere,
	}
	err := d.Dispatch(ctx, taskpeer.Placement{
		Shards: place.shards,
		Strict: place.strict,
	}, targetNode, work, task, opts...)
	if errors.Is(err, taskpeer.ErrResidencyDown) {
		return errResidencyDown
	}
	return err
}
