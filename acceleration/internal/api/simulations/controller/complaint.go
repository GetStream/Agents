package controller

import (
	"context"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// complaint is what is wrong with a simulation, in a sentence somebody can act on. It is
// checked when the simulation is written rather than once per conversation at whatever hour
// it was run.
func complaint(ctx context.Context, stored *store.Store, customerID string, simulation store.Simulation) error {
	switch {
	case simulation.Name == "":
		return apierr.InvalidRequest("a simulation needs a name")
	case simulation.ConfigID == "":
		return apierr.InvalidRequest("a simulation needs an agent to run against")
	case simulation.Scenario == "":
		return apierr.InvalidRequest("a simulation needs something to ask")
	case simulation.Assertion == "":
		return apierr.InvalidRequest("a simulation needs something to check")
	}
	if err := routing.Tags(simulation.Tags).Validate(); err != nil {
		return apierr.InvalidRequest(err.Error())
	}
	if _, err := stored.AgentConfigs.Get(ctx, customerID, simulation.ConfigID); err != nil {
		return apierr.UnknownOr(err, store.ErrNoAgentConfig, apierr.ErrUnknownConfig)
	}
	return nil
}
