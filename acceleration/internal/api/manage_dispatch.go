package api

import (
	"errors"
	"net/http"

	"github.com/GetStream/Vision-Agents/acceleration/internal/node"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks/shardroute"
)

// acceptTaskForPeer queues a task that a router of another shard sent here. Only
// keyring-authenticated peers (node.Forwarded) may call it; every other caller,
// including staff manage keys, gets 404.
func (s *Server) acceptTaskForPeer(w http.ResponseWriter, r *http.Request) {
	if !node.Forwarded(r.Context()) {
		writeError(w, notFound("no such route"))
		return
	}
	if s.taskReceiver == nil {
		writeError(w, unavailable("this router does not accept tasks from other shards; send the task to another router of this shard"))
		return
	}
	accepted, err := s.taskReceiver.Accept(r.Context(), r.Body)
	if refused, ok := errors.AsType[*shardroute.RefusedError](err); ok {
		writeError(w, invalidRequest(refused.Message))
		return
	}
	if err != nil {
		s.logger.ErrorContext(r.Context(), "could not queue a task another shard sent", "error", err)
		writeError(w, unavailable("this router could not queue the task; send it again"))
		return
	}
	writeJSON(w, accepted)
}

// queueFailure is what a hook answers for err, the outcome of queuing a message: nothing for
// one already queued, and errResidencyDown for one that no shard of its residency took.
func queueFailure(err error) error {
	switch {
	case errors.Is(err, tasks.ErrTaskIDConflict), errors.Is(err, tasks.ErrDuplicateTask):
		return nil
	case errors.Is(err, tasks.ErrShardUnavailable):
		return errResidencyDown
	}
	return err
}
