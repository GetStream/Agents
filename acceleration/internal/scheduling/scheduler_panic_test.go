package scheduling

import (
	"bytes"
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// Unrecovered, the panic would end the test binary as it ends the router. The store is
// unreachable, so the failed run is only tried, which its log line shows: SchedulerSuite
// checks what it records.
func TestAPanicInARunIsLoggedUnderItsTaskAndDoesNotEndTheProcess(t *testing.T) {
	broken, err := store.Open("postgres://nobody@127.0.0.1:1/unused?sslmode=disable")
	require.NoError(t, err)
	t.Cleanup(func() { _ = broken.Close() })
	var logged bytes.Buffer
	scheduler := NewScheduler(broken, func(context.Context, store.ClaimedScheduledTask) (string, string, error) {
		panic("a delivery that could not go on")
	}, slog.New(slog.NewJSONHandler(&logged, nil)))
	scheduler.SetFinishRetries(nil)
	t.Cleanup(scheduler.Close)
	due := time.Now().UTC().Truncate(time.Second)

	scheduler.run(t.Context(), store.ClaimedScheduledTask{
		Task: store.ScheduledTask{ID: "task-1", CustomerID: "customer-1", StartLocal: due, Timezone: "UTC", NextRunAt: &due},
		Run:  store.ScheduledTaskRun{ID: "run-1", ScheduledFor: due},
	})

	require.Contains(t, logged.String(), `"msg":"a scheduled task's run panicked"`)
	require.Contains(t, logged.String(), `"task":"task-1"`)
	require.Contains(t, logged.String(), `"panic":"a delivery that could not go on"`)
	require.Contains(t, logged.String(), `"msg":"could not record a scheduled task run"`, "the run was not recorded failed")
}
