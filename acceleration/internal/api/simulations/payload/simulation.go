// Package payload holds the wire types of the simulation operations, and how they are
// read from and written to the store.
package payload

import (
	"context"
	"fmt"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/fielderr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/schema"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
)

const (
	// maxSimulationVariations and maxSimulationTurns match store's simulation bounds so an
	// out-of-range request is refused before touching the database.
	maxSimulationVariations = 10
	maxSimulationTurns      = 200
)

type ListSimulationsInput struct{}

type ListSimulationsOutput struct {
	Body []Simulation `nullable:"false"`
}

type CreateSimulationInput struct {
	Body SimulationRequest
}

// Validate forwards body validation to SimulationRequest, scoping field paths under "body".
func (in *CreateSimulationInput) Validate(ctx context.Context) error {
	return fielderr.Prefix("body", in.Body.Validate(ctx))
}

type CreateSimulationOutput struct {
	Body Simulation
}

type GetSimulationInput struct {
	Id string `path:"id" doc:"The resource, as returned when it was created."`
}

type GetSimulationOutput struct {
	Body Simulation
}

type UpdateSimulationInput struct {
	Id   string `path:"id" doc:"The resource, as returned when it was created."`
	Body SimulationRequest
}

// Validate forwards body validation to SimulationRequest, scoping field paths under "body".
func (in *UpdateSimulationInput) Validate(ctx context.Context) error {
	return fielderr.Prefix("body", in.Body.Validate(ctx))
}

type UpdateSimulationOutput struct {
	Body Simulation
}

type DeleteSimulationInput struct {
	Id string `path:"id" doc:"The resource, as returned when it was created."`
}

type DeleteSimulationOutput struct{}

type RunSimulationInput struct {
	Id string `path:"id" doc:"The resource, as returned when it was created."`
}

type RunSimulationOutput struct {
	Body SimulationRun
}

type ListSimulationRunsInput struct {
	SimulationId schema.OptionalParam[string]                        `query:"simulation_id"`
	State        schema.OptionalParam[ListSimulationRunsParamsState] `query:"state" enum:"running,passed,failed,cancelled,errored"`
	Limit        schema.OptionalParam[int]                           `query:"limit" doc:"Up to 500. Omitted is 50." minimum:"1" maximum:"500"`
}

type ListSimulationRunsOutput struct {
	Body []SimulationRun `nullable:"false"`
}

type GetSimulationRunInput struct {
	Id string `path:"id" doc:"The resource, as returned when it was created."`
}

type GetSimulationRunOutput struct {
	Body SimulationRun
}

type CancelSimulationRunInput struct {
	Id string `path:"id" doc:"The resource, as returned when it was created."`
}

type CancelSimulationRunOutput struct {
	Body SimulationRun
}

// Simulation is the Simulation schema.
type Simulation struct {
	Assertion    string             `json:"assertion"`
	CallerStt    *string            `json:"caller_stt,omitempty"`
	CallerTarget *string            `json:"caller_target,omitempty"`
	CallerTts    *string            `json:"caller_tts,omitempty"`
	CallerVoice  *string            `json:"caller_voice,omitempty"`
	ConfigId     string             `json:"config_id"`
	CreatedAt    time.Time          `json:"created_at"`
	Id           string             `json:"id"`
	JudgeTarget  *string            `json:"judge_target,omitempty"`
	MaxTurns     int                `json:"max_turns"`
	Mode         SimulationMode     `json:"mode" enum:"text,audio"`
	Name         string             `json:"name"`
	Scenario     string             `json:"scenario"`
	Tags         *map[string]string `json:"tags,omitempty"`
	UpdatedAt    *time.Time         `json:"updated_at,omitempty"`
	Variations   int                `json:"variations"`
}

func (*Simulation) TransformSchema(_ huma.Registry, schema *huma.Schema) *huma.Schema {
	schema.Properties["max_turns"].Format = ""
	schema.Properties["variations"].Format = ""
	return schema
}

