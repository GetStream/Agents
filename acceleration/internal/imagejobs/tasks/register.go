package imgtasks

import (
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
)

// Deps supplies the handler dependencies for imagejobs tasks.
type Deps struct {
	Processor Processor
}

// Register binds imagejobs tasks and periodic recovery sweep to reg.
func Register(reg *tasks.Registry, deps Deps) {
	if deps.Processor != nil {
		tasks.Register(reg, &DrawImageHandler{Processor: deps.Processor})
		tasks.Register(reg, &PostImageHandler{Processor: deps.Processor})
		tasks.Register(reg, &ProcessDueHandler{Processor: deps.Processor})
		tasks.RegisterPeriodic(reg, "@every 1m", ProcessDue{})
	}
}
