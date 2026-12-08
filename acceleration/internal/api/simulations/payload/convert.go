package payload

import (
	"strings"

	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// Stored maps what was asked for onto what is stored. The customer comes from the header
// rather than the body.
func (request SimulationRequest) Stored(customerID string) store.Simulation {
	simulation := store.Simulation{
		CustomerID:   customerID,
		Name:         strings.TrimSpace(request.Name),
		Mode:         store.SimulationText,
		ConfigID:     strings.TrimSpace(request.ConfigId),
		Scenario:     strings.TrimSpace(request.Scenario),
		Assertion:    strings.TrimSpace(request.Assertion),
		Variations:   value(request.Variations),
		JudgeTarget:  value(request.JudgeTarget),
		CallerTarget: value(request.CallerTarget),
		CallerTTS:    value(request.CallerTts),
		CallerSTT:    value(request.CallerStt),
		CallerVoice:  value(request.CallerVoice),
		MaxTurns:     value(request.MaxTurns),
		UserID:       strings.TrimSpace(value(request.UserId)),
	}
	if request.Mode != nil {
		simulation.Mode = string(*request.Mode)
	}
	if request.Tags != nil {
		simulation.Tags = *request.Tags
	}
	return simulation
}

// SimulationFromStore renders a simulation for the wire.
func SimulationFromStore(simulation store.Simulation) Simulation {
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
		UserId:       optional(simulation.UserID),
		CreatedAt:    simulation.CreatedAt,
		UpdatedAt:    &simulation.UpdatedAt,
	}
	if len(simulation.Tags) > 0 {
		tags := simulation.Tags
		rendered.Tags = &tags
	}
	return rendered
}

// SimulationRunFromStore renders a run, with its conversations when they were asked for.
func SimulationRunFromStore(run store.SimulationRun, cases []store.SimulationCase) SimulationRun {
	rendered := SimulationRun{
		Id:           run.ID,
		SimulationId: run.SimulationID,
		State:        SimulationRunState(run.State),
		Cases:        run.Cases,
		Passed:       run.Passed,
		Failed:       run.Failed,
		ConfigId:     optional(run.ConfigID),
		Scenario:     optional(run.Scenario),
		Assertion:    optional(run.Assertion),
		JudgeTarget:  optional(run.JudgeTarget),
		Error:        optional(run.Error),
		ErrorCode:    optional(run.ErrorCode),
		StartedAt:    run.StartedAt,
		FinishedAt:   run.FinishedAt,
	}
	if run.Mode != "" {
		mode := SimulationRunMode(run.Mode)
		rendered.Mode = &mode
	}
	if cases != nil {
		conversations := simulationCasesFromStore(cases)
		rendered.Conversations = &conversations
	}
	return rendered
}

// simulationCasesFromStore renders a run's conversations.
func simulationCasesFromStore(cases []store.SimulationCase) []SimulationCase {
	rendered := make([]SimulationCase, 0, len(cases))
	for _, kase := range cases {
		one := SimulationCase{
			Id:         kase.ID,
			Variation:  kase.Variation,
			Scenario:   kase.Scenario,
			State:      SimulationCaseState(kase.State),
			CallId:     optional(kase.CallID),
			Turns:      kase.Turns,
			Passed:     kase.Passed,
			Verdict:    optional(kase.Verdict),
			Score:      kase.Score,
			Error:      optional(kase.Error),
			ErrorCode:  optional(kase.ErrorCode),
			StartedAt:  kase.StartedAt,
			FinishedAt: kase.FinishedAt,
		}
		if kase.Ended != "" {
			ended := SimulationCaseEnded(kase.Ended)
			one.Ended = &ended
		}
		if len(kase.Transcript) > 0 {
			transcript := simulationLinesFromStore(kase.Transcript)
			one.Transcript = &transcript
		}
		rendered = append(rendered, one)
	}
	return rendered
}

func simulationLinesFromStore(lines []store.SimulationLine) []SimulationLine {
	rendered := make([]SimulationLine, 0, len(lines))
	for _, line := range lines {
		rendered = append(rendered, SimulationLine{
			Caller:   line.Caller,
			Text:     line.Text,
			Intended: optional(line.Intended),
			At:       &line.At,
		})
	}
	return rendered
}

// value reads an optional field, which the wire types carry as pointers.
func value[T any](pointer *T) T {
	if pointer == nil {
		var zero T
		return zero
	}
	return *pointer
}

// optional is nil for an empty text, which the wire leaves out.
func optional(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}
