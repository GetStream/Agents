package controller

import (
	"context"
	"net/http"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/endpoint"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/simulations/payload"
)

// ListSimulations returns the calling customer's simulations, newest first.
type ListSimulations struct {
	Deps Deps
}

var _ endpoint.Controller[*payload.ListSimulationsInput, *payload.ListSimulationsOutput] = ListSimulations{}

func (ListSimulations) Spec() endpoint.Spec {
	return endpoint.Spec{
		Name:              "listSimulations",
		Summary:           "The simulations the calling customer has",
		StatusDescription: "The customer's simulations, newest first",
		Errors: map[int]string{
			http.StatusBadRequest:   "",
			http.StatusUnauthorized: "",
			http.StatusForbidden:    "",
		},
	}
}

func (c ListSimulations) Handle(ctx context.Context, in *payload.ListSimulationsInput) (*payload.ListSimulationsOutput, error) {
	identity, err := c.Deps.Identity(ctx)
	if err != nil {
		return nil, err
	}

	stored, err := c.Deps.Store().Simulations.Select(ctx, identity.AppID)
	if err != nil {
		return nil, err
	}

	listed := make([]payload.Simulation, 0, len(stored))
	for _, simulation := range stored {
		listed = append(listed, payload.SimulationFromStore(simulation))
	}
	return &payload.ListSimulationsOutput{Body: listed}, nil
}
