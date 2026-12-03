package urlstasks

import (
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
)

// Deps supplies the service methods invoked by knowledge URL tasks.
type Deps struct {
	Indexer   Indexer
	Refresher Refresher
}

// Register binds knowledge URL tasks and the periodic refresh sweep to reg.
func Register(reg *tasks.Registry, deps Deps) error {
	if deps.Indexer != nil {
		tasks.Register(reg, &IndexURLHandler{Indexer: deps.Indexer})
	}
	if deps.Refresher != nil {
		tasks.Register(reg, &RefreshDueHandler{Refresher: deps.Refresher})
		if err := tasks.RegisterPeriodic(reg, "@every 1m", RefreshDue{}); err != nil {
			return err
		}
	}
	return nil
}
