package api

import (
	"context"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/callapp"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/serverside"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/sessions/controller"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
	"github.com/danielgtaylor/huma/v2"
)

// These steps of creating a session are in package controller, so that a controller can call them. The two methods
// below call them with the server's own store and logger, so the callers in this package do not pass those.

func (s *Server) logNotConfigured(ctx context.Context, customerID string, err error) {
	controller.LogNotConfigured(ctx, s.logger, customerID, err)
}

func (s *Server) rememberTimezone(ctx context.Context, customerID string, spec session.Spec) {
	controller.RememberTimezone(ctx, s.store, s.logger, customerID, spec)
}

// keyDeviceAgent gives an end user's device's voice session an agent id nobody chose.
func keyDeviceAgent(ctx context.Context, spec *session.Spec) {
	controller.KeyDeviceAgent(ServerSideFrom(ctx), spec)
}

// refuseSessionRequest refuses the session socket's first frame as POST /v1/agents/sessions
// refuses its body, in the same order: the fields (Check), then the fields only a backend may
// send, then who the caller may name (RefuseCaller). The socket takes no call, so it passes no
// rules for one, and openSocketSession refuses any call itself with errSocketCall.
func refuseSessionRequest(ctx context.Context, request CreateSessionRequest) (APIError, bool) {
	var prefix huma.PathBuffer
	prefix.Push("body")
	if problems := request.Check(ctx, &prefix); len(problems) > 0 {
		return validationRefusal(problems), true
	}
	if failure, refused := serverside.Refuse(ctx, &request); refused {
		return failure, true
	}
	return request.RefuseCaller(ctx)
}

func (s *Server) refuseCallOutside(ctx context.Context, customerID string, call SessionCall, acting int64) error {
	return callapp.RefuseOutside(ctx, s.sessions, s.store, s.stream, customerID, call.Type, call.Id, acting)
}

// ownApp reports whether app is the customer's own Stream app (streamapp.Own).
func (s *Server) ownApp(customerID string, app int64) bool {
	return s.stream.OwnsApp(customerID, app)
}
