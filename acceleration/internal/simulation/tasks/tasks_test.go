package simtasks_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/simulation/tasks"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks/taskstest"
)

type fakeExecutor struct {
	runs []string
}

func (f *fakeExecutor) ExecuteAsyncRun(_ context.Context, customerID, runID string) error {
	f.runs = append(f.runs, customerID+":"+runID)
	return nil
}

func TestSimulationTasksWithAsynctest(t *testing.T) {
	tr := taskstest.New(t)
	fake := &fakeExecutor{}
	simtasks.Register(tr.Registry(), simtasks.Deps{Executor: fake})

	_, err := tasks.Enqueue(context.Background(), tr, simtasks.RunSimulation{
		CustomerID: "cust-1",
		RunID:      "run-42",
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"cust-1:run-42"}, fake.runs)

	recs := taskstest.Recorded[simtasks.RunSimulation](tr)
	require.Len(t, recs, 1)
	assert.Equal(t, tasks.QueueSimulations, recs[0].Queue)
	assert.Equal(t, tasks.ScopeShard, recs[0].Scope)
}
