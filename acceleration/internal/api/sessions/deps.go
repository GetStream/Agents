package sessions

import (
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/deps"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/sessions/controller"
)

// Deps is what the session feature asks the platform for: the union of what its controllers read. deps.Container
// implements it.
type Deps interface {
	controller.Deps
}

var _ Deps = deps.Container{}
