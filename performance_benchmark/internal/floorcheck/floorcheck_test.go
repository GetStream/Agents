package floorcheck

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/GetStream/Vision-Agents/performance_benchmark/internal/rtc/audio"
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
	s.GreaterOrEqual(len(scenarios), 26)
}

func (s *FloorcheckSuite) TestAcousticMixerLoopsBackgroundSpeechAndLowpassesEcho() {
	m := NewAcousticMixer()
	bg := make([]int16, FrameSamples/2)
	for i := range bg {
		bg[i] = 16000
	}
	m.SetBackground(bg, -12)
	out := m.Mix(nil)
	s.Greater(FrameRMS(out), 0.1, "background talker at -12 dB must loop across the full frame")

	m.SetBackground(nil, 0)
	m.SetAcoustics(Acoustics{EchoDB: -6, EchoDelayMs: 20, EchoLowpass: true})
	alt := make([]int16, FrameSamples)
	for i := range alt {
		if i%2 == 0 {
			alt[i] = 20000
		} else {
			alt[i] = -20000
		}
	}
	m.FeedAgent(alt)
	filtered := m.Mix(nil)

	mFlat := NewAcousticMixer()
	mFlat.SetAcoustics(Acoustics{EchoDB: -6, EchoDelayMs: 20, EchoLowpass: false})
	mFlat.FeedAgent(alt)
	unfiltered := mFlat.Mix(nil)
	s.Less(FrameRMS(filtered), FrameRMS(unfiltered)*0.7, "echo lowpass filter must attenuate Nyquist energy")
}

func (s *FloorcheckSuite) TestEvaluateChecksAcousticEnvelopeAndForbiddenDecisions() {
	sc := Scenario{
		Name: "acoustic-checks",
		Steps: []Step{
			{
				ID:    "dictation",
				Speak: "four one five",
				Expect: Expect{
					NoPrematureAudio:   true,
					MaxAudioResponseMs: 1200,
					HeardAnyOf:         []string{"415", "four one five"},
					ResponseAnyOf:      []string{"415", "four one five"},
					ForbiddenDecisions: []string{"ignore"},
				},
			},
			{
				ID:    "barge_in",
				Speak: "Stop now.",
				Expect: Expect{
					MustInterrupt: true,
					MaxAudioCutMs: 800,
				},
			},
			{
				ID:        "pure_echo",
				SilenceMs: 2000,
				Expect: Expect{
					MustNotInterrupt: true,
					MustNotHear:      true,
				},
			},
		},
	}

	good := []TraceEvent{
		{AtMs: 1000, Kind: "step_start", Step: "dictation"},
		{AtMs: 1050, Kind: "caller_start", Step: "dictation"},
		{AtMs: 3000, Kind: "caller_end", Step: "dictation"},
		{AtMs: 3200, Kind: "heard", Text: "415"},
		{AtMs: 3400, Kind: "decision", Frame: map[string]any{"kind": "answer"}},
		{AtMs: 3900, Kind: "agent_audio_start"},
		{AtMs: 4100, Kind: "responded", Text: "Got it, 415."},
		{AtMs: 4500, Kind: "step_end", Step: "dictation"},

		{AtMs: 5000, Kind: "step_start", Step: "barge_in"},
		{AtMs: 5100, Kind: "caller_start", Step: "barge_in"},
		{AtMs: 5500, Kind: "interrupted"},
		{AtMs: 5700, Kind: "agent_audio_stop"},
		{AtMs: 5900, Kind: "caller_end", Step: "barge_in"},
		{AtMs: 6500, Kind: "step_end", Step: "barge_in"},

		{AtMs: 7000, Kind: "step_start", Step: "pure_echo"},
		{AtMs: 9000, Kind: "step_end", Step: "pure_echo"},
	}
	rep := Evaluate(sc, "c1", good)
	s.True(rep.Passed, "good acoustic trace must pass: %+v", rep)
	s.Equal(int64(900), rep.Steps[0].AudioResponseMs)
	s.Equal(int64(600), rep.Steps[1].AudioCutMs)

	// Premature agent audio mid-dictation + forbidden ignore + echo self-transcription must all fail.
	bad := append([]TraceEvent(nil), good...)
	bad = append(bad,
		TraceEvent{AtMs: 2000, Kind: "agent_audio_start"},
		TraceEvent{AtMs: 3450, Kind: "decision", Frame: map[string]any{"kind": "ignore"}},
		TraceEvent{AtMs: 7500, Kind: "heard", Text: "jet engines"},
	)
	badRep := Evaluate(sc, "c2", bad)
	s.False(badRep.Passed)
	s.True(badRep.Steps[0].PrematureAudio)
	s.False(badRep.Steps[0].Passed)
	s.False(badRep.Steps[2].Passed, "echo self-transcription must fail must_not_hear")
}

