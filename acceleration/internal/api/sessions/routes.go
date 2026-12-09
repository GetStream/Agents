// Package sessions mounts the session operations.
package sessions

import (
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/humabind"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/sessions/controller"
)

// Register mounts the session operations on route (under /v1/agents).
func Register(route *routing.Router, d Deps) {
	sessions := route.Prefix("/sessions").With(humabind.Require(d.Sessions() != nil, apierr.ErrNoSessions))
	sessions.Post("/", controller.CreateSession{Deps: d})
}
