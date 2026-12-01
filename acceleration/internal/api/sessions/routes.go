// Package sessions mounts the session operations.
package sessions

import (
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/humabind"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/sessions/controller"
)

// Deps holds the layers the session operations use.
type Deps = controller.Deps

// Register mounts the session operations on api.
func Register(api *humabind.API, deps Deps) {
	humabind.Post(api, "/v1/agents/sessions", controller.CreateSession{Deps: deps})
}
