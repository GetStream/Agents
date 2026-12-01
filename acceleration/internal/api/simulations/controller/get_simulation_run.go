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

// GetSimulationRun returns one run and the conversations it had.
type GetSimulationRun struct {
	Deps Deps
}

var _ endpoint.Controller[*payload.GetSimulationRunInput, *payload.GetSimulationRunOutput] = GetSimulationRun{}

func (GetSimulationRun) Spec() endpoint.Spec {
	return endpoint.Spec{
		Name:              "getSimulationRun",
		Summary:           "One run, with the conversations it had",
		StatusDescription: "The run and its conversations",
		Errors: map[int]string{
			http.StatusBadRequest:   "",
			http.StatusUnauthorized: "",
			http.StatusForbidden:    "",
			http.StatusNotFound:     "",
		},
	}
}

func (c GetSimulationRun) Handle(ctx context.Context, in *payload.GetSimulationRunInput) (*payload.GetSimulationRunOutput, error) {
	customerID, ok := reqctx.CustomerFrom(ctx)
	if !ok {
		return nil, apierr.ErrMissingCustomer
	}
	if c.Deps.Store == nil {
		return nil, ErrNoSimulations
	}

	run, err := c.Deps.Store.SimulationRuns.Get(ctx, customerID, in.Id)
	if err != nil {
		return nil, apierr.UnknownOr(err, store.ErrNoSimulationRun, ErrUnknownSimulationRun)
	}
	cases, err := c.Deps.Store.SimulationCases.Select(ctx, run.ID)
	if err != nil {
		return nil, err
	}
	return &payload.GetSimulationRunOutput{Body: payload.RunOf(run, cases)}, nil
}
