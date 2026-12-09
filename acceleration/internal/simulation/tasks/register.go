package simtasks

import (
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
)

// Deps supplies the handler dependencies for simulation tasks.
type Deps struct {
	Executor Executor
}

// Register binds simulation tasks to reg.
func Register(reg *tasks.Registry, deps Deps) {
	if deps.Executor != nil {
		tasks.Register(reg, &RunSimulationHandler{Executor: deps.Executor})
	}
}
