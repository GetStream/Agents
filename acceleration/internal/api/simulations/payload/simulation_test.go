package payload

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/validation/field"
)

func TestSimulationRequestValidateChecksBoundsAndRequiredFields(t *testing.T) {
	base := func() SimulationRequest {
		return SimulationRequest{
			Name:      "orders",
			ConfigId:  "cfg-1",
			Scenario:  "ask about an order",
			Assertion: "agent checks order status",
		}
	}

	valid := base()
	require.NoError(t, valid.Validate(context.Background()))

	for name, mutate := range map[string]func(*SimulationRequest){
		"zero variations defaults": func(r *SimulationRequest) { r.Variations = new(0) },
		"max variations allowed":   func(r *SimulationRequest) { r.Variations = new(10) },
		"zero max_turns defaults":  func(r *SimulationRequest) { r.MaxTurns = new(0) },
		"max max_turns allowed":    func(r *SimulationRequest) { r.MaxTurns = new(200) },
	} {
		req := base()
		mutate(&req)
		require.NoError(t, req.Validate(context.Background()), name)
	}

	for name, tc := range map[string]struct {
		mutate func(*SimulationRequest)
		field  string
		substr string
	}{
		"negative variations": {func(r *SimulationRequest) { r.Variations = new(-1) }, "variations", "variations is not between 1 and 10"},
		"too many variations": {func(r *SimulationRequest) { r.Variations = new(11) }, "variations", "variations is not between 1 and 10"},
		"negative max_turns":  {func(r *SimulationRequest) { r.MaxTurns = new(-1) }, "max_turns", "max_turns is not between 1 and 200"},
		"too many max_turns":  {func(r *SimulationRequest) { r.MaxTurns = new(201) }, "max_turns", "max_turns is not between 1 and 200"},
		"blank config_id":     {func(r *SimulationRequest) { r.ConfigId = "   " }, "config_id", "a simulation needs an agent to run against"},
	} {
		req := base()
		tc.mutate(&req)
		err := req.Validate(context.Background())
		errs, ok := errors.AsType[field.Errors](err)
		require.True(t, ok, name)
		require.Len(t, errs, 1, name)
		require.Equal(t, tc.field, errs[0].Field, name)
		require.Contains(t, errs.Prefix("body").Error(), tc.substr, name)
	}
}

func TestSimulationRequestStoredTrimsConfigID(t *testing.T) {
	stored := (SimulationRequest{
		Name:      "  orders  ",
		ConfigId:  "  cfg-1  ",
		Scenario:  "  ask  ",
		Assertion: "  check  ",
	}).Stored("acme")

	require.Equal(t, "orders", stored.Name)
	require.Equal(t, "cfg-1", stored.ConfigID)
	require.Equal(t, "ask", stored.Scenario)
	require.Equal(t, "check", stored.Assertion)
}
