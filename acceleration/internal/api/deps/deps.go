// Package deps holds what one process runs on and answers the questions more than one resource's controllers ask.
package deps

import (
	"context"
	"log/slog"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/agentconfig"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reqctx"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/userteams"
	"github.com/GetStream/Vision-Agents/acceleration/internal/auth"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
	"github.com/GetStream/Vision-Agents/acceleration/internal/streamapp"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
)

// Options wires the core process-wide layers into a Container.
type Options struct {
	Sessions   *session.Manager
	Store      *store.Store
	Stream     *streamapp.Clients
	UserTeams  *userteams.Resolver
	Tasks      tasks.Manager
	Logger     *slog.Logger
	Auth       auth.Authenticator
	ManageAuth auth.ManageAuthenticator
	AuthMode   auth.Mode
}

// Container is what one process runs on. Fields are unexported so callers always go through the getters and facades.
//
// A layer may be nil when Container is built, because openapi.yaml is rendered from a server that has none of them.
type Container struct {
	sessions   *session.Manager
	store      *store.Store
	stream     *streamapp.Clients
	userTeams  *userteams.Resolver
	tasks      tasks.Manager
	logger     *slog.Logger
	auth       auth.Authenticator
	manageAuth auth.ManageAuthenticator
	authMode   auth.Mode
}

// New builds a Container from the wired process layers.
func New(opts Options) Container {
	return Container{
		sessions:   opts.Sessions,
		store:      opts.Store,
		stream:     opts.Stream,
		userTeams:  opts.UserTeams,
		tasks:      opts.Tasks,
		logger:     opts.Logger,
		auth:       opts.Auth,
		manageAuth: opts.ManageAuth,
		authMode:   opts.AuthMode,
	}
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
	return agentconfig.Resolve(ctx, c.store, c.userTeams, appID, configID, name)
}

// Sessions is the session manager, or nil on a deployment that runs no sessions.
func (c Container) Sessions() *session.Manager {
	return c.sessions
}

// Store is the database, or nil on a deployment that has none.
func (c Container) Store() *store.Store {
	return c.store
}

// Stream is the Stream clients, or nil on a deployment that has none.
func (c Container) Stream() *streamapp.Clients {
	return c.stream
}

// Tasks is the background task manager, or nil on a deployment that has no queue.
func (c Container) Tasks() tasks.Manager {
	return c.tasks
}

// Logger is the process's logger, or slog.Default() when none was wired, as NewServer does.
func (c Container) Logger() *slog.Logger {
	if c.logger == nil {
		return slog.Default()
	}
	return c.logger
}

// Auth is the Router API authenticator built from config, or nil when none was wired.
func (c Container) Auth() auth.Authenticator {
	return c.auth
}

// ManageAuth is the Management API authenticator built from config, or nil when management is off.
func (c Container) ManageAuth() auth.ManageAuthenticator {
	return c.manageAuth
}

// AuthMode is the active Router API authentication mode (api_key, proxy, or noauth).
func (c Container) AuthMode() auth.Mode {
	return c.authMode
}
