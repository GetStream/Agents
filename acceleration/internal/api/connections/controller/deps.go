// Package controller holds the connection operations, and how a connection is reached and shown.
package controller

import (
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// Deps is what the connection controllers use, and deps.Container implements it. Store is nil
// without a database, so routes.go refuses those requests before a handler runs.
type Deps interface {
	Store() *store.Store
}
