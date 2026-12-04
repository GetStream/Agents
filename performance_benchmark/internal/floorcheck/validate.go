package floorcheck

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// TraceEvent is one timestamped entry written to events.jsonl during a scenario run.
// Both runner step markers (step_start, step_end, caller_start, caller_end) and
// structured router events (heard, responded, interrupted, decision, turn, error) use this format.
type TraceEvent struct {
	AtMs  int64          `json:"at_ms"`
	Kind  string         `json:"kind"`
	Step  string         `json:"step,omitempty"`
	Text  string         `json:"text,omitempty"`
	Frame map[string]any `json:"frame,omitempty"`
}

// AssertionResult is the pass/fail outcome of a single programmatic check.
type AssertionResult struct {
	Name    string `json:"name"`
	Passed  bool   `json:"passed"`
	Details string `json:"details,omitempty"`
}

// StepReport summarizes what happened during one step and whether all its assertions passed.
type StepReport struct {
	ID              string            `json:"id"`
	Passed          bool              `json:"passed"`
	StartMs         int64             `json:"start_ms"`
	EndMs           int64             `json:"end_ms"`
	Heard           []string          `json:"heard,omitempty"`
	Responded       []string          `json:"responded,omitempty"`
	Speaking        []string          `json:"speaking,omitempty"`
	Interrupts      int               `json:"interrupts"`
	FirstIntMs      int64             `json:"first_interrupt_ms,omitempty"`
	AudioCutMs      int64             `json:"audio_cut_ms,omitempty"`
	AudioResponseMs int64             `json:"audio_response_ms,omitempty"`
	PrematureAudio  bool              `json:"premature_audio,omitempty"`
	Decisions       []string          `json:"decisions,omitempty"`
	FloorChecks     int               `json:"floor_checks"`
	MaxRoundtripMs  float64           `json:"max_roundtrip_ms,omitempty"`
	Assertions      []AssertionResult `json:"assertions,omitempty"`
}

// ScenarioReport is the machine-readable report written to report.json for CI and replay.
type ScenarioReport struct {
	Name      string       `json:"name"`
	CallID    string       `json:"call_id,omitempty"`
	AudioPath string       `json:"audio_path,omitempty"`
	Passed    bool         `json:"passed"`
	Steps     []StepReport `json:"steps"`
}

// ReadTrace loads events.jsonl for offline replay validation.
func ReadTrace(path string) ([]TraceEvent, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var events []TraceEvent
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var ev TraceEvent
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			return nil, fmt.Errorf("decode trace event: %w", err)
		}
		events = append(events, ev)
	}
	return events, scanner.Err()
}

// Evaluate checks every step's programmatic assertions against the recorded event trace.
func Evaluate(sc Scenario, callID string, events []TraceEvent) ScenarioReport {
	report := ScenarioReport{
		Name:   sc.Name,
		CallID: callID,
		Passed: true,
	}

	starts := make(map[string]int64, len(sc.Steps))
	ends := make(map[string]int64, len(sc.Steps))
	callerStarts := make(map[string]int64, len(sc.Steps))
	callerEnds := make(map[string]int64, len(sc.Steps))
	var runErrors []string
	for _, ev := range events {
		switch ev.Kind {
		case "step_start":
			starts[ev.Step] = ev.AtMs
		case "step_end":
			ends[ev.Step] = ev.AtMs
		case "caller_start":
			if _, ok := callerStarts[ev.Step]; !ok {
				callerStarts[ev.Step] = ev.AtMs
			}
		case "caller_end":
			callerEnds[ev.Step] = ev.AtMs
		case "run_error":
			runErrors = append(runErrors, ev.Text)
		}
	}

	if len(runErrors) > 0 {
		report.Passed = false
		report.Steps = append(report.Steps, StepReport{
			ID:     "run",
			Passed: false,
			Assertions: []AssertionResult{{
				Name:    "run_error",
				Passed:  false,
				Details: strings.Join(runErrors, "; "),
			}},
		})
	}

	for _, step := range sc.Steps {
		startMs, hasStart := starts[step.ID]
		if !hasStart {
			report.Passed = false
			report.Steps = append(report.Steps, StepReport{
				ID:     step.ID,
				Passed: false,
				Assertions: []AssertionResult{{
					Name:    "step_start",
					Passed:  false,
					Details: "missing step_start marker in trace",
				}},
			})
			continue
		}
		endMs, hasEnd := ends[step.ID]
		if !hasEnd && len(events) > 0 {
			endMs = events[len(events)-1].AtMs
		}
		callerStartMs, hasCallerStart := callerStarts[step.ID]
		callerEndMs, hasCallerEnd := callerEnds[step.ID]
		sr := evaluateStep(step, startMs, endMs, callerStartMs, hasCallerStart, callerEndMs, hasCallerEnd, events)
		if !sr.Passed {
			report.Passed = false
		}
		report.Steps = append(report.Steps, sr)
	}
	return report
}

