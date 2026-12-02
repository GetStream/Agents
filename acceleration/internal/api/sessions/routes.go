// Package sessions mounts the session operations.
package sessions

import (
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/deps"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/humabind"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/sessions/controller"
)

// Register mounts the session operations on api.
func Register(api *humabind.API, d deps.Container) {
	api = api.With(humabind.Require(d.SessionManager != nil, apierr.ErrNoSessions))
	humabind.Post(api, "/v1/agents/sessions", controller.CreateSession{Deps: d})
}
