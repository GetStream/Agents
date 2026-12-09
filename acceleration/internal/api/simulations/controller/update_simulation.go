package controller

import (
	"context"
	"net/http"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/endpoint"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/simulations/payload"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// UpdateSimulation replaces what a simulation asks. The runs it already has keep their own
// copy of what they tested.
type UpdateSimulation struct {
	Deps Deps
}

var _ endpoint.Controller[*payload.UpdateSimulationInput, *payload.UpdateSimulationOutput] = UpdateSimulation{}

func (UpdateSimulation) Spec() endpoint.Spec {
	return endpoint.Spec{
		Name:    "updateSimulation",
		Summary: "Replace a simulation",
		Description: "Every field is written, so the body is what the simulation now asks rather than what " +
			"changed about it. The runs it already has keep their own copy of what they tested, so " +
			"an old result still says what it was a result of.\n" +
			"Server-side only: it needs a server-side token, so it cannot be reached from an end " +
			"user's device.",
		StatusDescription: "The simulation as it now is",
		Errors: map[int]string{
			http.StatusBadRequest:   "",
			http.StatusUnauthorized: "",
			http.StatusForbidden:    "",
			http.StatusNotFound:     "",
		},
	}
}

func (c UpdateSimulation) Handle(ctx context.Context, in *payload.UpdateSimulationInput) (*payload.UpdateSimulationOutput, error) {
	identity, err := c.Deps.Identity(ctx)
	if err != nil {
		return nil, err
	}
	existing, err := c.Deps.Store().Simulations.Get(ctx, identity.AppID, in.Id)
	if err != nil {
		return nil, apierr.UnknownOr(err, store.ErrNoSimulation, ErrUnknownSimulation)
	}

	simulation := in.Body.Stored(identity.AppID)
	simulation.ID = existing.ID
	if failure := complaint(ctx, c.Deps.Store(), identity.AppID, simulation); failure != nil {
		return nil, failure
	}
	if err := c.Deps.Store().Simulations.Update(ctx, &simulation); err != nil {
		return nil, apierr.UnknownOr(err, store.ErrNoSimulation, ErrUnknownSimulation)
	}

	simulation.CreatedAt = existing.CreatedAt
	return &payload.UpdateSimulationOutput{Body: payload.SimulationFromStore(simulation)}, nil
}
