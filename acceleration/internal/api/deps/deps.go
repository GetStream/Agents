// Package deps holds the layers of one process and answers the questions more than one resource's controllers ask.
package deps

import (
	"context"
	"log/slog"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/agentconfig"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reqctx"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/userteams"
	"github.com/GetStream/Vision-Agents/acceleration/internal/audiofloor"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
	"github.com/GetStream/Vision-Agents/acceleration/internal/streamapp"
)

// Layers is what one process runs on. The fields have longer names than the getters, since a Go type cannot have a
// field and a method with the same name.
//
// A layer may be missing when Layers is built, because openapi.yaml is rendered from a server that has none of them.
type Layers struct {
	SessionManager   *session.Manager
	Database         *store.Store
	StreamClients    *streamapp.Clients
	AudioFloorClient *audiofloor.Client
	UserTeams        *userteams.Resolver
	Log              *slog.Logger
}

// Identity is who made the request. It fails with apierr.ErrMissingCustomer when the request has no customer.
func (l Layers) Identity(ctx context.Context) (reqctx.Identity, error) {
	identity := reqctx.IdentityFrom(ctx)
	if identity == nil {
		return reqctx.Identity{}, apierr.ErrMissingCustomer
	}
	return *identity, nil
}

// ConfigFor finds the agent config the request names by id or by name, and nil when it names none.
func (l Layers) ConfigFor(ctx context.Context, appID string, configID, name *string) (*store.AgentConfig, error) {
	return agentconfig.Resolve(ctx, l.Database, l.UserTeams, appID, configID, name)
}

// Sessions is the session manager. It panics when there is none, so a resource that uses it is registered with
// sessions.RequireSessions.
func (l Layers) Sessions() *session.Manager {
	if l.SessionManager == nil {
		panic("deps: the session manager is not wired: set Layers.SessionManager")
	}
	return l.SessionManager
}

// Store is the database, or nil on a deployment that has none.
func (l Layers) Store() *store.Store {
	return l.Database
}

// Stream is the Stream clients, or nil on a deployment that has none.
func (l Layers) Stream() *streamapp.Clients {
	return l.StreamClients
}

// AudioFloor is the chorus-asr client, or nil on a deployment that has no chorus-asr server.
func (l Layers) AudioFloor() *audiofloor.Client {
	return l.AudioFloorClient
}

// Logger is the process's logger. It panics when there is none.
func (l Layers) Logger() *slog.Logger {
	if l.Log == nil {
		panic("deps: the logger is not wired: set Layers.Log")
	}
	return l.Log
}
