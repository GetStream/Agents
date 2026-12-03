package lntasks

import (
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
)

// Deps supplies the handler dependencies for limitnotice tasks.
type Deps struct {
	Sender  Sender
	Checker AnomalyChecker
}

// Register binds limitnotice tasks and periodic schedules to reg.
func Register(reg *tasks.Registry, deps Deps) {
	if deps.Sender != nil {
		tasks.Register(reg, &PostNoticeHandler{Sender: deps.Sender})
		tasks.Register(reg, &SweepNoticesHandler{Sender: deps.Sender})
		tasks.RegisterPeriodic(reg, "@every 1m", SweepNotices{})
	}
	if deps.Checker != nil {
		tasks.Register(reg, &CheckAnomaliesHandler{Checker: deps.Checker})
		tasks.RegisterPeriodic(reg, "@every 15m", CheckAnomalies{})
	}
}
