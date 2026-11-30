package tasks

import (
	"github.com/GetStream/Vision-Agents/acceleration/internal/async"
)

// Deps supplies the handler dependencies for omnichannel tasks.
type Deps struct {
	Closer        Closer
	Cards         CardWriter
	SweepPeriodic bool
}

// Register binds omnichannel tasks and (when SweepPeriodic is true) the periodic
// idle-episode sweep to reg.
func Register(reg *async.Registry, deps Deps) {
	if deps.Closer != nil {
		async.Register(reg, &SummarizeEpisodeHandler{Closer: deps.Closer})
		async.Register(reg, &CloseIdleEpisodesHandler{Closer: deps.Closer})
		if deps.SweepPeriodic {
			_ = async.RegisterPeriodic(reg, "@every 1m", CloseIdleEpisodes{})
		}
	}
	if deps.Cards != nil {
		async.Register(reg, &WriteCardHandler{Writer: deps.Cards})
	}
}
