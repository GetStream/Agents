package controller

import (
	"context"
	"net/http"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/endpoint"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/simulations/payload"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// CancelSimulationRun stops a run, including the conversations already going.
type CancelSimulationRun struct {
	Deps Deps
}

var _ endpoint.Controller[*payload.CancelSimulationRunInput, *payload.CancelSimulationRunOutput] = CancelSimulationRun{}

func (CancelSimulationRun) Spec() endpoint.Spec {
	return endpoint.Spec{
		Name:    "cancelSimulationRun",
		Summary: "Stop a run",
		Description: "Unlike a paused campaign the conversations in flight are ended too: there is nobody on " +
			"the other end of them to be hung up on.\n" +
			"Server-side only: it needs a server-side token, so it cannot be reached from an end " +
			"user's device.",
		StatusDescription: "The run is stopping",
		Errors: map[int]string{
			http.StatusBadRequest:   "",
			http.StatusUnauthorized: "",
			http.StatusForbidden:    "",
			http.StatusNotFound:     "",
		},
	}
}

func (c CancelSimulationRun) Handle(ctx context.Context, in *payload.CancelSimulationRunInput) (*payload.CancelSimulationRunOutput, error) {
	identity, err := c.Deps.Identity(ctx)
	if err != nil {
		return nil, err
	}

	run, err := c.Deps.Runner().Cancel(ctx, identity.AppID, in.Id)
	if err != nil {
		return nil, apierr.UnknownOr(err, store.ErrNoSimulationRun, ErrUnknownSimulationRun)
	}
	return &payload.CancelSimulationRunOutput{Body: payload.SimulationRunFromStore(run, nil)}, nil
}
