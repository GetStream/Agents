package filestasks_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/knowledge/files/tasks"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks/taskstest"
)

type fakeFiles struct {
	read []filestasks.ReadFile
}

func (f *fakeFiles) ProcessRead(ctx context.Context, task filestasks.ReadFile) error {
	f.read = append(f.read, task)
	tasks.RecordResult(ctx, task.ObjectKey)
	return nil
}

func TestKnowledgeFileTaskWithAsynctest(t *testing.T) {
	tr := taskstest.New(t)
	fake := &fakeFiles{}
	filestasks.Register(tr.Registry(), filestasks.Deps{Reader: fake})

	_, err := tasks.Enqueue(context.Background(), tr, filestasks.ReadFile{
		CustomerID: "cust-1",
		ID:         "doc-1",
		ObjectKey:  "cust-1/abc/manual.pdf",
	}, tasks.WithTaskID("cust-1/abc/manual.pdf"))
	require.NoError(t, err)

	require.Len(t, fake.read, 1)
	recs := taskstest.Recorded[filestasks.ReadFile](tr)
	require.Len(t, recs, 1)
	assert.Equal(t, "doc-1", recs[0].Args.ID)
	assert.Equal(t, tasks.QueueKnowledgeFiles, recs[0].Queue)
	assert.Equal(t, tasks.ScopeShard, recs[0].Scope)
	assert.Equal(t, "cust-1/abc/manual.pdf", recs[0].Result)
}
