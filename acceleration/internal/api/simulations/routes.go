// Package simulations mounts the simulation operations.
package simulations

import (
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/humabind"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/simulations/controller"
)

// Register mounts the simulation operations on api.
func Register(api *humabind.API, d Deps) {
	storeAPI := api.With(humabind.Require(d.Database != nil, controller.ErrNoSimulations))
	runAPI := storeAPI.With(humabind.Require(d.SimulationRunner != nil, controller.ErrCannotRunSimulations))

	humabind.Get(storeAPI, "/v1/agents/simulations", controller.ListSimulations{Deps: d})
	humabind.Post(storeAPI, "/v1/agents/simulations", controller.CreateSimulation{Deps: d})
	humabind.Get(storeAPI, "/v1/agents/simulations/{id}", controller.GetSimulation{Deps: d})
	humabind.Put(storeAPI, "/v1/agents/simulations/{id}", controller.UpdateSimulation{Deps: d})
	humabind.Delete(storeAPI, "/v1/agents/simulations/{id}", controller.DeleteSimulation{Deps: d})
	humabind.Get(storeAPI, "/v1/agents/simulation-runs", controller.ListSimulationRuns{Deps: d})
	humabind.Get(storeAPI, "/v1/agents/simulation-runs/{id}", controller.GetSimulationRun{Deps: d})

	humabind.Post(runAPI, "/v1/agents/simulations/{id}/run", controller.RunSimulation{Deps: d})
	humabind.Post(runAPI, "/v1/agents/simulation-runs/{id}/cancel", controller.CancelSimulationRun{Deps: d})
}
