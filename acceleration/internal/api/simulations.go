package api

import (
	"context"
	"net/http"
	"strings"

	simulationctl "github.com/GetStream/Vision-Agents/acceleration/internal/api/simulations/controller"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/simulations/payload"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
	"github.com/danielgtaylor/huma/v2"
)

// What the simulation paths say on a deployment that cannot run one. Writing a simulation
// down only needs a database; having the conversations needs an agent to talk to and a
// model to play the caller and judge them.
var (
	errNoSimulations        = simulationctl.ErrNoSimulations
	errCannotRunSimulations = simulationctl.ErrCannotRunSimulations
	errUnknownSimulation    = simulationctl.ErrUnknownSimulation
	errUnknownSimulationRun = APIError{
		Type: ErrorTypeNotFound, Code: codeSimulationRunNotFound,
		Message: "no such simulation run",
	}
)

// listSimulations returns the calling customer's simulations, newest first.
func (s *Server) listSimulations(ctx context.Context, _ *listSimulationsRequest) (*listSimulationsResponse, error) {
	customerID, ok := CustomerFrom(ctx)
	if !ok {
		return nil, errMissingCustomer
	}
	if s.store == nil {
		return nil, errNoSimulations
	}

	stored, err := s.store.Simulations.Select(ctx, customerID)
	if err != nil {
		return nil, err
	}

	listed := make([]Simulation, 0, len(stored))
	for _, simulation := range stored {
		listed = append(listed, simulationOf(simulation))
	}
	return &listSimulationsResponse{Body: listed}, nil
}

// createSimulation writes down a conversation to have with an agent.
func (s *Server) createSimulation(ctx context.Context, request *createSimulationRequest) (*createSimulationResponse, error) {
	customerID, ok := CustomerFrom(ctx)
	if !ok {
		return nil, errMissingCustomer
	}
	if s.store == nil {
		return nil, errNoSimulations
	}
	simulation := storedSimulation(request.Body, customerID)
	if failure := simulationComplaint(ctx, s, customerID, simulation); failure != nil {
		return nil, failure
	}
	if err := s.store.Simulations.Insert(ctx, &simulation); err != nil {
		return nil, err
	}
	return &createSimulationResponse{Body: simulationOf(simulation)}, nil
}

// getSimulation returns one simulation.
func (s *Server) getSimulation(ctx context.Context, request *getSimulationRequest) (*getSimulationResponse, error) {
	customerID, ok := CustomerFrom(ctx)
	if !ok {
		return nil, errMissingCustomer
	}
	if s.store == nil {
		return nil, errNoSimulations
	}

	simulation, err := s.store.Simulations.Get(ctx, customerID, request.Id)
	if err != nil {
		return nil, unknownOr(err, store.ErrNoSimulation, errUnknownSimulation)
	}
	return &getSimulationResponse{Body: simulationOf(simulation)}, nil
}

// updateSimulation replaces what a simulation asks. The runs it already has keep their own
// copy of what they tested.
func (s *Server) updateSimulation(ctx context.Context, request *updateSimulationRequest) (*updateSimulationResponse, error) {
	customerID, ok := CustomerFrom(ctx)
	if !ok {
		return nil, errMissingCustomer
	}
	if s.store == nil {
		return nil, errNoSimulations
	}
	existing, err := s.store.Simulations.Get(ctx, customerID, request.Id)
	if err != nil {
		return nil, unknownOr(err, store.ErrNoSimulation, errUnknownSimulation)
	}

	simulation := storedSimulation(request.Body, customerID)
	simulation.ID = existing.ID
	if failure := simulationComplaint(ctx, s, customerID, simulation); failure != nil {
		return nil, failure
	}
	if err := s.store.Simulations.Update(ctx, &simulation); err != nil {
		return nil, unknownOr(err, store.ErrNoSimulation, errUnknownSimulation)
	}

	simulation.CreatedAt = existing.CreatedAt
	return &updateSimulationResponse{Body: simulationOf(simulation)}, nil
}

// deleteSimulation stops a simulation being runnable. The runs that named it are kept.
func (s *Server) deleteSimulation(ctx context.Context, request *deleteSimulationRequest) (*struct{}, error) {
	customerID, ok := CustomerFrom(ctx)
	if !ok {
		return nil, errMissingCustomer
	}
	if s.store == nil {
		return nil, errNoSimulations
	}

	if err := s.store.Simulations.Delete(ctx, customerID, request.Id); err != nil {
		return nil, unknownOr(err, store.ErrNoSimulation, errUnknownSimulation)
	}
	return nil, nil
}

