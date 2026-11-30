// Package sessions mounts the session operations.
package sessions

import (
	"github.com/danielgtaylor/huma/v2"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/humabind"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/sessions/controller"
)

// Register mounts the session operations on api.
func Register(api huma.API, validators []humabind.ValidatorFor, deps controller.Deps) {
	bind := humabind.API{API: api, Validators: validators}

	humabind.Post(bind, "/v1/agents/sessions", controller.CreateSession{Deps: deps})
}
