// Package sessions mounts the session operations.
package sessions

import (
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/deps"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/humabind"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/sessions/controller"
)

var _ controller.Deps = deps.Deps{}

// Register mounts the session operations on api.
func Register(api *humabind.API, d deps.Deps) {
	api = api.With(RequireSessions(d.SessionManager))
	humabind.Post(api, "/v1/agents/sessions", controller.CreateSession{Deps: d})
}
