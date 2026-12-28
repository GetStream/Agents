package eftasks

import (
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
)

// Deps supplies the handler dependencies for eventforward tasks.
type Deps struct {
	Processor Processor
}

// Register binds eventforward tasks and periodic due-delivery sweep to reg.
func Register(reg *tasks.Registry, deps Deps) {
	if deps.Processor != nil {
		tasks.Register(reg, &DeliverDueHandler{Processor: deps.Processor})
		tasks.RegisterPeriodic(reg, "@every 1m", DeliverDue{})
	}
}
