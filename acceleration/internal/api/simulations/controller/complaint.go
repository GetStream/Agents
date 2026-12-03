package controller

import (
	"context"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// complaint is what is wrong with a simulation that only the store can tell: the agent it
// runs against is not there. It is checked when the simulation is written rather than once
// per conversation at whatever hour it was run.
func complaint(ctx context.Context, stored *store.Store, customerID string, simulation store.Simulation) error {
	if _, err := stored.AgentConfigs.Get(ctx, customerID, simulation.ConfigID); err != nil {
		return apierr.UnknownOr(err, store.ErrNoAgentConfig, apierr.ErrUnknownConfig)
	}
	return nil
}
