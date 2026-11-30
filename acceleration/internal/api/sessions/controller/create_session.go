package controller

import (
	"context"
	"net/http"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/endpoint"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/sessions/payload"
)

// CreateSession joins a call and returns the session running it.
type CreateSession struct {
	Deps Deps
}

var _ endpoint.Controller[*payload.CreateSessionInput, *payload.CreateSessionOutput] = CreateSession{}

func (CreateSession) Spec() endpoint.Spec {
	return endpoint.Spec{
		Name:    "createSession",
		Summary: "Join a call as a voice agent",
		Description: "The whole conversation runs here: the agent joins the call, transcribes what it hears, " +
			"answers it and speaks back, all through the routers. The caller keeps the session id " +
			"and watches the conversation over the events socket.\n" +
			"It returns once the agent is in the call, so a session that comes back is one that is " +
			"already listening. Tools declared here are the caller's own: the model asks for them " +
			"over the events socket and waits for the caller to answer.",
		Status:            http.StatusCreated,
		StatusDescription: "The agent is in the call",
		Access:            endpoint.AccessClientAccessible,
		Errors: map[int]string{
			http.StatusBadRequest:   "",
			http.StatusUnauthorized: "",
			http.StatusForbidden:    "",
			http.StatusNotFound:     "",
			http.StatusConflict:     "A session with that id already exists, another session holds the conversation it names open, or the call placed for this phone session ended without an answer (call_unanswered)",
		},
	}
}

func (c CreateSession) Handle(ctx context.Context, in *payload.CreateSessionInput) (*payload.CreateSessionOutput, error) {
	identity, err := c.Deps.Identity(ctx)
	if err != nil {
		return nil, err
	}
	sessions, err := c.Deps.Sessions()
	if err != nil {
		return nil, err
	}
	if err := c.Deps.RefuseSession(ctx, identity.AppID, in.Body); err != nil {
		return nil, err
	}

	// A config is read before the session is created rather than inside it, so a caller
	// naming one that is not theirs is told so instead of getting a session that quietly
	// ignored it.
	config, err := c.Deps.ConfigFor(ctx, identity.AppID, in.Body.ConfigId, in.Body.Agent)
	if err != nil {
		return nil, err
	}
	if err := c.Deps.RefuseFloorControl(ctx, in.Body); err != nil {
		return nil, err
	}

	spec := c.Deps.SpecOf(ctx, in.Body, identity.AppID, config)
	ctx = c.Deps.ThreadConversation(ctx, identity.AppID, &spec)
	// Who asked comes from the credential rather than from SpecOf, which merges the request
	// with the config and so only ever sees what the caller was willing to say about
	// themselves. Both halves are recorded, because the name is only worth what the kind
	// says it is: this pair is what the session is owned by and what every later request
	// for it is matched against.
	spec.Caller = identity.Caller
	spec.CallerKind = identity.Kind
	spec.NameProject(in.Body.ProjectId, spec.CallerKind)
	created, err := sessions.Create(ctx, spec)
	if err != nil {
		return nil, c.Deps.CreateFailure(ctx, identity.AppID, err)
	}
	c.Deps.RememberTimezone(ctx, identity.AppID, spec)
	return &payload.CreateSessionOutput{Body: c.Deps.SessionOf(ctx, created)}, nil
}
