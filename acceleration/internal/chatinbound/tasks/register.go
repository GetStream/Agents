package chatinboundtasks

import (
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
)

// Deps supplies the handler dependencies for Stream Chat inbound tasks.
type Deps struct {
	Dispatcher Dispatcher
}

// Register binds Stream Chat inbound tasks to reg.
func Register(reg *tasks.Registry, deps Deps) {
	if deps.Dispatcher != nil {
		tasks.Register(reg, &DispatchMessageHandler{Dispatcher: deps.Dispatcher})
	}
}
