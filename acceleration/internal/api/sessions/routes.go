// Package sessions mounts the session operations.
package sessions

import (
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/humabind"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/sessions/controller"
)

// Register mounts the session operations on api.
func Register(api *humabind.API, d Deps) {
	humabind.Post(api.With(humabind.Require(d.Sessions() != nil, apierr.ErrNoSessions)),
		"/v1/agents/sessions", controller.CreateSession{Deps: d})
}
