package controller

import (
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/simulations/payload"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// RunOf renders a run, with its conversations when they were asked for.
func RunOf(run store.SimulationRun, cases []store.SimulationCase) payload.SimulationRun {
	rendered := payload.SimulationRun{
		Id:           run.ID,
		SimulationId: run.SimulationID,
		State:        payload.SimulationRunState(run.State),
		Cases:        run.Cases,
		Passed:       run.Passed,
		Failed:       run.Failed,
		ConfigId:     optional(run.ConfigID),
		Scenario:     optional(run.Scenario),
		Assertion:    optional(run.Assertion),
		JudgeTarget:  optional(run.JudgeTarget),
		Error:        optional(run.Error),
		StartedAt:    run.StartedAt,
		FinishedAt:   run.FinishedAt,
	}
	if run.Mode != "" {
		mode := payload.SimulationRunMode(run.Mode)
		rendered.Mode = &mode
	}
	if cases != nil {
		conversations := casesOf(cases)
		rendered.Conversations = &conversations
	}
	return rendered
}

// casesOf renders a run's conversations.
func casesOf(cases []store.SimulationCase) []payload.SimulationCase {
	rendered := make([]payload.SimulationCase, 0, len(cases))
	for _, kase := range cases {
		one := payload.SimulationCase{
			Id:         kase.ID,
			Variation:  kase.Variation,
			Scenario:   kase.Scenario,
			State:      payload.SimulationCaseState(kase.State),
			CallId:     optional(kase.CallID),
			Turns:      kase.Turns,
			Passed:     kase.Passed,
			Verdict:    optional(kase.Verdict),
			Score:      kase.Score,
			Error:      optional(kase.Error),
			StartedAt:  kase.StartedAt,
			FinishedAt: kase.FinishedAt,
		}
		if kase.Ended != "" {
			ended := payload.SimulationCaseEnded(kase.Ended)
			one.Ended = &ended
		}
		if len(kase.Transcript) > 0 {
			transcript := linesOf(kase.Transcript)
			one.Transcript = &transcript
		}
		rendered = append(rendered, one)
	}
	return rendered
}

func linesOf(lines []store.SimulationLine) []payload.SimulationLine {
	rendered := make([]payload.SimulationLine, 0, len(lines))
	for _, line := range lines {
		rendered = append(rendered, payload.SimulationLine{
			Caller:   line.Caller,
			Text:     line.Text,
			Intended: optional(line.Intended),
			At:       &line.At,
		})
	}
	return rendered
}

// optional is nil for an empty text, which the wire leaves out.
func optional(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}
