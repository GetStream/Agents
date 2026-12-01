// Package controller implements the session operations.
package controller

import (
	"log/slog"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/userteams"
	"github.com/GetStream/Vision-Agents/acceleration/internal/audiofloor"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
	"github.com/GetStream/Vision-Agents/acceleration/internal/streamapp"
)

// Deps holds the process-wide layers the session controllers use. Sessions, Store, Stream and AudioFloor are nil in a
// deployment that lacks them.
type Deps struct {
	Sessions   *session.Manager
	Store      *store.Store
	Stream     *streamapp.Clients
	AudioFloor *audiofloor.Client
	UserTeams  *userteams.Resolver
	Logger     *slog.Logger
}
