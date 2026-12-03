package api

import (
	"context"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/callapp"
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

// refuseSessionRequest reports the failure a new session's request is refused with before
// anything is made for it. The session socket calls it for its first frame; an HTTP request
// is refused by Huma, from the same Resolve and the same serverside tags, so a request one
// of them refuses the other refuses too, with the same error.
func refuseSessionRequest(ctx context.Context, request CreateSessionRequest) (APIError, bool) {
	if failure, refused := refuseServerSideFields(ctx, &request); refused {
		return failure, true
	}
	var prefix huma.PathBuffer
	prefix.Push("body")
	if problems := request.Problems(ctx, &prefix); len(problems) > 0 {
		return validationRefusal(problems), true
	}
	return APIError{}, false
}

var errCallWithPhone = apierr.ErrCallWithPhone

func (s *Server) refuseCallOutside(ctx context.Context, customerID string, call SessionCall, acting int64) error {
	return callapp.RefuseOutside(ctx, s.sessions, s.store, s.stream, customerID, call.Type, call.Id, acting)
}

// ownApp reports whether app is the customer's own Stream app (streamapp.Own).
func (s *Server) ownApp(customerID string, app int64) bool {
	return s.stream.OwnsApp(customerID, app)
}
