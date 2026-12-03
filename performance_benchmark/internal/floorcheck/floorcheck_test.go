package floorcheck

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/GetStream/Vision-Agents/performance_benchmark/internal/rtc/transport"
	"github.com/stretchr/testify/suite"
)

type FloorcheckSuite struct {
	suite.Suite
}

func TestFloorcheckSuite(t *testing.T) {
	suite.Run(t, new(FloorcheckSuite))
}

func (s *FloorcheckSuite) TestLoadScenarioRejectsUnknownFieldsAndContradictoryExpectations() {
	dir := s.T().TempDir()
	bad := filepath.Join(dir, "bad.yaml")
	s.Require().NoError(os.WriteFile(bad, []byte(`
name: bad
steps:
  - id: s1
    speak: "hello"
    expect:
      must_interrupt: true
      must_not_interrupt: true
`), 0o644))
	_, err := LoadScenario(bad)
	s.Error(err, "contradictory interrupt assertions must be rejected")

	unknown := filepath.Join(dir, "unknown.yaml")
	s.Require().NoError(os.WriteFile(unknown, []byte(`
name: unknown
bogus_key: 123
steps:
  - id: s1
    speak: "hello"
`), 0o644))
	_, err = LoadScenario(unknown)
	s.Error(err, "unknown YAML fields must be rejected")
}

func (s *FloorcheckSuite) TestAcousticMixerInjectsNoiseAndDelayedSpeakerphoneEcho() {
	m := NewAcousticMixer()
	m.SetAcoustics(Acoustics{NoiseDB: -28, EchoDB: -16, EchoDelayMs: 60})

	loudAgent := make([]int16, FrameSamples)
	for i := range loudAgent {
		loudAgent[i] = 20000
	}
	// First 3 frames (60 ms) fill the delay buffer; 4th frame must contain delayed echo.
	var quietRMS, echoRMS float64
	for i := range 4 {
		out := m.Mix(nil)
		if i == 0 {
			quietRMS = FrameRMS(out)
		}
		if i == 3 {
			echoRMS = FrameRMS(out)
		}
		m.FeedAgent(loudAgent)
	}
	s.Greater(quietRMS, 0.01, "-28 dB noise floor must be audible")
	s.Greater(echoRMS, quietRMS*2, "delayed -16 dB speakerphone echo must appear after 60 ms")
}

func (s *FloorcheckSuite) TestClipCacheKeyIsDeterministicAcrossCalls() {
	cache := NewClipCache(s.T().TempDir(), "")
	k1 := cache.CacheKey("caller_male", "[coughs] [clears throat] uh-huh.")
	k2 := cache.CacheKey("caller_male", "[coughs] [clears throat] uh-huh.")
	k3 := cache.CacheKey("bg_female", "[coughs] [clears throat] uh-huh.")
	s.Equal(k1, k2)
	s.NotEqual(k1, k3)
}

func (s *FloorcheckSuite) TestEvaluatePassesBackchannelIgnoreAndCatchesFalseInterrupt() {
	sc := Scenario{
		Name: "backchannel-and-pivot",
		Steps: []Step{
			{
				ID:    "cough_ignore",
				Speak: "[coughs] uh-huh.",
				Expect: Expect{
					MustNotInterrupt: true,
					DecisionKinds:    []string{"ignore"},
				},
			},
			{
				ID:    "pivot_stop",
				Speak: "Wait, skip the chemistry.",
				Expect: Expect{
					MustInterrupt:    true,
					MaxInterruptMs:   1500,
					HeardContains:    []string{"chemistry"},
					Responded:        true,
					ResponseContains: []string{"big picture"},
					FloorActive:      true,
				},
			},
		},
	}

	goodTrace := []TraceEvent{
		{AtMs: 1000, Kind: "step_start", Step: "cough_ignore"},
		{AtMs: 1100, Kind: "caller_start", Step: "cough_ignore"},
		{AtMs: 1800, Kind: "decision", Frame: map[string]any{"kind": "ignore"}},
		{AtMs: 2500, Kind: "step_end", Step: "cough_ignore"},
		{AtMs: 3000, Kind: "step_start", Step: "pivot_stop"},
		{AtMs: 3100, Kind: "caller_start", Step: "pivot_stop"},
		{AtMs: 3900, Kind: "interrupted"},
		{AtMs: 4500, Kind: "heard", Text: "Wait, skip the chemistry."},
		{AtMs: 5100, Kind: "responded", Text: "Here is the big picture."},
		{AtMs: 5200, Kind: "turn", Frame: map[string]any{"roundtrip_ms": 850.0, "floor_checks": []any{map[string]any{"kind": "pause"}}}},
		{AtMs: 5500, Kind: "step_end", Step: "pivot_stop"},
	}
	report := Evaluate(sc, "call-1", goodTrace)
	s.True(report.Passed, "expected good trace to pass: %+v", report)

	// Regression: cough falsely interrupts the agent -> must fail programmatic validation.
	badTrace := append([]TraceEvent(nil), goodTrace...)
	badTrace = append(badTrace, TraceEvent{AtMs: 1700, Kind: "interrupted"})
	badReport := Evaluate(sc, "call-2", badTrace)
	s.False(badReport.Passed)
	s.False(badReport.Steps[0].Passed, "false interrupt during backchannel must fail cough_ignore")
}

