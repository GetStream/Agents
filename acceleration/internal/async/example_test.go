package async_test

import (
	"context"

	"github.com/GetStream/Vision-Agents/acceleration/internal/async"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// StopSimulationRun asks a run to stop. The task carries only ids: what it needs to do the
// work is its handler's, given once at startup.
type StopSimulationRun struct {
	CustomerID string `json:"customer_id"`
	RunID      string `json:"run_id"`
}

func (StopSimulationRun) TaskType() string   { return "example:stop_simulation_run" }
func (StopSimulationRun) Queue() async.Queue { return async.QueueMaintenance }
func (StopSimulationRun) Scope() async.Scope { return async.ScopeGlobal }

// Deps are the task's own dependencies. The code that publishes the task never sees them.
type Deps struct {
	Store *store.Store
}

type stopSimulationRun struct {
	store *store.Store
}

func (h stopSimulationRun) Handle(ctx context.Context, t StopSimulationRun) error {
	return h.store.SimulationRuns.Stop(ctx, t.CustomerID, t.RunID)
}

// Register is what cmd/router's registerAsyncTasks calls, with the deps it built.
func Register(reg *async.Registry, deps Deps) {
	async.Register(reg, stopSimulationRun{store: deps.Store})
}

// The handler gets the store at startup. The controller or service that publishes the task
// holds only an async.Manager.
func Example() {
	ctx := context.Background()
	var (
		db         *store.Store     // cmd/router's pgStore
		dispatcher async.Dispatcher // cmd/router's asyncRuntime.Dispatcher()
	)

	Register(async.NewRegistry(), Deps{Store: db})

	tasks := async.NewManager(dispatcher)
	if tasks == nil {
		return
	}
	_, _ = tasks.Publish(ctx, StopSimulationRun{CustomerID: "customer", RunID: "run"})
}
