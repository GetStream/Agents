package payload

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/validation/field"
)

func TestSimulationRequestValidateRefusesTagsNamingTheField(t *testing.T) {
	request := SimulationRequest{}
	require.NoError(t, request.Validate(context.Background()), "tags left out")

	request.Tags = &map[string]string{"team": "support"}
	require.NoError(t, request.Validate(context.Background()))

	request.Tags = &map[string]string{"bad key": "x"}
	errs, ok := errors.AsType[field.Errors](request.Validate(context.Background()))
	require.True(t, ok)
	require.Len(t, errs, 1)
	require.Equal(t, "tags", errs[0].Field)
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
