package omnitasks

import (
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
)

// Deps supplies the handler dependencies for omnichannel tasks.
type Deps struct {
	Closer        Closer
	Cards         CardWriter
	SweepPeriodic bool
}

// Register binds omnichannel tasks and (when SweepPeriodic is true) the periodic
// idle-episode sweep to reg.
func Register(reg *tasks.Registry, deps Deps) {
	if deps.Closer != nil {
		tasks.Register(reg, &SummarizeEpisodeHandler{Closer: deps.Closer})
		tasks.Register(reg, &CloseIdleEpisodesHandler{Closer: deps.Closer})
		if deps.SweepPeriodic {
			_ = tasks.RegisterPeriodic(reg, "@every 1m", CloseIdleEpisodes{})
		}
	}
	if deps.Cards != nil {
		tasks.Register(reg, &WriteCardHandler{Writer: deps.Cards})
	}
}
