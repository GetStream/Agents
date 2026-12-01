// Package simulations mounts the simulation operations.
package simulations

import (
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/humabind"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/simulations/controller"
)

// Register mounts the simulation operations on api.
func Register(api *humabind.API, deps controller.Deps) {
	humabind.Get(api, "/v1/agents/simulations", controller.ListSimulations{Deps: deps})
	humabind.Post(api, "/v1/agents/simulations", controller.CreateSimulation{Deps: deps})
	humabind.Get(api, "/v1/agents/simulations/{id}", controller.GetSimulation{Deps: deps})
	humabind.Put(api, "/v1/agents/simulations/{id}", controller.UpdateSimulation{Deps: deps})
	humabind.Delete(api, "/v1/agents/simulations/{id}", controller.DeleteSimulation{Deps: deps})
	humabind.Post(api, "/v1/agents/simulations/{id}/run", controller.RunSimulation{Deps: deps})
	humabind.Get(api, "/v1/agents/simulation-runs", controller.ListSimulationRuns{Deps: deps})
	humabind.Get(api, "/v1/agents/simulation-runs/{id}", controller.GetSimulationRun{Deps: deps})
	humabind.Post(api, "/v1/agents/simulation-runs/{id}/cancel", controller.CancelSimulationRun{Deps: deps})
}
