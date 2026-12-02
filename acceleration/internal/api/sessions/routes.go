// Package sessions mounts the session operations.
package sessions

import (
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/humabind"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/sessions/controller"
)

// Register mounts the session operations on api.
func Register(api *humabind.API, deps controller.Deps) {
	humabind.Post(api, "/v1/agents/sessions", controller.CreateSession{Deps: deps})
	humabind.Get(api, "/v1/agents/sessions/{id}", controller.GetSession{Deps: deps})
	humabind.Delete(api, "/v1/agents/sessions/{id}", controller.DeleteSession{Deps: deps})
}