func (s *FloorcheckSuite) TestClipCacheOpenAIFallbackDoesNotPoisonElevenLabsCache() {
	dir := s.T().TempDir()
	cache := NewClipCache(dir, "")
	elKey := cache.CacheKey("caller_male", "hello world")
	oaKey := cache.providerCacheKey("openai", "gpt-4o-mini-tts", resolveOpenAIVoice("caller_male"), "hello world")
	s.NotEqual(elKey, oaKey, "OpenAI fallback must use a distinct cache key from ElevenLabs")

	// Seed an OpenAI-cached clip; a run with an ElevenLabs key set must NOT read the OpenAI entry as ElevenLabs.
	oaSamples := make([]int16, 8*FrameSamples)
	for i := range oaSamples {
		oaSamples[i] = 4000
	}
	s.Require().NoError(audio.WriteWAV(filepath.Join(dir, oaKey), audio.PCM{Rate: audio.Rate, Samples: oaSamples}))

	// OpenAI-only config reads the OpenAI cache cleanly without network.
	oaOnly := NewClipCache(dir, "")
	oaOnly.OpenAIKey = "sk-test"
	got, err := oaOnly.Load(context.Background(), "", "caller_male", "hello world")
	s.Require().NoError(err)
	s.NotEmpty(got)

	// Offline run with neither key must not mistake the OpenAI entry for an ElevenLabs cache hit.
	offline := NewClipCache(dir, "")
	_, err = offline.Load(context.Background(), "", "caller_male", "hello world")
	s.NoError(err, "offline run with no ElevenLabs file can still read cached OpenAI fallback")

	// Verify ElevenLabs file itself was never created/poisoned by the OpenAI clip.
	_, statErr := os.Stat(filepath.Join(dir, elKey))
	s.True(os.IsNotExist(statErr), "ElevenLabs cache path must remain untouched by OpenAI fallback")
}

func (s *FloorcheckSuite) TestTrimSilenceStripsDeadVendorPadding() {
	// 500ms lead silence + 200ms loud speech + 800ms dead trailing silence.
	samples := make([]int16, 75*FrameSamples)
	for i := 25 * FrameSamples; i < 35*FrameSamples; i++ {
		if i%2 == 0 {
			samples[i] = 6000
		} else {
			samples[i] = -6000
		}
	}
	trimmed := trimSilence(samples)
	// Expected: 40ms lead margin + 200ms loud + 40ms tail margin = 280ms (14 frames).
	s.Equal(14*FrameSamples, len(trimmed))
}

func (s *FloorcheckSuite) TestAcousticMixerPacketLossDeterministicAndBounded() {
	m1 := NewAcousticMixer()
	m2 := NewAcousticMixer()
	m1.SetAcoustics(Acoustics{PacketLossPct: 10})
	m2.SetAcoustics(Acoustics{PacketLossPct: 10})
	loud := make([]int16, FrameSamples)
	for i := range loud {
		loud[i] = 8000
	}
	dropped1, dropped2 := 0, 0
	for range 500 {
		f1 := m1.Mix(loud)
		f2 := m2.Mix(loud)
		s.Equal(f1, f2, "packet loss must be deterministic across runs")
		if FrameRMS(f1) == 0 {
			dropped1++
		}
		if FrameRMS(f2) == 0 {
			dropped2++
		}
	}
	s.Greater(dropped1, 15, "10%% packet loss should drop frames")
	s.Less(dropped1, 120, "10%% packet loss should not drop most frames")
	s.Equal(dropped1, dropped2)

	bad := Scenario{Name: "bad-loss", Steps: []Step{{ID: "s1", Speak: "hi", Acoustics: Acoustics{PacketLossPct: 60}}}}
	s.Error(bad.Validate())
}