// listSimulationRuns returns what the simulations have come to, newest first.
func (s *Server) listSimulationRuns(ctx context.Context, request *listSimulationRunsRequest) (*listSimulationRunsResponse, error) {
	customerID, ok := CustomerFrom(ctx)
	if !ok {
		return nil, errMissingCustomer
	}
	if s.store == nil {
		return nil, errNoSimulations
	}

	filter := store.SimulationRunFilter{
		SimulationID: value(request.SimulationId.ptr()),
		Limit:        value(request.Limit.ptr()),
	}
	if request.State.ptr() != nil {
		filter.State = string(*request.State.ptr())
	}

	stored, err := s.store.SimulationRuns.Select(ctx, customerID, filter)
	if err != nil {
		return nil, err
	}

	// The conversations are left out of a list: a log of fifty runs is not fifty
	// transcripts, and the one being read is asked for by itself.
	listed := make([]SimulationRun, 0, len(stored))
	for _, run := range stored {
		listed = append(listed, simulationctl.RunOf(run, nil))
	}
	return &listSimulationRunsResponse{Body: listed}, nil
}

// getSimulationRun returns one run and the conversations it had.
func (s *Server) getSimulationRun(ctx context.Context, request *getSimulationRunRequest) (*getSimulationRunResponse, error) {
	customerID, ok := CustomerFrom(ctx)
	if !ok {
		return nil, errMissingCustomer
	}
	if s.store == nil {
		return nil, errNoSimulations
	}

	run, err := s.store.SimulationRuns.Get(ctx, customerID, request.Id)
	if err != nil {
		return nil, unknownOr(err, store.ErrNoSimulationRun, errUnknownSimulationRun)
	}
	cases, err := s.store.SimulationCases.Select(ctx, run.ID)
	if err != nil {
		return nil, err
	}
	return &getSimulationRunResponse{Body: simulationctl.RunOf(run, cases)}, nil
}

// cancelSimulationRun stops a run, including the conversations already going.
func (s *Server) cancelSimulationRun(ctx context.Context, request *cancelSimulationRunRequest) (*cancelSimulationRunResponse, error) {
	customerID, ok := CustomerFrom(ctx)
	if !ok {
		return nil, errMissingCustomer
	}
	if s.store == nil {
		return nil, errNoSimulations
	}
	if s.simulations == nil {
		return nil, errCannotRunSimulations
	}

	run, err := s.simulations.Cancel(ctx, customerID, request.Id)
	if err != nil {
		return nil, unknownOr(err, store.ErrNoSimulationRun, errUnknownSimulationRun)
	}
	return &cancelSimulationRunResponse{Body: simulationctl.RunOf(run, nil)}, nil
}

// storedSimulation maps what was asked for onto what is stored. The customer comes from the
// header rather than the body.
func storedSimulation(request SimulationRequest, customerID string) store.Simulation {
	simulation := store.Simulation{
		CustomerID:   customerID,
		Name:         strings.TrimSpace(request.Name),
		Mode:         store.SimulationText,
		ConfigID:     request.ConfigId,
		Scenario:     strings.TrimSpace(request.Scenario),
		Assertion:    strings.TrimSpace(request.Assertion),
		Variations:   value(request.Variations),
		JudgeTarget:  value(request.JudgeTarget),
		CallerTarget: value(request.CallerTarget),
		CallerTTS:    value(request.CallerTts),
		CallerSTT:    value(request.CallerStt),
		CallerVoice:  value(request.CallerVoice),
		MaxTurns:     value(request.MaxTurns),
	}
	if request.Mode != nil {
		simulation.Mode = string(*request.Mode)
	}
	if request.Tags != nil {
		simulation.Tags = *request.Tags
	}
	return simulation
}

// simulationComplaint is what is wrong with a simulation, in a sentence somebody can act
// on. It is checked when the simulation is written rather than once per conversation at
// whatever hour it was run.
func simulationComplaint(
	ctx context.Context,
	server *Server,
	customerID string,
	simulation store.Simulation,
) error {
	switch {
	case simulation.Name == "":
		return invalidRequest("a simulation needs a name")
	case simulation.ConfigID == "":
		return invalidRequest("a simulation needs an agent to run against")
	case simulation.Scenario == "":
		return invalidRequest("a simulation needs something to ask")
	case simulation.Assertion == "":
		return invalidRequest("a simulation needs something to check")
	}
	if err := routing.Tags(simulation.Tags).Validate(); err != nil {
		return invalidRequest(err.Error())
	}
	if _, err := server.store.AgentConfigs.Get(ctx, customerID, simulation.ConfigID); err != nil {
		return unknownOr(err, store.ErrNoAgentConfig, errUnknownConfig)
	}
	return nil
}

