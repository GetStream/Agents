package tasks_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/async"
	"github.com/GetStream/Vision-Agents/acceleration/internal/async/asynctest"
	mainttasks "github.com/GetStream/Vision-Agents/acceleration/internal/maintenance/tasks"
)

func TestMaintenanceTasksScopesAndSchedules(t *testing.T) {
	tr := asynctest.New(t)
	var ran []string
	record := func(name string) func(context.Context) error {
		return func(context.Context) error {
			ran = append(ran, name)
			return nil
		}
	}

	mainttasks.Register(tr.Registry(), mainttasks.Deps{
		PruneDataChanges:       record("prune_data"),
		PruneScheduledTasks:    record("prune_sched"),
		RedactToolOutput:       record("redact"),
		SweepPhone:             record("phone"),
		SweepPhoneOrders:       record("phone_orders"),
		SweepCallLegs:          record("legs"),
		HealOpenLegs:           record("heal"),
		PollDLC:                record("dlc"),
		SweepDaytona:           record("daytona"),
		DrainLegacyChatInbound: record("legacy_chat"),
	})

	// Pin scopes and default schedules so shard tables are never swept globally.
	want := map[string]struct {
		scope async.Scope
		spec  string
	}{
		mainttasks.TypePruneDataChanges:       {async.ScopeGlobal, "@hourly"},
		mainttasks.TypePruneScheduledTasks:    {async.ScopeGlobal, "@hourly"},
		mainttasks.TypeRedactToolOutput:       {async.ScopeShard, "@every 10m"},
		mainttasks.TypeSweepPhone:             {async.ScopeShard, "@every 10m"},
		mainttasks.TypeSweepPhoneOrders:       {async.ScopeGlobal, "@every 10m"},
		mainttasks.TypeSweepCallLegs:          {async.ScopeShard, "@every 10m"},
		mainttasks.TypeHealOpenLegs:           {async.ScopeShard, "@every 1m"},
		mainttasks.TypePollDLC:                {async.ScopeGlobal, "@every 15m"},
		mainttasks.TypeSweepDaytonaSecrets:    {async.ScopeGlobal, "@hourly"},
		mainttasks.TypeDrainLegacyChatInbound: {async.ScopeGlobal, "@every 1m"},
	}

	periodics := tr.Registry().Periodics("")
	require.Len(t, periodics, len(want))
	for _, p := range periodics {
		exp, ok := want[p.TaskType]
		require.True(t, ok, "unexpected periodic %s", p.TaskType)
		assert.Equal(t, exp.scope, p.Scope, "scope mismatch for %s", p.TaskType)
		assert.Equal(t, exp.spec, p.Spec, "schedule mismatch for %s", p.TaskType)
	}

	_, err := async.Enqueue(context.Background(), tr, mainttasks.RedactToolOutput{})
	require.NoError(t, err)
	_, err = async.Enqueue(context.Background(), tr, mainttasks.SweepPhone{})
	require.NoError(t, err)
	_, err = async.Enqueue(context.Background(), tr, mainttasks.SweepPhoneOrders{})
	require.NoError(t, err)
	_, err = async.Enqueue(context.Background(), tr, mainttasks.DrainLegacyChatInbound{})
	require.NoError(t, err)
	assert.Equal(t, []string{"redact", "phone", "phone_orders", "legacy_chat"}, ran)
}