func (s *FloorcheckSuite) TestEvaluateMaxInterrupts() {
	sc := Scenario{
		Name: "max-int",
		Steps: []Step{{
			ID:     "cut",
			Speak:  "stop",
			Expect: Expect{MustInterrupt: true, MaxInterrupts: 1},
		}},
	}
	okTrace := []TraceEvent{
		{AtMs: 100, Kind: "step_start", Step: "cut"},
		{AtMs: 200, Kind: "caller_start", Step: "cut"},
		{AtMs: 500, Kind: "interrupted"},
		{AtMs: 900, Kind: "step_end", Step: "cut"},
	}
	s.True(Evaluate(sc, "c1", okTrace).Passed)
	badTrace := append(append([]TraceEvent(nil), okTrace[:3]...),
		TraceEvent{AtMs: 650, Kind: "interrupted"},
		okTrace[3],
	)
	s.False(Evaluate(sc, "c2", badTrace).Passed)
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

func (f *fakeMedia) Send([]int16) error                 { return f.sendErr }
func (f *fakeMedia) Recv() <-chan transport.Frame       { return f.recv }
func (f *fakeMedia) WaitForAgent(context.Context) error { return nil }
func (f *fakeMedia) Dropped() int                       { return 0 }
func (f *fakeMedia) Close() error                       { return nil }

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

func (s *FloorcheckSuite) TestAcousticMixerPinkNoiseAndTimedRoomEvents() {
	// Pink noise must have strong lag-1 autocorrelation (1/f low-frequency dominance)
	// compared to white noise, at a comparable calibrated RMS.
	mWhite := NewAcousticMixer()
	mWhite.SetAcoustics(Acoustics{NoiseDB: -24, NoiseProfile: "white"})
	mPink := NewAcousticMixer()
	mPink.SetAcoustics(Acoustics{NoiseDB: -24, NoiseProfile: "pink"})

	var whiteAll, pinkAll []int16
	for range 50 {
		whiteAll = append(whiteAll, mWhite.Mix(nil)...)
		pinkAll = append(pinkAll, mPink.Mix(nil)...)
	}
	lag1 := func(samples []int16) float64 {
		var num, den float64
		for i := 1; i < len(samples); i++ {
			a, b := float64(samples[i-1]), float64(samples[i])
			num += a * b
			den += a * a
		}
		return num / den
	}
	s.Less(lag1(whiteAll), 0.15, "white noise must be nearly uncorrelated sample-to-sample")
	s.Greater(lag1(pinkAll), 0.55, "pink noise must concentrate energy at low frequencies")
	s.Greater(FrameRMS(pinkAll), 0.02, "-24 dB pink noise must remain audibly calibrated")

	// Timed RoomEvents must activate at StartFrame, overlap simultaneously, and stop cleanly.
	m := NewAcousticMixer()
	m.SetAcoustics(Acoustics{NoiseDB: -80})
	ev1 := make([]int16, 2*FrameSamples)
	ev2 := make([]int16, 2*FrameSamples)
	for i := range ev1 {
		ev1[i] = 10000
		ev2[i] = 10000
	}
	m.SetRoomEvents([]RoomEventSamples{
		{StartFrame: 1, Samples: ev1, Gain: 0.5},
		{StartFrame: 2, Samples: ev2, Gain: 0.5},
	})
	f0 := FrameRMS(m.Mix(nil)) // before either event
	f1 := FrameRMS(m.Mix(nil)) // only ev1
	f2 := FrameRMS(m.Mix(nil)) // ev1 + ev2 overlap
	f3 := FrameRMS(m.Mix(nil)) // only ev2
	f4 := FrameRMS(m.Mix(nil)) // after both finished
	s.Less(f0, 0.01)
	s.Greater(f1, 0.10)
	s.Greater(f2, f1*1.7, "overlapping room events must sum simultaneously")
	s.InDelta(f1, f3, 0.02)
	s.Less(f4, 0.01)
}

func (s *FloorcheckSuite) TestValidateRejectsInvalidNoiseProfileAndRoomEvent() {
	badProfile := Scenario{
		Name: "bad-profile",
		Steps: []Step{{
			ID:        "s1",
			SilenceMs: 200,
			Acoustics: Acoustics{NoiseProfile: "purple"},
		}},
	}
	s.Error(badProfile.Validate())

	badEvent := Scenario{
		Name: "bad-room-event",
		Steps: []Step{{
			ID:        "s1",
			SilenceMs: 200,
			Acoustics: Acoustics{RoomEvents: []RoomEvent{{AtMs: -10, Speak: "hi"}}},
		}},
	}
	s.Error(badEvent.Validate())

	emptyEvent := Scenario{
		Name: "empty-room-event",
		Steps: []Step{{
			ID:        "s1",
			SilenceMs: 200,
			Acoustics: Acoustics{RoomEvents: []RoomEvent{{AtMs: 100}}},
		}},
	}
	s.Error(emptyEvent.Validate())
}
