package api

import (
	"context"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/sessions/controller"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// sessionDeps gives the session controllers what they need from the Server.
type sessionDeps struct {
	server *Server
}

var _ controller.Deps = sessionDeps{}

func (d sessionDeps) Identity(ctx context.Context) (controller.Identity, error) {
	customerID, ok := CustomerFrom(ctx)
	if !ok {
		return controller.Identity{}, errMissingCustomer
	}
	return controller.Identity{AppID: customerID, Caller: CallerFrom(ctx), Kind: KindFrom(ctx)}, nil
}

func (d sessionDeps) Sessions() (*session.Manager, error) {
	if d.server.sessions == nil {
		return nil, errNoSessions
	}
	return d.server.sessions, nil
}

func (d sessionDeps) RefuseSession(ctx context.Context, appID string, request CreateSessionRequest) error {
	if failure, refused := refuseSessionRequest(ctx, request); refused {
		return failure
	}
	return d.server.refuseCall(ctx, appID, request)
}

func (d sessionDeps) RefuseFloorControl(ctx context.Context, request CreateSessionRequest) error {
	if failure, refused := d.server.sessionFloorRefusal(ctx, request); refused {
		return failure
	}
	return nil
}

func (d sessionDeps) ConfigFor(ctx context.Context, appID string, configID, name *string) (*store.AgentConfig, error) {
	return d.server.configFor(ctx, appID, configID, name)
}

func (d sessionDeps) SpecOf(ctx context.Context, request CreateSessionRequest, appID string, config *store.AgentConfig) session.Spec {
	spec := specOf(request, appID, config)
	keyDeviceAgent(ctx, &spec)
	return spec
}

func (d sessionDeps) ThreadConversation(ctx context.Context, appID string, spec *session.Spec) context.Context {
	return d.server.threadConversation(ctx, appID, spec)
}

func (d sessionDeps) CreateFailure(ctx context.Context, appID string, err error) error {
	return d.server.createSessionFailure(ctx, appID, err)
}

func (d sessionDeps) RememberTimezone(ctx context.Context, appID string, spec session.Spec) {
	d.server.rememberTimezone(ctx, appID, spec)
}

func (d sessionDeps) SessionOf(ctx context.Context, found *session.Session) Session {
	return sessionOf(ctx, found)
}
