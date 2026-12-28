package channelstasks

import (
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
)

// Deps supplies the handler dependencies for channels tasks.
type Deps struct {
	Processor Processor
}

// Register binds channels async task handlers to reg.
func Register(reg *tasks.Registry, deps Deps) {
	if deps.Processor != nil {
		tasks.Register(reg, &AnswerMessageHandler{Processor: deps.Processor})
	}
}
