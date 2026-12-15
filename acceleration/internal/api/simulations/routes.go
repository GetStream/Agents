// Package simulations mounts the simulation operations.
package simulations

import (
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/humabind"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/simulations/controller"
)

// Register mounts the simulation operations on route (under /v1/agents).
func Register(route *routing.Router, d Deps) {
	store := route.With(humabind.Require(d.Store() != nil, controller.ErrNoSimulations))
	run := store.With(humabind.Require(d.Runner() != nil, controller.ErrCannotRunSimulations))

	store.Prefix("/simulations").Group(func(route *routing.Router) {
		route.Get("/", controller.ListSimulations{Deps: d})
		route.Post("/", controller.CreateSimulation{Deps: d})
		route.Get("/{id}", controller.GetSimulation{Deps: d})
		route.Put("/{id}", controller.UpdateSimulation{Deps: d})
		route.Delete("/{id}", controller.DeleteSimulation{Deps: d})
	})
	store.Prefix("/simulation-runs").Group(func(route *routing.Router) {
		route.Get("/", controller.ListSimulationRuns{Deps: d})
		route.Get("/{id}", controller.GetSimulationRun{Deps: d})
	})

	run.Post("/simulations/{id}/run", controller.RunSimulation{Deps: d})
	run.Post("/simulation-runs/{id}/cancel", controller.CancelSimulationRun{Deps: d})
}
