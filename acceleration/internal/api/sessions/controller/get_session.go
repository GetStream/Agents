package controller

import (
	"context"
	"net/http"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/endpoint"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/sessions/payload"
)

// GetSession reads one of the caller's sessions.
type GetSession struct {
	Deps Deps
}

var _ endpoint.Controller[*payload.GetSessionInput, *payload.GetSessionOutput] = GetSession{}

func (GetSession) Spec() endpoint.Spec {
	return endpoint.Spec{
		Name:    "getSession",
		Summary: "One session",
		Description: "Reading a session is open to the device holding it, for the same reason listing and " +
			"stopping are: it is the conversation the caller is having. A session belonging to " +
			"somebody else is reported as not found rather than refused, so this is not a way to " +
			"find out whose an id is.\n" +
			"A session that ended is read too. A backend is also given its summary, review and usage, " +
			"which a device asks the backend for, and the instructions of a running session, which a " +
			"device is never given.",
		StatusDescription: "The session",
		Access:            endpoint.AccessClientAccessible,
		Errors: map[int]string{
			http.StatusBadRequest:   "",
			http.StatusUnauthorized: "",
			http.StatusForbidden:    "",
			http.StatusNotFound:     "",
		},
	}
}

func (c GetSession) Handle(ctx context.Context, in *payload.GetSessionInput) (*payload.GetSessionOutput, error) {
	found, err := c.Deps.ReadSession(ctx, in.Id)
	if err != nil {
		return nil, err
	}
	return &payload.GetSessionOutput{Body: found}, nil
}
