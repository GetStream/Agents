// Package controller holds the simulation operations.
package controller

import (
	"context"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reqctx"
	"github.com/GetStream/Vision-Agents/acceleration/internal/async"
	"github.com/GetStream/Vision-Agents/acceleration/internal/simulation"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// Deps is what the simulation controllers ask for: the core platform layers plus the simulation runner.
// simulations.Deps implements it.
//
// Store, Runner and Tasks are nil on a deployment that lacks them: routes that require Store or Runner guard them in
// routes.go with humabind.Require, and Tasks may be nil when the runner runs in-process.
type Deps interface {
	Identity(ctx context.Context) (reqctx.Identity, error)

	Store() *store.Store
	Runner() *simulation.Runner
	Tasks() async.Manager
}
