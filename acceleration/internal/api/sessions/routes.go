// Package sessions mounts the session operations.
package sessions

import (
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/deps"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/humabind"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/sessions/controller"
)

// Register mounts the session operations on api.
func Register(api *humabind.API, layers deps.Layers) {
	api = api.With(RequireSessions(layers.SessionManager))
	humabind.Post(api, "/v1/agents/sessions", controller.CreateSession{Deps: layers})
}
