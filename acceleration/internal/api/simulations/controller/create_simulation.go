package controller

import (
	"context"
	"net/http"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/endpoint"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reqctx"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/simulations/payload"
)

// CreateSimulation writes down a conversation to have with an agent.
type CreateSimulation struct {
	Deps Deps
}

var _ endpoint.Controller[*payload.CreateSimulationInput, *payload.CreateSimulationOutput] = CreateSimulation{}

func (CreateSimulation) Spec() endpoint.Spec {
	return endpoint.Spec{
		Name:    "createSimulation",
		Summary: "Write down a conversation to have with an agent",
		Description: "A simulation is a scenario to put an agent through and something that has to be true at " +
			"the end of it. The scenario is a brief rather than a script: it is given to a model " +
			"that plays the caller, reads what the agent says back and decides what to say next, so " +
			"a scenario can say to change your mind once the order is handled. Nothing is run until " +
			"it is.\n" +
			"Server-side only: it needs a server-side token, so it cannot be reached from an end " +
			"user's device.",
		Status:            http.StatusCreated,
		StatusDescription: "The simulation was stored",
		Errors: map[int]string{
			http.StatusBadRequest:   "",
			http.StatusUnauthorized: "",
			http.StatusForbidden:    "",
			http.StatusNotFound:     "",
		},
	}
}

func (c CreateSimulation) Handle(ctx context.Context, in *payload.CreateSimulationInput) (*payload.CreateSimulationOutput, error) {
	customerID, ok := reqctx.CustomerFrom(ctx)
	if !ok {
		return nil, apierr.ErrMissingCustomer
	}
	if c.Deps.Store == nil {
		return nil, ErrNoSimulations
	}
	simulation := in.Body.Stored(customerID)
	if failure := complaint(ctx, c.Deps.Store, customerID, simulation); failure != nil {
		return nil, failure
	}
	if err := c.Deps.Store.Simulations.Insert(ctx, &simulation); err != nil {
		return nil, err
	}
	return &payload.CreateSimulationOutput{Body: payload.SimulationOf(simulation)}, nil
}
