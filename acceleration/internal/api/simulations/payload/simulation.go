// Package payload holds the wire types of the simulation operations.
package payload

import (
	"time"

	"github.com/danielgtaylor/huma/v2"
)

// RunSimulationInput names the simulation to run.
type RunSimulationInput struct {
	Id string `path:"id" doc:"The resource, as returned when it was created."`
}

// RunSimulationOutput is the run that was started.
type RunSimulationOutput struct {
	Body SimulationRun
}

// SimulationCase is the SimulationCase schema.
type SimulationCase struct {
	CallId     *string              `json:"call_id,omitempty" doc:"The session that held it, which is what the call and transcript paths take. It is written as soon as it exists, so a conversation still going can be watched."`
	Ended      *SimulationCaseEnded `json:"ended,omitempty" doc:"Why the conversation stopped." enum:"complete,turns,timeout,failed"`
	Error      *string              `json:"error,omitempty"`
	FinishedAt *time.Time           `json:"finished_at,omitempty"`
	Id         string               `json:"id"`
	Passed     *bool                `json:"passed,omitempty" doc:"The judge's ruling. Absent when it never got as far as ruling, which is not the same as having ruled against."`
	Scenario   string               `json:"scenario" doc:"The wording this conversation used."`
	Score      *int                 `json:"score,omitempty" doc:"How sure the judge was, from 1 to 5."`
	StartedAt  time.Time            `json:"started_at"`
	State      SimulationCaseState  `json:"state" enum:"pending,running,passed,failed,errored,cancelled"`
	Transcript *[]SimulationLine    `json:"transcript,omitempty"`
	Turns      int                  `json:"turns" doc:"How many times the caller spoke."`
	Variation  int                  `json:"variation" doc:"Which way of asking this was, and the order they are listed in."`
	Verdict    *string              `json:"verdict,omitempty" doc:"What in the conversation decided it."`
}

func (*SimulationCase) TransformSchema(_ huma.Registry, schema *huma.Schema) *huma.Schema {
	schema.Properties["score"].Format = ""
	schema.Properties["turns"].Format = ""
	schema.Properties["variation"].Format = ""
	return schema
}

// SimulationCaseEnded is the SimulationCaseEnded schema.
type SimulationCaseEnded string

// Defines values for SimulationCaseEnded.
const (
	SimulationCaseEndedComplete SimulationCaseEnded = "complete"
	SimulationCaseEndedFailed   SimulationCaseEnded = "failed"
	SimulationCaseEndedTimeout  SimulationCaseEnded = "timeout"
	SimulationCaseEndedTurns    SimulationCaseEnded = "turns"
)

// Valid indicates whether the value is a known member of the SimulationCaseEnded enum.
func (e SimulationCaseEnded) Valid() bool {
	switch e {
	case SimulationCaseEndedComplete:
		return true
	case SimulationCaseEndedFailed:
		return true
	case SimulationCaseEndedTimeout:
		return true
	case SimulationCaseEndedTurns:
		return true
	default:
		return false
	}
}

// SimulationCaseState is the SimulationCaseState schema.
type SimulationCaseState string

// Defines values for SimulationCaseState.
const (
	SimulationCaseStateCancelled SimulationCaseState = "cancelled"
	SimulationCaseStateErrored   SimulationCaseState = "errored"
	SimulationCaseStateFailed    SimulationCaseState = "failed"
	SimulationCaseStatePassed    SimulationCaseState = "passed"
	SimulationCaseStatePending   SimulationCaseState = "pending"
	SimulationCaseStateRunning   SimulationCaseState = "running"
)

// Valid indicates whether the value is a known member of the SimulationCaseState enum.
func (e SimulationCaseState) Valid() bool {
	switch e {
	case SimulationCaseStateCancelled:
		return true
	case SimulationCaseStateErrored:
		return true
	case SimulationCaseStateFailed:
		return true
	case SimulationCaseStatePassed:
		return true
	case SimulationCaseStatePending:
		return true
	case SimulationCaseStateRunning:
		return true
	default:
		return false
	}
}

// SimulationLine is the SimulationLine schema.
type SimulationLine struct {
	At       *time.Time `json:"at,omitempty"`
	Caller   bool       `json:"caller" doc:"True when the simulated caller said it rather than the agent."`
	Intended *string    `json:"intended,omitempty" doc:"What the agent meant to say, where that differs from what the caller heard. Only an audio simulation has both, and the difference is what running one is for."`
	Text     string     `json:"text"`
}

// SimulationRun is the SimulationRun schema.
type SimulationRun struct {
	Assertion     *string            `json:"assertion,omitempty" doc:"What was asked of this run, copied when it started. Editing a simulation does not rewrite what an old run tested."`
	Cases         int                `json:"cases" doc:"How many conversations this run is having."`
	ConfigId      *string            `json:"config_id,omitempty"`
	Conversations *[]SimulationCase  `json:"conversations,omitempty" doc:"The conversations this run had. Present when one run is asked for, and left out of a list so that reading the log does not mean reading every transcript."`
	Error         *string            `json:"error,omitempty"`
	Failed        int                `json:"failed"`
	FinishedAt    *time.Time         `json:"finished_at,omitempty"`
	Id            string             `json:"id"`
	JudgeTarget   *string            `json:"judge_target,omitempty"`
	Mode          *SimulationRunMode `json:"mode,omitempty" enum:"text,audio"`
	Passed        int                `json:"passed"`
	Scenario      *string            `json:"scenario,omitempty"`
	SimulationId  string             `json:"simulation_id"`
	StartedAt     time.Time          `json:"started_at"`
	State         SimulationRunState `json:"state" doc:"A run passed only if every one of its conversations did. A conversation that never got as far as a ruling leaves the run errored rather than failed." enum:"running,passed,failed,cancelled,errored"`
}

func (*SimulationRun) TransformSchema(_ huma.Registry, schema *huma.Schema) *huma.Schema {
	schema.Properties["cases"].Format = ""
	schema.Properties["failed"].Format = ""
	schema.Properties["passed"].Format = ""
	return schema
}

// SimulationRunMode is the SimulationRunMode schema.
type SimulationRunMode string

// Defines values for SimulationRunMode.
const (
	SimulationRunModeAudio SimulationRunMode = "audio"
	SimulationRunModeText  SimulationRunMode = "text"
)

// Valid indicates whether the value is a known member of the SimulationRunMode enum.
func (e SimulationRunMode) Valid() bool {
	switch e {
	case SimulationRunModeAudio:
		return true
	case SimulationRunModeText:
		return true
	default:
		return false
	}
}

// SimulationRunState is the SimulationRunState schema.
type SimulationRunState string

// Defines values for SimulationRunState.
const (
	SimulationRunStateCancelled SimulationRunState = "cancelled"
	SimulationRunStateErrored   SimulationRunState = "errored"
	SimulationRunStateFailed    SimulationRunState = "failed"
	SimulationRunStatePassed    SimulationRunState = "passed"
	SimulationRunStateRunning   SimulationRunState = "running"
)

// Valid indicates whether the value is a known member of the SimulationRunState enum.
func (e SimulationRunState) Valid() bool {
	switch e {
	case SimulationRunStateCancelled:
		return true
	case SimulationRunStateErrored:
		return true
	case SimulationRunStateFailed:
		return true
	case SimulationRunStatePassed:
		return true
	case SimulationRunStateRunning:
		return true
	default:
		return false
	}
}
