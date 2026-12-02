// Package controller holds the simulation operations.
package controller

import (
	"context"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reqctx"
	"github.com/GetStream/Vision-Agents/acceleration/internal/simulation"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// Deps is what the simulation controllers ask for: the core platform layers plus the simulation runner.
// simulations.Deps implements it.
//
// Store and Runner are nil on a deployment that lacks them: routes that require them guard in routes.go with
// humabind.Require.
type Deps interface {
	Identity(ctx context.Context) (reqctx.Identity, error)

	Store() *store.Store
	Runner() *simulation.Runner
}