// simulationOf renders a simulation for the wire.
func simulationOf(simulation store.Simulation) Simulation {
	rendered := Simulation{
		Id:           simulation.ID,
		Name:         simulation.Name,
		Mode:         SimulationMode(simulation.Mode),
		ConfigId:     simulation.ConfigID,
		Scenario:     simulation.Scenario,
		Assertion:    simulation.Assertion,
		Variations:   simulation.Variations,
		JudgeTarget:  optional(simulation.JudgeTarget),
		CallerTarget: optional(simulation.CallerTarget),
		CallerTts:    optional(simulation.CallerTTS),
		CallerStt:    optional(simulation.CallerSTT),
		CallerVoice:  optional(simulation.CallerVoice),
		MaxTurns:     simulation.MaxTurns,
		CreatedAt:    simulation.CreatedAt,
		UpdatedAt:    &simulation.UpdatedAt,
	}
	if len(simulation.Tags) > 0 {
		tags := simulation.Tags
		rendered.Tags = &tags
	}
	return rendered
}

// registerSimulations declares the operations served in simulations.go.
func (s *Server) registerSimulations(api huma.API) {
	register(api, huma.Operation{
		OperationID: "listSimulations",
		Method:      http.MethodGet,
		Path:        "/v1/agents/simulations",
		Summary:     "The simulations the calling customer has",
		Responses: map[string]*huma.Response{
			"200": {Description: "The customer's simulations, newest first"},
		},
		Errors: []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden},
	}, s.listSimulations)
	register(api, huma.Operation{
		OperationID: "createSimulation",
		Method:      http.MethodPost,
		Path:        "/v1/agents/simulations",
		Summary:     "Write down a conversation to have with an agent",
		Description: "A simulation is a scenario to put an agent through and something that has to be true at " +
			"the end of it. The scenario is a brief rather than a script: it is given to a model " +
			"that plays the caller, reads what the agent says back and decides what to say next, so " +
			"a scenario can say to change your mind once the order is handled. Nothing is run until " +
			"it is.\n" +
			"Server-side only: it needs a server-side token, so it cannot be reached from an end " +
			"user's device.",
		DefaultStatus: http.StatusCreated,
		Responses: map[string]*huma.Response{
			"201": {Description: "The simulation was stored"},
		},
		Errors: []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound},
	}, s.createSimulation)
	register(api, huma.Operation{
		OperationID: "getSimulation",
		Method:      http.MethodGet,
		Path:        "/v1/agents/simulations/{id}",
		Summary:     "One simulation",
		Responses: map[string]*huma.Response{
			"200": {Description: "The simulation"},
		},
		Errors: []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound},
	}, s.getSimulation)
	register(api, huma.Operation{
		OperationID: "updateSimulation",
		Method:      http.MethodPut,
		Path:        "/v1/agents/simulations/{id}",
		Summary:     "Replace a simulation",
		Description: "Every field is written, so the body is what the simulation now asks rather than what " +
			"changed about it. The runs it already has keep their own copy of what they tested, so " +
			"an old result still says what it was a result of.\n" +
			"Server-side only: it needs a server-side token, so it cannot be reached from an end " +
			"user's device.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The simulation as it now is"},
		},
		Errors: []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound},
	}, s.updateSimulation)
	register(api, huma.Operation{
		OperationID: "deleteSimulation",
		Method:      http.MethodDelete,
		Path:        "/v1/agents/simulations/{id}",
		Summary:     "Delete a simulation",
		Description: "The runs that named it are kept, so the simulation stops being runnable rather than " +
			"stops having existed.\n" +
			"Server-side only: it needs a server-side token, so it cannot be reached from an end " +
			"user's device.",
		DefaultStatus: http.StatusNoContent,
		Responses: map[string]*huma.Response{
			"204": {Description: "The simulation is gone"},
		},
		Errors: []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound},
	}, s.deleteSimulation)
	register(api, huma.Operation{
		OperationID: "listSimulationRuns",
		Method:      http.MethodGet,
		Path:        "/v1/agents/simulation-runs",
		Summary:     "What the simulations have come to, newest first",
		Description: "Without a simulation named this is the log of everything that has been run lately, " +
			"which is the same question as what one simulation has come to, asked of all of them.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The runs, newest first"},
		},
		Errors: []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden},
	}, s.listSimulationRuns)
	register(api, huma.Operation{
		OperationID: "getSimulationRun",
		Method:      http.MethodGet,
		Path:        "/v1/agents/simulation-runs/{id}",
		Summary:     "One run, with the conversations it had",
		Responses: map[string]*huma.Response{
			"200": {Description: "The run and its conversations"},
		},
		Errors: []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound},
	}, s.getSimulationRun)
	register(api, huma.Operation{
		OperationID: "cancelSimulationRun",
		Method:      http.MethodPost,
		Path:        "/v1/agents/simulation-runs/{id}/cancel",
		Summary:     "Stop a run",
		Description: "Unlike a paused campaign the conversations in flight are ended too: there is nobody on " +
			"the other end of them to be hung up on.\n" +
			"Server-side only: it needs a server-side token, so it cannot be reached from an end " +
			"user's device.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The run is stopping"},
		},
		Errors: []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound},
	}, s.cancelSimulationRun)
}

