package controller

import (
	"context"
	"net/http"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/endpoint"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reqctx"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/simulations/payload"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// GetSimulation returns one simulation.
type GetSimulation struct {
	Deps Deps
}

var _ endpoint.Controller[*payload.GetSimulationInput, *payload.GetSimulationOutput] = GetSimulation{}

func (GetSimulation) Spec() endpoint.Spec {
	return endpoint.Spec{
		Name:              "getSimulation",
		Summary:           "One simulation",
		StatusDescription: "The simulation",
		Errors: map[int]string{
			http.StatusBadRequest:   "",
			http.StatusUnauthorized: "",
			http.StatusForbidden:    "",
			http.StatusNotFound:     "",
		},
	}
}

func (c GetSimulation) Handle(ctx context.Context, in *payload.GetSimulationInput) (*payload.GetSimulationOutput, error) {
	customerID, ok := reqctx.CustomerFrom(ctx)
	if !ok {
		return nil, apierr.ErrMissingCustomer
	}
	if c.Deps.Store == nil {
		return nil, ErrNoSimulations
	}

	simulation, err := c.Deps.Store.Simulations.Get(ctx, customerID, in.Id)
	if err != nil {
		return nil, apierr.UnknownOr(err, store.ErrNoSimulation, ErrUnknownSimulation)
	}
	return &payload.GetSimulationOutput{Body: payload.SimulationOf(simulation)}, nil
}