// SimulationRequest is the SimulationRequest schema.
type SimulationRequest struct {
	Assertion    string                 `json:"assertion" doc:"What has to be true at the end for the run to have passed."`
	CallerStt    *string                `json:"caller_stt,omitempty" doc:"How the caller hears the agent. Audio simulations only."`
	CallerTarget *string                `json:"caller_target,omitempty" doc:"The model that plays the caller. Empty takes llm-scenario-runner, the deployment's fast-tier default."`
	CallerTts    *string                `json:"caller_tts,omitempty" doc:"How the caller speaks. Audio simulations only."`
	CallerVoice  *string                `json:"caller_voice,omitempty" doc:"The voice the caller speaks in. Audio simulations only."`
	ConfigId     string                 `json:"config_id" doc:"The agent being tested."`
	JudgeTarget  *string                `json:"judge_target,omitempty" doc:"The model that rules on the conversations, named the way any other routing target is. Empty takes llm-judge, the deployment's quality-tier default, since nobody is waiting for it."`
	MaxTurns     *int                   `json:"max_turns,omitempty" doc:"How many times the caller may speak, up to two hundred. It is what stops a caller that never decides it is finished. Twelve when left out."`
	Mode         *SimulationRequestMode `json:"mode,omitempty" doc:"Text hands the agent the words, which tests everything between hearing and answering. Audio generates speech and runs the whole pipeline, so what is judged is what a caller would actually have heard. Text when left out." enum:"text,audio"`
	Name         string                 `json:"name"`
	Scenario     string                 `json:"scenario" doc:"What to ask, in your own words and over as many turns as it takes. This is a brief for the caller rather than a script, so it may describe things that depend on what the agent says back."`
	Tags         *map[string]string     `json:"tags,omitempty"`
	Variations   *int                   `json:"variations,omitempty" doc:"How many ways of asking the same thing one run tries, up to ten. The scenario as written is always the first of them, and one is what left out means."`
}

func (*SimulationRequest) TransformSchema(_ huma.Registry, schema *huma.Schema) *huma.Schema {
	schema.Properties["max_turns"].Format = ""
	schema.Properties["variations"].Format = ""
	return schema
}

// Validate refuses a simulation that cannot be run, before anything is stored. A text of only
// spaces counts as blank, because Stored trims it. Whether config_id names an agent config
// is left to the handler, since only the store can say.
func (r *SimulationRequest) Validate(_ context.Context) error {
	var tags, variations, maxTurns *fielderr.Error
	if r.Tags != nil {
		if err := routing.Tags(*r.Tags).Validate(); err != nil {
			tags = fielderr.Invalid("tags", err.Error(), nil)
		}
	}
	if r.Variations != nil && (*r.Variations < 0 || *r.Variations > maxSimulationVariations) {
		variations = fielderr.Invalid("variations",
			fmt.Sprintf("variations is not between 1 and %d", maxSimulationVariations), *r.Variations)
	}
	if r.MaxTurns != nil && (*r.MaxTurns < 0 || *r.MaxTurns > maxSimulationTurns) {
		maxTurns = fielderr.Invalid("max_turns",
			fmt.Sprintf("max_turns is not between 1 and %d", maxSimulationTurns), *r.MaxTurns)
	}
	return fielderr.List(
		fielderr.Blank("name", r.Name, "a simulation needs a name"),
		fielderr.Blank("config_id", r.ConfigId, "a simulation needs an agent to run against"),
		fielderr.Blank("scenario", r.Scenario, "a simulation needs something to ask"),
		fielderr.Blank("assertion", r.Assertion, "a simulation needs something to check"),
		variations,
		maxTurns,
		tags,
	).Err()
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

// SimulationRequestMode is the SimulationRequestMode schema.
type SimulationRequestMode string

// Defines values for SimulationRequestMode.
const (
	SimulationRequestModeAudio SimulationRequestMode = "audio"
	SimulationRequestModeText  SimulationRequestMode = "text"
)

// Valid indicates whether the value is a known member of the SimulationRequestMode enum.
func (e SimulationRequestMode) Valid() bool {
	switch e {
	case SimulationRequestModeAudio:
		return true
	case SimulationRequestModeText:
		return true
	default:
		return false
	}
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
