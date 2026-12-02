// Package deps holds what one process runs on and answers the questions more than one resource's controllers ask.
package deps

import (
	"context"
	"log/slog"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/agentconfig"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reqctx"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/userteams"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
	"github.com/GetStream/Vision-Agents/acceleration/internal/streamapp"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
)

// Container is what one process runs on. The fields have longer names than the getters, since a Go type cannot have a
// field and a method with the same name.
//
// A field may be nil when Container is built, because openapi.yaml is rendered from a server that has none of them.
type Container struct {
	SessionManager *session.Manager
	Database       *store.Store
	StreamClients  *streamapp.Clients
	UserTeams      *userteams.Resolver
	TaskManager    tasks.Manager
	Log            *slog.Logger
}

// Identity is who made the request. It fails with apierr.ErrMissingCustomer when the request has no customer.
func (c Container) Identity(ctx context.Context) (reqctx.Identity, error) {
	identity := reqctx.IdentityFrom(ctx)
	if identity == nil {
		return reqctx.Identity{}, apierr.ErrMissingCustomer
	}
	return *identity, nil
}

// ConfigFor returns the agent config the request names by id or by name, or nil when it names none.
func (c Container) ConfigFor(ctx context.Context, appID string, configID, name *string) (*store.AgentConfig, error) {
	return agentconfig.Resolve(ctx, c.Database, c.UserTeams, appID, configID, name)
}

// Sessions is the session manager, or nil on a deployment that runs no sessions.
func (c Container) Sessions() *session.Manager {
	return c.SessionManager
}

// Store is the database, or nil on a deployment that has none.
func (c Container) Store() *store.Store {
	return c.Database
}

// Stream is the Stream clients, or nil on a deployment that has none.
func (c Container) Stream() *streamapp.Clients {
	return c.StreamClients
}

// Tasks is the background task manager, or nil on a deployment that has no queue.
func (c Container) Tasks() tasks.Manager {
	return c.TaskManager
}

// Logger is the process's logger. It panics when there is none.
func (c Container) Logger() *slog.Logger {
	if c.Log == nil {
		panic("deps: the logger is not wired: set Container.Log")
	}
	return c.Log
}
