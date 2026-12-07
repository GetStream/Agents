package filestasks

import (
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
)

// Deps supplies the service methods invoked by knowledge file tasks.
type Deps struct {
	Reader FileReader
}

// Register binds knowledge file tasks to reg.
func Register(reg *tasks.Registry, deps Deps) {
	if deps.Reader != nil {
		tasks.Register(reg, &ReadFileHandler{Reader: deps.Reader})
	}
}
