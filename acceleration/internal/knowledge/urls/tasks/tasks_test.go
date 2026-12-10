package urlstasks_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/knowledge/urls/tasks"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks/taskstest"
)

type fakeURLs struct {
	indexed []urlstasks.IndexURL
	swept   int
}

func (f *fakeURLs) ProcessIndex(ctx context.Context, task urlstasks.IndexURL) error {
	f.indexed = append(f.indexed, task)
	tasks.RecordResult(ctx, "indexed:"+task.ID)
	return nil
}

func (f *fakeURLs) SweepDue(_ context.Context) error {
	f.swept++
	return nil
}

func TestKnowledgeURLTasksWithAsynctest(t *testing.T) {
	tr := taskstest.New(t)
	fake := &fakeURLs{}
	require.NoError(t, urlstasks.Register(tr.Registry(), urlstasks.Deps{
		Indexer:   fake,
		Refresher: fake,
	}))

	_, err := tasks.Enqueue(context.Background(), tr, urlstasks.IndexURL{
		CustomerID: "cust-1",
		ID:         "page-1",
	}, tasks.WithTaskID("page-1"))
	require.NoError(t, err)

	require.Len(t, fake.indexed, 1)
	recs := taskstest.Recorded[urlstasks.IndexURL](tr)
	require.Len(t, recs, 1)
	assert.Equal(t, "cust-1", recs[0].Args.CustomerID)
	assert.Equal(t, "page-1", recs[0].Args.ID)
	assert.Equal(t, tasks.QueueKnowledge, recs[0].Queue)
	assert.Equal(t, tasks.ScopeGlobal, recs[0].Scope)
	assert.Equal(t, "indexed:page-1", recs[0].Result)

	_, err = tasks.Enqueue(context.Background(), tr, urlstasks.RefreshDue{})
	require.NoError(t, err)
	assert.Equal(t, 1, fake.swept)
	assert.Len(t, tr.Registry().Periodics(tasks.ScopeGlobal), 1)
}
