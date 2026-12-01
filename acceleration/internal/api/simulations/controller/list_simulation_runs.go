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

// ListSimulationRuns returns what the simulations have come to, newest first.
type ListSimulationRuns struct {
	Deps Deps
}

var _ endpoint.Controller[*payload.ListSimulationRunsInput, *payload.ListSimulationRunsOutput] = ListSimulationRuns{}

func (ListSimulationRuns) Spec() endpoint.Spec {
	return endpoint.Spec{
		Name:    "listSimulationRuns",
		Summary: "What the simulations have come to, newest first",
		Description: "Without a simulation named this is the log of everything that has been run lately, " +
			"which is the same question as what one simulation has come to, asked of all of them.",
		StatusDescription: "The runs, newest first",
		Errors: map[int]string{
			http.StatusBadRequest:   "",
			http.StatusUnauthorized: "",
			http.StatusForbidden:    "",
		},
	}
}

func (c ListSimulationRuns) Handle(ctx context.Context, in *payload.ListSimulationRunsInput) (*payload.ListSimulationRunsOutput, error) {
	customerID, ok := reqctx.CustomerFrom(ctx)
	if !ok {
		return nil, apierr.ErrMissingCustomer
	}
	if c.Deps.Store == nil {
		return nil, ErrNoSimulations
	}

	filter := store.SimulationRunFilter{}
	if id := in.SimulationId.Ptr(); id != nil {
		filter.SimulationID = *id
	}
	if limit := in.Limit.Ptr(); limit != nil {
		filter.Limit = *limit
	}
	if state := in.State.Ptr(); state != nil {
		filter.State = string(*state)
	}

	stored, err := c.Deps.Store.SimulationRuns.Select(ctx, customerID, filter)
	if err != nil {
		return nil, err
	}

	// The conversations are left out of a list: a log of fifty runs is not fifty
	// transcripts, and the one being read is asked for by itself.
	listed := make([]payload.SimulationRun, 0, len(stored))
	for _, run := range stored {
		listed = append(listed, payload.RunOf(run, nil))
	}
	return &payload.ListSimulationRunsOutput{Body: listed}, nil
}
