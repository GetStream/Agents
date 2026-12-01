package sessions

import (
	"context"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/humabind"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
)

// RequireSessions refuses each request with apierr.ErrNoSessions when manager is nil, since a deployment without an
// LLM router runs no sessions and Deps.Sessions would panic there.
func RequireSessions(manager *session.Manager) humabind.ValidateFunc {
	return func(context.Context, any) error {
		if manager == nil {
			return apierr.ErrNoSessions
		}
		return nil
	}
}
