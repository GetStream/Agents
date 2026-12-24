package api

import (
	"context"
	"errors"
	"net/http"

	apirouting "github.com/GetStream/Vision-Agents/acceleration/internal/api/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
	"github.com/danielgtaylor/huma/v2"
)

type deleteSessionRequest struct {
	ID string `path:"id" doc:"The ID of the session."`
}

func (s *Server) registerSessionDelete(route *apirouting.Router) {
	route.Delete("/agents/sessions/{id}", apirouting.LegacyHumaController(huma.Operation{
		OperationID:   "deleteSession",
		Summary:       "Delete a session",
		DefaultStatus: http.StatusNoContent,
		Description: "Stops the session if it runs, then deletes its turns, their items and the memories " +
			"that it added. The router does not delete the memories from other sessions. " +
			"The router also hard deletes the Stream Chat channel of the conversation if the router made the channel " +
			"for this session and no other session or channel line uses the conversation. " +
			"The router keeps all other channels, for example the channel of a conversation that another session started " +
			"and the channel of a call transcript. The router also keeps the channel if the router can no longer " +
			"act in the Stream app of the conversation, or if Stream Chat refuses the router permission to delete it. If the memory " +
			"store fails, the request fails with a 503 memory_unavailable, and the session stays stopped. " +
			"If Stream Chat fails, the request fails with a 503 unavailable, and the session stays stopped. " +
			"Send the delete request again. A client device can call it.",
		Responses:  map[string]*huma.Response{"204": {Description: "The session is deleted"}},
		Errors:     []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusServiceUnavailable},
		Extensions: map[string]any{clientAccessibleExtension: true},
	}, s.deleteSession))
}

// deleteSession deletes one of the caller's sessions and what it remembered.
func (s *Server) deleteSession(ctx context.Context, request *deleteSessionRequest) (*struct{}, error) {
	if _, ok := CustomerFrom(ctx); !ok {
		return nil, errMissingCustomer
	}
	if _, failure := s.storedOrLiveSession(ctx, request.ID); failure != nil {
		return nil, failure
	}
	err := s.sessions.Delete(ctx, request.ID, OwnerFrom(ctx))
	if errors.Is(err, session.ErrTranscriptFailed) {
		recordFailure(ctx, err, stack.Trace(err))
		return nil, errTranscriptKept
	}
	if err != nil {
		return nil, memoryFailure(ctx, err, errSessionKept)
	}
	return nil, nil
}

// errTranscriptKept names no vendor error: what Stream Chat said is for the log.
var errTranscriptKept = unavailable("the router could not delete the Stream Chat transcript of the session now, " +
	"so it did not delete the session: try again later")
