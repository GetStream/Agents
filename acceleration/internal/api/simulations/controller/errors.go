package controller

import "github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"

// The codes of a simulation and of a run the caller does not have.
const (
	CodeSimulationNotFound    = "simulation_not_found"
	CodeSimulationRunNotFound = "simulation_run_not_found"
)

// What the simulation paths say on a deployment that cannot run one. Writing a simulation
// down only needs a database; having the conversations needs an agent to talk to and a
// model to play the caller and judge them.
var (
	ErrNoSimulations        = apierr.NotConfigured("simulations are not available: this deployment has no database")
	ErrCannotRunSimulations = apierr.NotConfigured("simulations cannot be run here: this deployment has no sessions or model routing")
	ErrUnknownSimulation    = apierr.APIError{
		Type: apierr.ErrorTypeNotFound, Code: CodeSimulationNotFound,
		Message: "no such simulation",
	}
	ErrUnknownSimulationRun = apierr.APIError{
		Type: apierr.ErrorTypeNotFound, Code: CodeSimulationRunNotFound,
		Message: "no such simulation run",
	}
	ErrNoAudioSimulations = apierr.NotConfigured("audio simulations cannot be run here: this deployment has no speech models " +
		"to give the caller a voice")
	ErrSimulationsBusy   = apierr.RateLimited("as many simulation runs as can go at once are already going: try again once one has finished")
	ErrSimulationsClosed = apierr.Unavailable("the router is shutting down: try the run again")
)
