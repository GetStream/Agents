package simulations

import (
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/deps"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/simulations/controller"
	"github.com/GetStream/Vision-Agents/acceleration/internal/simulation"
)

// Deps holds what the simulation feature runs on: the core process container plus the simulation runner.
type Deps struct {
	deps.Container
	runner *simulation.Runner
}

// NewDeps builds the simulation feature's Deps. runner may be nil.
func NewDeps(container deps.Container, runner *simulation.Runner) Deps {
	return Deps{Container: container, runner: runner}
}

// Runner is the simulation runner, or nil on a deployment that has no sessions or model routing.
func (d Deps) Runner() *simulation.Runner {
	return d.runner
}

var _ controller.Deps = Deps{}
