// Package controller holds the simulation operations.
package controller

import (
	"github.com/GetStream/Vision-Agents/acceleration/internal/simulation"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// Deps are the layers the simulation operations use. A nil one is a deployment without it,
// which the operations answer as not configured.
type Deps struct {
	Store *store.Store
	// Runner starts a run and queues its conversations as background tasks; a controller
	// never reaches the task dispatcher itself.
	Runner *simulation.Runner
}
