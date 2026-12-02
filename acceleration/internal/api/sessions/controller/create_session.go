package controller

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/agentconfig"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/callapp"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/endpoint"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/refusal"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reqctx"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/schema"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/sessions/payload"
	"github.com/GetStream/Vision-Agents/acceleration/internal/auth"
	"github.com/GetStream/Vision-Agents/acceleration/internal/phone/outcome"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
	"github.com/GetStream/Vision-Agents/acceleration/internal/streamapp"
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
	if err := c.refuseCall(ctx, identity.AppID, in.Body); err != nil {
		return nil, err
	}

	// A config is read before the session is created rather than inside it, so a caller
	// naming one that is not theirs is told so instead of getting a session that quietly
	// ignored it.
	config, err := c.Deps.ConfigFor(ctx, identity.AppID, in.Body.ConfigId, in.Body.Agent)
	if err != nil {
		return nil, err
	}
	if err := c.refuseFloorControl(ctx, in.Body); err != nil {
		return nil, err
	}

	spec := SpecOf(in.Body, identity.AppID, config)
	KeyDeviceAgent(identity.ServerSide, &spec)
	ctx = ThreadConversation(ctx, c.Deps.Store(), c.Deps.Logger(), identity.AppID, &spec)
	// Who asked comes from the credential rather than from SpecOf, which merges the request
	// with the config and so only ever sees what the caller was willing to say about
	// themselves. Both halves are recorded, because the name is only worth what the kind
	// says it is: this pair is what the session is owned by and what every later request
	// for it is matched against.
	spec.Caller = identity.Caller
	spec.CallerKind = identity.Kind
	spec.NameProject(in.Body.ProjectId, spec.CallerKind)
	created, err := c.Deps.Sessions().Create(ctx, spec)
	if err != nil {
		return nil, c.createFailure(ctx, identity.AppID, err)
	}
	RememberTimezone(ctx, c.Deps.Store(), c.Deps.Logger(), identity.AppID, spec)
	return &payload.CreateSessionOutput{Body: SessionOf(identity.ServerSide, created)}, nil
}

// refuseCall is the failure a new session naming a call is refused with, or nil. The session
// acts in the app the call is pinned to (callapp.PinApp, as the manager resolves it), so the call
// is refused only when another session runs it in a different app.
func (c CreateSession) refuseCall(ctx context.Context, appID string, request payload.CreateSessionRequest) error {
	if request.Call == nil {
		return nil
	}
	if request.Phone != nil {
		return apierr.ErrCallWithPhone
	}
	if !schema.Value(request.StartVoice) {
		return apierr.ErrCallWithoutVoice
	}
	acting, err := callapp.PinApp(ctx, c.Deps.Store(), c.Deps.Stream(), appID, request.Call.Type, request.Call.Id)
	if err != nil {
		return err
	}
	return callapp.RefuseOutside(ctx, c.Deps.Sessions(), c.Deps.Store(), c.Deps.Stream(), appID, request.Call.Type, request.Call.Id, acting)
}

// refuseFloorControl returns the error that refuses a new session for the floor_control or end_of_turn it sent, or nil
// when the request is fine.
func (c CreateSession) refuseFloorControl(ctx context.Context, request payload.CreateSessionRequest) error {
	failure, refused := agentconfig.SessionFloorRefusal(
		ctx, c.Deps.AudioFloor(), c.Deps.Logger(), request.FloorControl, request.EndOfTurn,
	)
	if refused {
		return failure
	}
	return nil
}

// createFailure turns an error from creating a session into the answer createSession gives.
func (c CreateSession) createFailure(ctx context.Context, appID string, err error) error {
	if errors.Is(err, session.ErrSessionExists) {
		return apierr.Conflict(err.Error())
	}
	if errors.Is(err, session.ErrNoAgentCallType) {
		return refusal.ErrNoAgentCallType
	}
	if unanswered, ok := errors.AsType[*session.CallUnansweredError](err); ok {
		return callUnanswered(unanswered.Outcome)
	}
	if errors.Is(err, streamapp.ErrDeploymentAppUnknown) {
		return err
	}
	LogNotConfigured(ctx, c.Deps.Logger(), appID, err)
	// Everything that can go wrong here is the caller's spec, a provider that would not
	// start, or a refusal about money, and each is worth reading rather than a 500 with
	// the detail in a log the caller cannot see.
	answer := refusal.RefusedRequest(refusal.RefusalFor(reqctx.ServerSideFrom(ctx), err))
	logCallerMistake(ctx, c.Deps.Logger(), appID, err, answer)
	return answer
}

// callUnanswered refuses a phone session whose placed call already ended, nobody having
// answered; ended is how.
func callUnanswered(ended outcome.Outcome) apierr.APIError {
	return apierr.APIError{Type: apierr.ErrorTypeConflict, Code: apierr.CodeCallUnanswered,
		Message: "the call ended without an answer: " + string(ended)}
}

// RememberTimezone stores the zone a session was opened in as its user's zone, so what a
// task scheduled later runs at is the hour this user means. The latest explicit zone wins,
// a session that names none says nothing, and an incognito session speaks for nobody. Nor
// does an anonymous caller: the user id it goes by is a claim nobody checked (api.recordUser).
func RememberTimezone(ctx context.Context, st *store.Store, logger *slog.Logger, appID string, spec session.Spec) {
	if st == nil || spec.Timezone == "" || spec.Incognito || reqctx.KindFrom(ctx) == auth.KindAnonymous {
		return
	}
	caller := reqctx.CallerFrom(ctx)
	if caller.UserID == "" {
		return
	}
	kind := store.UserKindAuthenticated
	if reqctx.KindFrom(ctx) == auth.KindGuest {
		kind = store.UserKindGuest
	}
	if err := st.Users.SetTimezone(ctx, appID, caller.UserID, kind, spec.Timezone); err != nil {
		logger.Error("could not store the user's timezone", "user", caller.UserID, "error", err)
	}
}
