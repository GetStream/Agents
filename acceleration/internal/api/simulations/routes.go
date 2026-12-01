// Package simulations mounts the simulation operations that are controllers.
package simulations

import (
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/humabind"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/simulations/controller"
)

// Register mounts the simulation operations on api.
func Register(api *humabind.API, deps controller.Deps) {
	humabind.Post(api, "/v1/agents/simulations/{id}/run", controller.RunSimulation{Deps: deps})
}
