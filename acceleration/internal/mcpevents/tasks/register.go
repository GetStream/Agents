package mcptasks

import (
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
)

// Deps supplies the handler dependencies for MCP event tasks.
type Deps struct {
	Runner Runner
}

// Register binds MCP event tasks and the periodic subscription reconciliation sweep to reg.
func Register(reg *tasks.Registry, deps Deps) {
	if deps.Runner != nil {
		tasks.Register(reg, &HandleEventHandler{Runner: deps.Runner})
		tasks.Register(reg, &ReconcileSubscriptionsHandler{Runner: deps.Runner})
		tasks.RegisterPeriodic(reg, "@every 1m", ReconcileSubscriptions{})
	}
}
