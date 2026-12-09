package bridgetasks

import (
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
)

// Deps supplies the handler dependencies for channelbridge tasks.
type Deps struct {
	Sender ReplySender
}

// Register binds channelbridge tasks to reg.
func Register(reg *tasks.Registry, deps Deps) {
	if deps.Sender != nil {
		tasks.Register(reg, &SendReplyHandler{Sender: deps.Sender})
	}
}
