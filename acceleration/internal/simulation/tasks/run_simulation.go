// Package simtasks defines typed async tasks for agent simulations.
package simtasks

import (
	"context"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
)

const (
	// TypeRunSimulation executes a simulation run across its scenarios on the simulations queue.
	TypeRunSimulation tasks.TaskType = "simulation:run_simulation"

	runSimulationTimeout = 30 * time.Minute
	runSimulationRetries = 0
)

// RunSimulation executes a persisted simulation run.
type RunSimulation struct {
	CustomerID string `json:"customer_id"`
	RunID      string `json:"run_id"`
}

func (RunSimulation) TaskType() tasks.TaskType { return TypeRunSimulation }
func (RunSimulation) Queue() tasks.Queue       { return tasks.QueueSimulations }
func (RunSimulation) Scope() tasks.Scope       { return tasks.ScopeShard }
func (RunSimulation) TaskOptions() []tasks.Option {
	return []tasks.Option{
		tasks.WithTimeout(runSimulationTimeout),
		tasks.WithMaxRetry(runSimulationRetries),
	}
}

// Executor runs a single queued simulation run.
type Executor interface {
	ExecuteAsyncRun(ctx context.Context, customerID, runID string) error
}

// RunSimulationHandler adapts Executor to async.Handler[RunSimulation].
type RunSimulationHandler struct {
	Executor Executor
}

func (h *RunSimulationHandler) Handle(ctx context.Context, task RunSimulation) error {
	return h.Executor.ExecuteAsyncRun(ctx, task.CustomerID, task.RunID)
}
