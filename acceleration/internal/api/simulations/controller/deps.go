// Package controller holds the simulation operations.
package controller

import (
	"github.com/GetStream/Vision-Agents/acceleration/internal/async"
	"github.com/GetStream/Vision-Agents/acceleration/internal/simulation"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// Deps are the layers the simulation operations use. A nil one is a deployment without it,
// which the operations answer as not configured.
type Deps struct {
	Store  *store.Store
	Runner *simulation.Runner
	// Tasks is nil on a router without a queue.
	Tasks async.Manager
}
