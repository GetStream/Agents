package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/GetStream/Vision-Agents/acceleration/internal/node"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks/taskpeer"
)

// serveTaskPeer queues a task that a router of another shard forwarded here. Only
// keyring-authenticated peers (node.Forwarded) may call it; every other caller,
// including staff manage keys, gets 404.
func (s *Server) serveTaskPeer(w http.ResponseWriter, r *http.Request) {
	if !node.Forwarded(r.Context()) {
		writeError(w, notFound("no such route"))
		return
	}
	if s.taskPeer == nil {
		writeError(w, unavailable("this router has no async dispatcher, so it cannot take the task; send it to a router in the shard that runs async tasks"))
		return
	}
	enqueued, err := s.taskPeer.Enqueue(r.Context(), r.Body)
	if refused, ok := errors.AsType[*taskpeer.RefusedError](err); ok {
		writeError(w, invalidRequest(refused.Message))
		return
	}
	if err != nil {
		s.logger.ErrorContext(r.Context(), "internal async enqueue failed", "error", err)
		writeError(w, unavailable("could not enqueue the task; try again, and if it keeps failing check that the shard's Redis is reachable"))
		return
	}
	writeJSON(w, enqueued)
}

// DispatchToShard queues task onto the target shard's broker: directly via s.tasks when the
// target matches this shard, or via a peer-forwarded RPC to a router in the target shard.
func (s *Server) DispatchToShard(ctx context.Context, place placement, work string, task tasks.Task, opts ...tasks.Option) error {
	d := taskpeer.Dispatcher{
		Tasks:      s.tasks,
		Forwarder:  s.forwarder,
		Logger:     s.logger,
		OnFallback: s.doneHere,
	}
	// A nil *node.Directory in the interface would not compare equal to nil.
	if s.directory != nil {
		d.Directory = s.directory
	}
	err := d.Dispatch(ctx, taskpeer.Placement{Shards: place.shards, Strict: place.strict}, work, task, opts...)
	if errors.Is(err, taskpeer.ErrResidencyDown) {
		return errResidencyDown
	}
	return err
}
