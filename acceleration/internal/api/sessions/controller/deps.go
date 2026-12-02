// Package controller implements the session operations.
package controller

import (
	"context"
	"log/slog"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reqctx"
	"github.com/GetStream/Vision-Agents/acceleration/internal/audiofloor"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
	"github.com/GetStream/Vision-Agents/acceleration/internal/streamapp"
)

// Deps is what the session controllers ask for: the core platform layers plus session-specific dependencies.
// sessions.Deps implements it.
//
// Sessions and Logger panic when the layer is not wired, so a controller does not check them. Store, Stream and
// AudioFloor are nil on a deployment that lacks them, and the code they are passed to handles that.
type Deps interface {
	Identity(ctx context.Context) (reqctx.Identity, error)
	ConfigFor(ctx context.Context, appID string, configID, name *string) (*store.AgentConfig, error)

	Sessions() *session.Manager
	Store() *store.Store
	Stream() *streamapp.Clients
	AudioFloor() *audiofloor.Client
	Logger() *slog.Logger
}
