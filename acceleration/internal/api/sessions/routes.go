// Package sessions mounts the session operations.
package sessions

import (
	"context"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/humabind"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/sessions/controller"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/sessions/payload"
)

// Register mounts the session operations on api.
func Register(api *humabind.API, d Deps) {
	// refuseSessionCaller runs before the check for sessions, as it did when it was part of
	// Resolve: a device is refused for what it asked whatever the deployment runs.
	humabind.Post(api.With(refuseSessionCaller, humabind.Require(d.Sessions() != nil, apierr.ErrNoSessions)),
		"/v1/agents/sessions", controller.CreateSession{Deps: d})
}

// refuseSessionCaller is CreateSessionRequest.RefuseCaller as a validator. It runs after the
// API's own validators, so a device that sent a field only a backend may send is told that first.
func refuseSessionCaller(ctx context.Context, input any) error {
	if failure, refused := input.(*payload.CreateSessionInput).Body.RefuseCaller(ctx); refused {
		return failure
	}
	return nil
}
