// Package controller implements the session operations.
package controller

import (
	"context"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/sessions/payload"
	"github.com/GetStream/Vision-Agents/acceleration/internal/auth"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// Identity is who made a request.
type Identity struct {
	AppID  string
	Caller routing.Caller
	Kind   auth.Kind
}

// Deps is what the session controllers need from the router. When a method returns an error,
// the controller answers the request with it.
//
// It is a migration adapter that detaches the controllers from api.Server, not the pattern for
// new controllers, which take the owning process-wide layers directly.
type Deps interface {
	// Identity returns an error when the request names no customer.
	Identity(ctx context.Context) (Identity, error)
	// Sessions returns an error when this deployment runs no sessions.
	Sessions() (*session.Manager, error)
	RefuseCall(ctx context.Context, appID string, request payload.CreateSessionRequest) error
	RefuseFloorControl(ctx context.Context, request payload.CreateSessionRequest) error
	ConfigFor(ctx context.Context, appID string, configID, name *string) (*store.AgentConfig, error)
	SpecOf(ctx context.Context, request payload.CreateSessionRequest, appID string, config *store.AgentConfig) session.Spec
	ThreadConversation(ctx context.Context, appID string, spec *session.Spec) context.Context
	CreateFailure(ctx context.Context, appID string, err error) error
	RememberTimezone(ctx context.Context, appID string, spec session.Spec)
	SessionOf(ctx context.Context, found *session.Session) payload.Session
}
