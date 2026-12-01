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

// DeleteSimulation stops a simulation being runnable. The runs that named it are kept.
type DeleteSimulation struct {
	Deps Deps
}

var _ endpoint.Controller[*payload.DeleteSimulationInput, *payload.DeleteSimulationOutput] = DeleteSimulation{}

func (DeleteSimulation) Spec() endpoint.Spec {
	return endpoint.Spec{
		Name:    "deleteSimulation",
		Summary: "Delete a simulation",
		Description: "The runs that named it are kept, so the simulation stops being runnable rather than " +
			"stops having existed.\n" +
			"Server-side only: it needs a server-side token, so it cannot be reached from an end " +
			"user's device.",
		Status:            http.StatusNoContent,
		StatusDescription: "The simulation is gone",
		Errors: map[int]string{
			http.StatusBadRequest:   "",
			http.StatusUnauthorized: "",
			http.StatusForbidden:    "",
			http.StatusNotFound:     "",
		},
	}
}

func (c DeleteSimulation) Handle(ctx context.Context, in *payload.DeleteSimulationInput) (*payload.DeleteSimulationOutput, error) {
	customerID, ok := reqctx.CustomerFrom(ctx)
	if !ok {
		return nil, apierr.ErrMissingCustomer
	}
	if c.Deps.Store == nil {
		return nil, ErrNoSimulations
	}

	if err := c.Deps.Store.Simulations.Delete(ctx, customerID, in.Id); err != nil {
		return nil, apierr.UnknownOr(err, store.ErrNoSimulation, ErrUnknownSimulation)
	}
	return nil, nil
}
