package api

import (
	"errors"
	"net/http"

	"github.com/GetStream/Vision-Agents/acceleration/internal/node"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks/shardroute"
)

// serveTaskPeer queues a task that a router of another shard forwarded here. Only
// keyring-authenticated peers (node.Forwarded) may call it; every other caller,
// including staff manage keys, gets 404.
func (s *Server) serveTaskPeer(w http.ResponseWriter, r *http.Request) {
	if !node.Forwarded(r.Context()) {
		writeError(w, notFound("no such route"))
		return
	}
	if s.taskReceiver == nil {
		writeError(w, unavailable("this router has no async dispatcher, so it cannot take the task; send it to a router in the shard that runs async tasks"))
		return
	}
	enqueued, err := s.taskReceiver.Enqueue(r.Context(), r.Body)
	if refused, ok := errors.AsType[*shardroute.RefusedError](err); ok {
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

// queued is a hook's outcome of queuing a message: one already queued is done, and one
// that no shard of its residency could take is errResidencyDown.
func queued(err error) error {
	switch {
	case errors.Is(err, tasks.ErrTaskIDConflict), errors.Is(err, tasks.ErrDuplicateTask):
		return nil
	case errors.Is(err, tasks.ErrShardUnavailable):
		return errResidencyDown
	}
	return err
}