func evaluateStep(step Step, startMs, endMs, callerStartMs int64, hasCallerStart bool, callerEndMs int64, hasCallerEnd bool, events []TraceEvent) StepReport {
	sr := StepReport{
		ID:      step.ID,
		Passed:  true,
		StartMs: startMs,
		EndMs:   endMs,
	}

	var floorActive bool
	var preSpeechInterrupts int
	var postSpeechInterrupts int
	var hasAudioCut bool
	var hasAudioResponse bool
	for _, ev := range events {
		if ev.AtMs < startMs || ev.AtMs > endMs {
			continue
		}
		switch ev.Kind {
		case "heard":
			if strings.TrimSpace(ev.Text) != "" {
				sr.Heard = append(sr.Heard, ev.Text)
			}
		case "responded":
			if strings.TrimSpace(ev.Text) != "" {
				sr.Responded = append(sr.Responded, ev.Text)
			}
		case "speaking":
			if strings.TrimSpace(ev.Text) != "" {
				sr.Speaking = append(sr.Speaking, ev.Text)
			}
		case "interrupted":
			sr.Interrupts++
			if hasCallerStart && ev.AtMs < callerStartMs {
				preSpeechInterrupts++
			} else {
				postSpeechInterrupts++
				if postSpeechInterrupts == 1 {
					base := startMs
					if hasCallerStart {
						base = callerStartMs
					}
					sr.FirstIntMs = ev.AtMs - base
				}
			}
		case "agent_audio_stop":
			base := startMs
			if hasCallerStart {
				base = callerStartMs
			}
			if !hasAudioCut && ev.AtMs >= base {
				hasAudioCut = true
				sr.AudioCutMs = ev.AtMs - base
			}
		case "agent_audio_start":
			if hasCallerStart && hasCallerEnd && ev.AtMs > callerStartMs+100 && ev.AtMs < callerEndMs {
				sr.PrematureAudio = true
			}
			if hasCallerEnd && !hasAudioResponse && ev.AtMs >= callerEndMs {
				hasAudioResponse = true
				sr.AudioResponseMs = ev.AtMs - callerEndMs
			}
		case "decision":
			if kind, ok := ev.Frame["kind"].(string); ok && kind != "" {
				sr.Decisions = append(sr.Decisions, kind)
			}
		case "turn":
			if rt, ok := floatField(ev.Frame, "roundtrip_ms"); ok && rt > sr.MaxRoundtripMs {
				sr.MaxRoundtripMs = rt
			}
			if fcs, ok := ev.Frame["floor_checks"].([]any); ok && len(fcs) > 0 {
				sr.FloorChecks += len(fcs)
				floorActive = true
			}
		}
	}

	add := func(name string, ok bool, details string) {
		sr.Assertions = append(sr.Assertions, AssertionResult{Name: name, Passed: ok, Details: details})
		if !ok {
			sr.Passed = false
		}
	}

	exp := step.Expect
	if exp.MustInterrupt {
		add("must_interrupt", postSpeechInterrupts > 0, fmt.Sprintf("interrupts=%d pre_speech=%d", postSpeechInterrupts, preSpeechInterrupts))
	}
	if exp.MustNotInterrupt {
		add("must_not_interrupt", sr.Interrupts == 0, fmt.Sprintf("interrupts=%d", sr.Interrupts))
	}
	if exp.MaxInterrupts > 0 {
		add("max_interrupts", sr.Interrupts <= exp.MaxInterrupts, fmt.Sprintf("interrupts=%d limit=%d", sr.Interrupts, exp.MaxInterrupts))
	}
	if exp.MaxInterruptMs > 0 {
		ok := postSpeechInterrupts > 0 && sr.FirstIntMs <= int64(exp.MaxInterruptMs)
		add("max_interrupt_ms", ok, fmt.Sprintf("first_interrupt_ms=%d limit=%d pre_speech=%d", sr.FirstIntMs, exp.MaxInterruptMs, preSpeechInterrupts))
	}
	if exp.MaxAudioCutMs > 0 {
		ok := hasAudioCut && sr.AudioCutMs <= int64(exp.MaxAudioCutMs)
		add("max_audio_cut_ms", ok, fmt.Sprintf("audio_cut_ms=%d observed=%v limit=%d", sr.AudioCutMs, hasAudioCut, exp.MaxAudioCutMs))
	}
	if exp.NoPrematureAudio {
		add("no_premature_audio", !sr.PrematureAudio, fmt.Sprintf("premature_audio=%v", sr.PrematureAudio))
	}
	if exp.MaxAudioResponseMs > 0 {
		ok := hasAudioResponse && sr.AudioResponseMs <= int64(exp.MaxAudioResponseMs)
		add("max_audio_response_ms", ok, fmt.Sprintf("audio_response_ms=%d observed=%v limit=%d", sr.AudioResponseMs, hasAudioResponse, exp.MaxAudioResponseMs))
	}
	if exp.MustNotHear {
		add("must_not_hear", len(sr.Heard) == 0, fmt.Sprintf("heard=%q", sr.Heard))
	}

	allHeard := strings.ToLower(strings.Join(sr.Heard, " "))
	for _, needle := range exp.HeardContains {
		ok := strings.Contains(allHeard, strings.ToLower(needle))
		add("heard_contains:"+needle, ok, fmt.Sprintf("heard=%q", allHeard))
	}
	if len(exp.HeardAnyOf) > 0 {
		found := false
		for _, needle := range exp.HeardAnyOf {
			if strings.Contains(allHeard, strings.ToLower(needle)) {
				found = true
				break
			}
		}
		add("heard_any_of", found, fmt.Sprintf("want_any=%v heard=%q", exp.HeardAnyOf, allHeard))
	}
	for _, needle := range exp.HeardNotContains {
		ok := !strings.Contains(allHeard, strings.ToLower(needle))
		add("heard_not_contains:"+needle, ok, fmt.Sprintf("heard=%q", allHeard))
	}
	if exp.MaxHeardTurns > 0 {
		add("max_heard_turns", len(sr.Heard) <= exp.MaxHeardTurns,
			fmt.Sprintf("heard_turns=%d limit=%d", len(sr.Heard), exp.MaxHeardTurns))
	}

	spoken := append([]string(nil), sr.Responded...)
	spoken = append(spoken, sr.Speaking...)
	if exp.Responded {
		add("responded", len(spoken) > 0, fmt.Sprintf("responses=%d speaking=%d", len(sr.Responded), len(sr.Speaking)))
	}
	if exp.MustNotRespond {
		add("must_not_respond", len(spoken) == 0, fmt.Sprintf("responses=%q speaking=%q", sr.Responded, sr.Speaking))
	}
	allResp := strings.ToLower(strings.Join(spoken, " "))
	for _, needle := range exp.ResponseContains {
		ok := strings.Contains(allResp, strings.ToLower(needle))
		add("response_contains:"+needle, ok, fmt.Sprintf("responded=%q", allResp))
	}
	if len(exp.ResponseAnyOf) > 0 {
		found := false
		for _, needle := range exp.ResponseAnyOf {
			if strings.Contains(allResp, strings.ToLower(needle)) {
				found = true
				break
			}
		}
		add("response_any_of", found, fmt.Sprintf("want_any=%v responded=%q", exp.ResponseAnyOf, allResp))
	}
	for _, needle := range exp.ResponseNotContains {
		ok := !strings.Contains(allResp, strings.ToLower(needle))
		add("response_not_contains:"+needle, ok, fmt.Sprintf("responded=%q", allResp))
	}
	for _, want := range exp.DecisionKinds {
		found := false
		for _, got := range sr.Decisions {
			if got == want {
				found = true
				break
			}
		}
		add("decision_kind:"+want, found, fmt.Sprintf("decisions=%v", sr.Decisions))
	}
	for _, banned := range exp.ForbiddenDecisions {
		found := false
		for _, got := range sr.Decisions {
			if got == banned {
				found = true
				break
			}
		}
		add("forbidden_decision:"+banned, !found, fmt.Sprintf("decisions=%v", sr.Decisions))
	}
	if exp.FloorActive {
		add("floor_active", floorActive, fmt.Sprintf("floor_checks=%d", sr.FloorChecks))
	}
	if exp.MaxRoundtripMs > 0 {
		ok := sr.MaxRoundtripMs > 0 && sr.MaxRoundtripMs <= float64(exp.MaxRoundtripMs)
		add("max_roundtrip_ms", ok, fmt.Sprintf("max_roundtrip_ms=%.1f limit=%d", sr.MaxRoundtripMs, exp.MaxRoundtripMs))
	}

	return sr
}

func floatField(m map[string]any, key string) (float64, bool) {
	if m == nil {
		return 0, false
	}
	v, ok := m[key].(float64)
	return v, ok
}
