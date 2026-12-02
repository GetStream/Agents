package controller

import (
	"context"
	"net/http"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/endpoint"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/sessions/payload"
)

// DeleteSession deletes one of the caller's sessions and what it remembered.
type DeleteSession struct {
	Deps Deps
}

var _ endpoint.Controller[*payload.DeleteSessionInput, *payload.DeleteSessionOutput] = DeleteSession{}

func (DeleteSession) Spec() endpoint.Spec {
	return endpoint.Spec{
		Name:    "deleteSession",
		Summary: "Delete a session",
		Description: "Deletes the session, running or stopped: it is stopped first if it is " +
			"running, then its turns and their items are deleted, and so is everything it " +
			"taught the memory store. Memories other sessions learned about the same user are " +
			"kept. The transcript a conversation in writing kept in Stream Chat is not deleted.\n\n" +
			"If the memory store fails, the answer is a 503 memory_unavailable and the " +
			"session is kept, stopped: deleting it again later deletes the rest.\n\n" +
			"To end a call and keep the conversation, stop the session instead.",
		Status:            http.StatusNoContent,
		StatusDescription: "The session is deleted",
		Access:            endpoint.AccessClientAccessible,
		Errors: map[int]string{
			http.StatusBadRequest:         "",
			http.StatusUnauthorized:       "",
			http.StatusNotFound:           "",
			http.StatusServiceUnavailable: "",
		},
	}
}

func (c DeleteSession) Handle(ctx context.Context, in *payload.DeleteSessionInput) (*payload.DeleteSessionOutput, error) {
	if _, err := c.Deps.Identity(ctx); err != nil {
		return nil, err
	}
	if err := c.Deps.DeleteSession(ctx, in.ID); err != nil {
		return nil, err
	}
	return nil, nil
}
