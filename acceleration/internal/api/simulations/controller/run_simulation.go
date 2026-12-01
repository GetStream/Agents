package controller

import (
	"context"
	"errors"
	"net/http"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/endpoint"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reqctx"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/simulations/payload"
	"github.com/GetStream/Vision-Agents/acceleration/internal/simulation"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// RunSimulation has the conversations. It returns once the run is written rather than once
// it is over.
type RunSimulation struct {
	Deps Deps
}

var _ endpoint.Controller[*payload.RunSimulationInput, *payload.RunSimulationOutput] = RunSimulation{}

func (RunSimulation) Spec() endpoint.Spec {
	return endpoint.Spec{
		Name:    "runSimulation",
		Summary: "Have the conversations",
		Description: "Returns once the run is written rather than once it is over: the conversations happen " +
			"after the answer, and the run says how far along they are. A simulation asking several " +
			"ways has them all at once.\n" +
			"Server-side only: it needs a server-side token, so it cannot be reached from an end " +
			"user's device.",
		Status:            http.StatusAccepted,
		StatusDescription: "The run is going",
		Errors: map[int]string{
			http.StatusBadRequest:         "",
			http.StatusUnauthorized:       "",
			http.StatusForbidden:          "",
			http.StatusNotFound:           "",
			http.StatusTooManyRequests:    "",
			http.StatusServiceUnavailable: "",
		},
	}
}

func (c RunSimulation) Handle(ctx context.Context, in *payload.RunSimulationInput) (*payload.RunSimulationOutput, error) {
	customerID, ok := reqctx.CustomerFrom(ctx)
	if !ok {
		return nil, apierr.ErrMissingCustomer
	}
	if c.Deps.Store == nil {
		return nil, ErrNoSimulations
	}
	if c.Deps.Runner == nil {
		return nil, ErrCannotRunSimulations
	}

	if _, err := c.Deps.Store.Simulations.Get(ctx, customerID, in.Id); err != nil {
		return nil, apierr.UnknownOr(err, store.ErrNoSimulation, ErrUnknownSimulation)
	}
	run, err := c.Deps.Runner.Start(ctx, c.Deps.Tasks, customerID, in.Id)
	switch {
	case errors.Is(err, store.ErrNoAgentConfig):
		return nil, apierr.ErrUnknownConfig
	case errors.Is(err, simulation.ErrNoAudio):
		return nil, ErrNoAudioSimulations
	case errors.Is(err, simulation.ErrBusy):
		return nil, ErrSimulationsBusy
	case errors.Is(err, simulation.ErrClosed):
		return nil, ErrSimulationsClosed
	case err != nil:
		return nil, apierr.UnknownOr(err, store.ErrNoSimulation, ErrUnknownSimulation)
	}
	return &payload.RunSimulationOutput{Body: payload.RunOf(run, nil)}, nil
}
