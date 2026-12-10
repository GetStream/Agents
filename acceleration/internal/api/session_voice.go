package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/refusal"
	apirouting "github.com/GetStream/Vision-Agents/acceleration/internal/api/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
	"github.com/GetStream/Vision-Agents/acceleration/internal/socketedge"
	"github.com/danielgtaylor/huma/v2"
)

type sessionVoiceRequest struct {
	ID string `path:"id" doc:"The session, as returned when it was created."`
}

type startSessionVoiceRequest struct {
	ID   string `path:"id" doc:"The session, as returned when it was created."`
	Body *StartSessionVoiceRequest
}

// StartSessionVoiceRequest is what voice is started with.
type StartSessionVoiceRequest struct {
	Call               *SessionCall `json:"call,omitempty" serverside:"true" doc:"An existing Stream call for the agent to join, such as the default call the people are already on. Left out, the agent goes back to the call voice was last on, else joins agent:<session id>, which joining creates. Naming a call other than the one voice is on while it is started is refused with a 409: stop voice first to move. The session has to act in the customer's own Stream app: in a Stream app shared with other customers (deployment tenancy, or app tenancy falling back to the deployment's app) a call is refused with a 403. The call has to be in the Stream app the session acts in, and the router does not ask Stream whether it exists. A phone or socket session takes no call. The call runs on its own type's audio settings: the built-in agent type turns DTX and noise cancellation off so turn detection hears every word, and the default type has DTX on and noise cancellation on. Server-side only: a device sending it is refused with a 403."`
	MaxDurationSeconds *int         `json:"max_duration_seconds,omitempty" minimum:"0" serverside:"true" doc:"Maximum duration of this voice call in seconds before the router ends it automatically. Omitted keeps the session or agent config limit (default 1800 / 30 minutes); 0 means unlimited. Server-side only: a device sending it is refused with a 403."`
}

func (*StartSessionVoiceRequest) TransformSchema(_ huma.Registry, schema *huma.Schema) *huma.Schema {
	schema.Properties["max_duration_seconds"].Format = ""
	return schema
}

type sessionVoiceResponse struct {
	Body Session
}

func (s *Server) registerSessionVoice(route *apirouting.Router) {
	route.Post("/agents/sessions/{id}/voice", apirouting.LegacyHumaController(huma.Operation{
		OperationID: "startSessionVoice",
		Summary:     "Start voice on a session",
		Description: "The agent joins the call named in call, else the one voice was last on, else " +
			"agent:<session id>, which joining creates, with the conversation so far, and returns " +
			"once it is there. What is said on the call and what " +
			"is typed into the session are one conversation, kept in the same Stream Chat channel: " +
			"a typed question is answered aloud. The models are the ones the session was opened " +
			"with, or the defaults, and a native config speaks with its speech-to-speech model.\n\n" +
			"Starting voice on a session that is already on its call changes nothing, and naming " +
			"another call while it is on is refused. A " +
			"conversation in writing that ended is carried on under the same id, as a message to " +
			"it is. Voice on a socket session (/v1/agents/socket) that was stopped is refused: " +
			"the socket was its call, and stopping voice hung it up, so open a new socket.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The agent is on the call"},
			"409": errorResponse("Voice is on another call"),
		},
		Errors:     []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound},
		Extensions: map[string]any{clientAccessibleExtension: true},
	}, s.startSessionVoice))
	route.Delete("/agents/sessions/{id}/voice", apirouting.LegacyHumaController(huma.Operation{
		OperationID: "stopSessionVoice",
		Summary:     "Stop voice on a session",
		Description: "The agent finishes what it is saying, leaves the call and carries the " +
			"conversation on in writing, with everything said on the call. Stopping voice on a " +
			"session held in writing changes nothing. Stopping the session is what ends it.",
		Responses:  map[string]*huma.Response{"200": {Description: "The agent has left the call"}},
		Errors:     []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound},
		Extensions: map[string]any{clientAccessibleExtension: true},
	}, s.stopSessionVoice))
}

// startSessionVoice puts the agent on the session's call.
func (s *Server) startSessionVoice(ctx context.Context, request *startSessionVoiceRequest) (*sessionVoiceResponse, error) {
	var named *SessionCall
	if request.Body != nil {
		named = request.Body.Call
	}
	found, sent, err := s.sessionToAnswer(ctx, request.ID)
	if err != nil {
		return nil, err
	}
	defer sent()
	if edge, ok := found.Spec().Edge.(*socketedge.Edge); ok && edge.Left() {
		return nil, errSocketVoiceEnded
	}
	var call session.Call
	if named != nil {
		if found.Spec().Phone != nil {
			return nil, apierr.ErrCallWithPhone
		}
		if found.Spec().Edge != nil {
			return nil, errSocketCall
		}
		customerID, _ := CustomerFrom(ctx)
		if err := s.refuseCallOutside(ctx, customerID, *named, found.Spec().StreamApp); err != nil {
			return nil, err
		}
		call = session.Call{Type: named.Type, ID: named.Id}
	}
	var startErr error
	if request.Body != nil && request.Body.MaxDurationSeconds != nil {
		startErr = found.StartVoiceWithMaxDuration(ctx, call, time.Duration(*request.Body.MaxDurationSeconds)*time.Second)
	} else {
		startErr = found.StartVoice(ctx, call)
	}
	if startErr != nil {
		if errors.Is(startErr, session.ErrOnAnotherCall) {
			return nil, errVoiceOnAnotherCall
		}
		if errors.Is(startErr, session.ErrVoiceUnavailable) {
			return nil, errVoiceUnavailable
		}
		if errors.Is(startErr, session.ErrNoAgentCallType) {
			return nil, errNoAgentCallType
		}
		if errors.Is(startErr, socketedge.ErrLeft) {
			return nil, errSocketVoiceEnded
		}
		customerID, _ := CustomerFrom(ctx)
		s.logNotConfigured(ctx, customerID, startErr)
		return nil, refusedRequest(startErr)
	}
	return &sessionVoiceResponse{Body: renderSession(ctx, found)}, nil
}

// stopSessionVoice takes the agent off the session's call.
func (s *Server) stopSessionVoice(ctx context.Context, request *sessionVoiceRequest) (*sessionVoiceResponse, error) {
	found, failure := s.session(ctx, request.ID)
	if failure != nil {
		return nil, failure
	}
	// Nothing the caller asked for can be refused here: what fails is opening the agent in
	// writing, whose model is read from the database and opened at its vendor.
	if err := found.StopVoice(ctx); err != nil {
		return nil, err
	}
	return &sessionVoiceResponse{Body: renderSession(ctx, found)}, nil
}

// errVoiceOnAnotherCall refuses naming a call while voice is on a different one.
var errVoiceOnAnotherCall = conflict("voice is on another call: stop voice first to move it")

// errVoiceUnavailable refuses voice on a session that cannot hold a call.
var errVoiceUnavailable = notConfigured("voice", "this session cannot start voice")

var errNoAgentCallType = refusal.ErrNoAgentCallType
