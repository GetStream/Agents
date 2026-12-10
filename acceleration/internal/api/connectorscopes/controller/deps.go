// Package controller holds the scope subset operations.
package controller

import (
	"context"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reqctx"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// Deps is what the scope subset controllers ask for. deps.Container implements it. Store is
// nil on a deployment without a database, which routes.go refuses before a handler runs.
type Deps interface {
	Identity(ctx context.Context) (reqctx.Identity, error)

	Store() *store.Store
}