type listSimulationsRequest struct{}

type listSimulationsResponse struct {
	Body []Simulation `nullable:"false"`
}

type createSimulationRequest struct {
	Body SimulationRequest
}

type createSimulationResponse struct {
	Body Simulation
}

type getSimulationRequest struct {
	Id string `path:"id" doc:"The resource, as returned when it was created."`
}

type getSimulationResponse struct {
	Body Simulation
}

type updateSimulationRequest struct {
	Id   string `path:"id" doc:"The resource, as returned when it was created."`
	Body SimulationRequest
}

type updateSimulationResponse struct {
	Body Simulation
}

type deleteSimulationRequest struct {
	Id string `path:"id" doc:"The resource, as returned when it was created."`
}

type listSimulationRunsRequest struct {
	SimulationId optionalParam[string]                        `query:"simulation_id"`
	State        optionalParam[ListSimulationRunsParamsState] `query:"state" enum:"running,passed,failed,cancelled,errored"`
	Limit        optionalParam[int]                           `query:"limit" doc:"Up to 500. Omitted is 50." minimum:"1" maximum:"500"`
}

type listSimulationRunsResponse struct {
	Body []SimulationRun `nullable:"false"`
}

type getSimulationRunRequest struct {
	Id string `path:"id" doc:"The resource, as returned when it was created."`
}

type getSimulationRunResponse struct {
	Body SimulationRun
}

type cancelSimulationRunRequest struct {
	Id string `path:"id" doc:"The resource, as returned when it was created."`
}

type cancelSimulationRunResponse struct {
	Body SimulationRun
}

// SimulationMode is the SimulationMode schema.
type SimulationMode string

// Defines values for SimulationMode.
const (
	SimulationModeAudio SimulationMode = "audio"
	SimulationModeText  SimulationMode = "text"
)

// Valid indicates whether the value is a known member of the SimulationMode enum.
func (e SimulationMode) Valid() bool {
	switch e {
	case SimulationModeAudio:
		return true
	case SimulationModeText:
		return true
	default:
		return false
	}
}

// The run's wire types live with its controller; these names keep the other simulation
// operations, which are still in this package, reading the same types.
type (
	SimulationCase      = payload.SimulationCase
	SimulationCaseEnded = payload.SimulationCaseEnded
	SimulationCaseState = payload.SimulationCaseState
	SimulationLine      = payload.SimulationLine
	SimulationRun       = payload.SimulationRun
	SimulationRunMode   = payload.SimulationRunMode
	SimulationRunState  = payload.SimulationRunState
)

// ListSimulationRunsParamsState is the ListSimulationRunsParamsState schema.
type ListSimulationRunsParamsState string

// Defines values for ListSimulationRunsParamsState.
const (
	ListSimulationRunsParamsStateCancelled ListSimulationRunsParamsState = "cancelled"
	ListSimulationRunsParamsStateErrored   ListSimulationRunsParamsState = "errored"
	ListSimulationRunsParamsStateFailed    ListSimulationRunsParamsState = "failed"
	ListSimulationRunsParamsStatePassed    ListSimulationRunsParamsState = "passed"
	ListSimulationRunsParamsStateRunning   ListSimulationRunsParamsState = "running"
)

// Valid indicates whether the value is a known member of the ListSimulationRunsParamsState enum.
func (e ListSimulationRunsParamsState) Valid() bool {
	switch e {
	case ListSimulationRunsParamsStateCancelled:
		return true
	case ListSimulationRunsParamsStateErrored:
		return true
	case ListSimulationRunsParamsStateFailed:
		return true
	case ListSimulationRunsParamsStatePassed:
		return true
	case ListSimulationRunsParamsStateRunning:
		return true
	default:
		return false
	}
}
