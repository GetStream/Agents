// Package guests mounts the guest operations.
package guests

import (
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/guests/controller"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/humabind"
)

// Register mounts the guest operations on api.
func Register(api *humabind.API, deps controller.Deps) {
	humabind.Post(api, "/v1/agents/guests", controller.CreateGuest{Deps: deps})
	humabind.Post(api, "/v1/agents/guests/claim", controller.ClaimGuest{Deps: deps})
}