func (s *FloorcheckSuite) TestCommittedScenariosLoadAndValidate() {
	scenarios, err := LoadDir(filepath.Join("..", "..", "scenarios"), "")
	s.Require().NoError(err)
	s.GreaterOrEqual(len(scenarios), 8)
}

func (s *FloorcheckSuite) TestEvaluateFailsWhenStepStartMarkerIsMissing() {
	sc := Scenario{
		Name: "missing-marker",
		Steps: []Step{
			{
				ID:     "never_started",
				Speak:  "hello",
				Expect: Expect{MustNotInterrupt: true},
			},
		},
	}
	report := Evaluate(sc, "call-missing", []TraceEvent{
		{AtMs: 500, Kind: "heard", Text: "something else"},
	})
	s.False(report.Passed)
	s.Require().Len(report.Steps, 1)
	s.False(report.Steps[0].Passed)
	s.Require().Len(report.Steps[0].Assertions, 1)
	s.Equal("step_start", report.Steps[0].Assertions[0].Name)
}

func (s *FloorcheckSuite) TestEvaluateRejectsPreSpeechInterruptAsZeroLatency() {
	sc := Scenario{
		Name: "pre-speech-int",
		Steps: []Step{
			{
				ID:    "barge_in",
				Speak: "Wait, stop.",
				Expect: Expect{
					MustInterrupt:  true,
					MaxInterruptMs: 1500,
				},
			},
		},
	}
	trace := []TraceEvent{
		{AtMs: 1000, Kind: "step_start", Step: "barge_in"},
		{AtMs: 1100, Kind: "interrupted"},
		{AtMs: 1500, Kind: "caller_start", Step: "barge_in"},
		{AtMs: 2500, Kind: "step_end", Step: "barge_in"},
	}
	report := Evaluate(sc, "call-pre", trace)
	s.False(report.Passed)
	s.False(report.Steps[0].Passed, "interrupt before caller_start must not satisfy must_interrupt/max_interrupt_ms")
}

func (s *FloorcheckSuite) TestEvaluateFailsWhenTraceHasRunError() {
	sc := Scenario{
		Name: "errored-run",
		Steps: []Step{
			{
				ID:     "quiet_step",
				Speak:  "hello",
				Expect: Expect{MustNotInterrupt: true},
			},
		},
	}
	trace := []TraceEvent{
		{AtMs: 1000, Kind: "step_start", Step: "quiet_step"},
		{AtMs: 1200, Kind: "step_end", Step: "quiet_step"},
		{AtMs: 1300, Kind: "run_error", Text: "timed out waiting for agent quiet"},
	}
	report := Evaluate(sc, "call-err", trace)
	s.False(report.Passed, "replay must fail when trace contains a run_error event")
	s.Equal("run_error", report.Steps[0].Assertions[0].Name)
}

type fakeMedia struct {
	recv    chan transport.Frame
	sendErr error
}

func (f *fakeMedia) Send([]int16) error               { return f.sendErr }
func (f *fakeMedia) Recv() <-chan transport.Frame     { return f.recv }
func (f *fakeMedia) WaitForAgent(context.Context) error { return nil }
func (f *fakeMedia) Dropped() int                     { return 0 }
func (f *fakeMedia) Close() error                     { return nil }

func (s *FloorcheckSuite) TestPlayerPreservesBurstInboundFramesAndPropagatesErrors() {
	fm := &fakeMedia{recv: make(chan transport.Frame, 8)}
	for i := int16(1); i <= 3; i++ {
		pcm := make([]int16, FrameSamples)
		for j := range pcm {
			pcm[j] = i * 5000
		}
		fm.recv <- transport.Frame{PCM: pcm}
	}

	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	p := &player{
		ctx:    context.Background(),
		peer:   fm,
		mixer:  NewAcousticMixer(),
		t0:     time.Now(),
		ticker: ticker,
	}

	for range 3 {
		loud, err := p.step(nil)
		s.Require().NoError(err)
		s.True(loud)
	}
	s.Equal(3*FrameSamples, len(p.left))
	s.Equal(3*FrameSamples, len(p.right))
	s.Equal(int16(5000), p.right[0])
	s.Equal(int16(10000), p.right[FrameSamples])
	s.Equal(int16(15000), p.right[2*FrameSamples])

	// Send error must propagate immediately.
	fm.sendErr = errors.New("webrtc closed")
	_, err := p.step(nil)
	s.ErrorContains(err, "webrtc closed")

	// Cancelled context must fail step immediately.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	fm.sendErr = nil
	p.ctx = ctx
	_, err = p.step(nil)
	s.ErrorIs(err, context.Canceled)
}
