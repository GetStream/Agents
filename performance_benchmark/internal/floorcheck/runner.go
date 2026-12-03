package floorcheck

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"github.com/GetStream/Vision-Agents/performance_benchmark/internal/rtc/audio"
	"github.com/GetStream/Vision-Agents/performance_benchmark/internal/rtc/streamrtc"
	"github.com/GetStream/Vision-Agents/performance_benchmark/internal/rtc/transport"
	"github.com/GetStream/Vision-Agents/sdks/go/agents"
	"github.com/GetStream/Vision-Agents/sdks/go/stream"
)

const (
	voiceRMSThreshold = 0.015
	agentQuietGap     = 700 * time.Millisecond
	frameDuration     = 20 * time.Millisecond
)

// RunOptions configures a live WebRTC scenario execution.
type RunOptions struct {
	OutDir        string
	Cache         *ClipCache
	WriteMP3      bool
	STTOverride   string
	LLMOverride   string
	TTSOverride   string
	APIKey        string
	APISecret     string
	Logger        *slog.Logger
}

// Run executes a single Scenario over real WebRTC against the router pointed to by
// STREAM_ACCELERATION_URL, saves call_stereo.wav, events.jsonl, and report.json under
// OutDir/<scenario.Name>/, and returns the evaluated ScenarioReport.
func Run(ctx context.Context, sc Scenario, opts RunOptions) (ScenarioReport, error) {
	if err := sc.Validate(); err != nil {
		return ScenarioReport{}, err
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	}

	// Pre-resolve every audio clip before joining the call so TTS synthesis latency
	// never skews real-time conversation timing.
	clips := make(map[string][][]int16, len(sc.Steps))
	for _, step := range sc.Steps {
		if len(step.Segments) > 0 {
			segs := make([][]int16, len(step.Segments))
			for i, seg := range step.Segments {
				voice := seg.Voice
				if voice == "" {
					voice = step.Voice
				}
				samples, err := opts.Cache.Load(ctx, seg.ClipFile, voice, seg.Speak)
				if err != nil {
					return ScenarioReport{}, fmt.Errorf("step %q segment %d: %w", step.ID, i, err)
				}
				segs[i] = samples
			}
			clips[step.ID] = segs
		} else if step.Speak != "" || step.ClipFile != "" {
			samples, err := opts.Cache.Load(ctx, step.ClipFile, step.Voice, step.Speak)
			if err != nil {
				return ScenarioReport{}, fmt.Errorf("step %q: %w", step.ID, err)
			}
			clips[step.ID] = [][]int16{samples}
		}
	}

	sttTarget := firstNonEmpty(opts.STTOverride, sc.Agent.STT, "en-high-accuracy")
	llmTarget := firstNonEmpty(opts.LLMOverride, sc.Agent.LLM, "deepseek/DeepSeek-V4.1-Flash")
	ttsTarget := firstNonEmpty(opts.TTSOverride, sc.Agent.TTS, "en-low-latency")
	instructions := firstNonEmpty(sc.Agent.Instructions, "You are a warm, natural voice assistant. Keep answers clear and conversational.")
	greeting := firstNonEmpty(sc.Agent.Greeting, "Hey! Ready whenever you are.")

	agentID := fmt.Sprintf("floorcheck-%d", time.Now().UnixNano()%1_000_000)
	ag, err := agents.New(agents.Options{
		Name:         "floorcheck",
		UserID:       agentID,
		Instructions: instructions,
		LLM: stream.Accelerated(stream.Config{
			STT:      sttTarget,
			LLM:      llmTarget,
			TTS:      ttsTarget,
			Greeting: greeting,
			Logger:   logger,
		}),
		Logger: logger,
	})
	if err != nil {
		return ScenarioReport{}, fmt.Errorf("create agent: %w", err)
	}

	t0 := time.Now()
	sess, err := ag.Join(ctx, agents.SessionOptions{Incognito: true})
	if err != nil {
		return ScenarioReport{}, fmt.Errorf("agent join: %w", err)
	}
	defer sess.Close(context.WithoutCancel(ctx))

	var traceMu sync.Mutex
	var events []TraceEvent
	recordEvent := func(ev TraceEvent) {
		traceMu.Lock()
		events = append(events, ev)
		traceMu.Unlock()
	}

	eventsDone := make(chan struct{})
	go func() {
		defer close(eventsDone)
		for ev := range sess.Events() {
			raw, err := json.Marshal(ev)
			if err != nil {
				continue
			}
			var decoded struct {
				Kind  string         `json:"Kind"`
				Text  string         `json:"Text"`
				Frame map[string]any `json:"Frame"`
			}
			if err := json.Unmarshal(raw, &decoded); err != nil {
				continue
			}
			recordEvent(TraceEvent{
				AtMs:  time.Since(t0).Milliseconds(),
				Kind:  decoded.Kind,
				Text:  decoded.Text,
				Frame: decoded.Frame,
			})
		}
	}()

	call := sess.Call()
	peer, err := streamrtc.Join(ctx, streamrtc.Options{
		APIKey:    firstNonEmpty(opts.APIKey, os.Getenv("STREAM_API_KEY")),
		APISecret: firstNonEmpty(opts.APISecret, os.Getenv("STREAM_API_SECRET")),
		CallType:  call.Type,
		CallID:    call.ID,
		UserID:    "floorcheck-caller",
		Logger:    logger,
	})
	if err != nil {
		return ScenarioReport{}, fmt.Errorf("streamrtc join: %w", err)
	}
	defer peer.Close()

	p := &player{
		peer:   peer,
		mixer:  NewAcousticMixer(),
		t0:     t0,
		ticker: time.NewTicker(frameDuration),
	}
	defer p.ticker.Stop()

	// Wait for greeting to play and finish cleanly.
	p.waitForAgentSpeech(10 * time.Second)
	p.waitForAgentQuiet(10 * time.Second)
	_ = p.sendSilence(500 * time.Millisecond)

	for _, step := range sc.Steps {
		if step.WaitAgentQuiet {
			p.waitForAgentQuiet(durationOr(step.MaxWaitMs, 15*time.Second))
		}
		if step.AfterAgentSpeechMs > 0 {
			if !p.isSpeaking() {
				p.waitForAgentSpeech(durationOr(step.MaxWaitMs, 12*time.Second))
			}
			_ = p.sendSilence(time.Duration(step.AfterAgentSpeechMs) * time.Millisecond)
		}
		if step.DelayMs > 0 {
			_ = p.sendSilence(time.Duration(step.DelayMs) * time.Millisecond)
		}

		p.mixer.SetAcoustics(step.Acoustics)
		recordEvent(TraceEvent{AtMs: time.Since(t0).Milliseconds(), Kind: "step_start", Step: step.ID})

		if step.SilenceMs > 0 {
			_ = p.sendSilence(time.Duration(step.SilenceMs) * time.Millisecond)
		} else if len(step.Segments) > 0 {
			for i, seg := range step.Segments {
				recordEvent(TraceEvent{AtMs: time.Since(t0).Milliseconds(), Kind: "caller_start", Step: step.ID, Text: seg.Speak})
				_ = p.speak(clips[step.ID][i])
				recordEvent(TraceEvent{AtMs: time.Since(t0).Milliseconds(), Kind: "caller_end", Step: step.ID})
				if seg.PauseAfterMs > 0 {
					_ = p.sendSilence(time.Duration(seg.PauseAfterMs) * time.Millisecond)
				}
			}
		} else {
			recordEvent(TraceEvent{AtMs: time.Since(t0).Milliseconds(), Kind: "caller_start", Step: step.ID, Text: step.Speak})
			_ = p.speak(clips[step.ID][0])
			recordEvent(TraceEvent{AtMs: time.Since(t0).Milliseconds(), Kind: "caller_end", Step: step.ID})
		}

		if step.WaitResponseAfter {
			p.waitForAgentSpeech(durationOr(step.MaxWaitMs, 12*time.Second))
		}
		if step.WaitQuietAfter {
			p.waitForAgentQuiet(durationOr(step.MaxWaitMs, 30*time.Second))
			// Let the router flush the completed turn metrics (floor_checks, roundtrip_ms) before closing the step window.
			_ = p.sendSilence(350 * time.Millisecond)
		}
		if step.ObserveAfterMs > 0 {
			_ = p.sendSilence(time.Duration(step.ObserveAfterMs) * time.Millisecond)
		}

		recordEvent(TraceEvent{AtMs: time.Since(t0).Milliseconds(), Kind: "step_end", Step: step.ID})
	}

	// Give final turn metrics a brief beat to flush before closing.
	_ = p.sendSilence(600 * time.Millisecond)
	_ = sess.Close(context.WithoutCancel(ctx))
	select {
	case <-eventsDone:
	case <-time.After(3 * time.Second):
	}

	traceMu.Lock()
	traceCopy := append([]TraceEvent(nil), events...)
	traceMu.Unlock()

	report := Evaluate(sc, call.ID, traceCopy)

	if opts.OutDir != "" {
		dir := filepath.Join(opts.OutDir, sc.Name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return report, err
		}
		wavPath := filepath.Join(dir, "call_stereo.wav")
		if err := audio.WriteStereoWAV(wavPath, audio.Rate, p.left, p.right); err != nil {
			return report, fmt.Errorf("write stereo wav: %w", err)
		}
		report.AudioPath = wavPath
		if opts.WriteMP3 {
			mp3Path := filepath.Join(dir, "call_stereo.mp3")
			if err := exec.Command("ffmpeg", "-y", "-i", wavPath, "-b:a", "128k", mp3Path).Run(); err == nil {
				report.AudioPath = mp3Path
			}
		}
		if err := writeTrace(filepath.Join(dir, "events.jsonl"), traceCopy); err != nil {
			return report, fmt.Errorf("write trace: %w", err)
		}
		if err := writeJSON(filepath.Join(dir, "report.json"), report); err != nil {
			return report, fmt.Errorf("write report: %w", err)
		}
		if err := writeJSON(filepath.Join(dir, "scenario.json"), sc); err != nil {
			return report, fmt.Errorf("write scenario snapshot: %w", err)
		}
	}
	return report, nil
}

type player struct {
	peer     transport.Media
	mixer    *AcousticMixer
	t0       time.Time
	ticker   *time.Ticker
	left     []int16
	right    []int16
	speaking bool
	lastLoud time.Time
}

func (p *player) step(dryCaller []int16) (bool, error) {
	<-p.ticker.C
	mixed := p.mixer.Mix(dryCaller)
	if err := p.peer.Send(mixed); err != nil {
		return false, err
	}
	agentFrame := make([]int16, FrameSamples)
	loud := false
	for {
		select {
		case af := <-p.peer.Recv():
			agentFrame = af.PCM
			if FrameRMS(af.PCM) > voiceRMSThreshold {
				loud = true
			}
		default:
			p.mixer.FeedAgent(agentFrame)
			now := time.Now()
			if loud {
				p.speaking = true
				p.lastLoud = now
			} else if p.speaking && now.Sub(p.lastLoud) >= agentQuietGap {
				p.speaking = false
			}
			p.left = append(p.left, mixed...)
			if len(agentFrame) < FrameSamples {
				padded := make([]int16, FrameSamples)
				copy(padded, agentFrame)
				agentFrame = padded
			}
			p.right = append(p.right, agentFrame[:FrameSamples]...)
			return loud, nil
		}
	}
}

func (p *player) isSpeaking() bool { return p.speaking }

func (p *player) sendSilence(d time.Duration) error {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if _, err := p.step(nil); err != nil {
			return err
		}
	}
	return nil
}

func (p *player) speak(samples []int16) error {
	for off := 0; off < len(samples); off += FrameSamples {
		end := min(off+FrameSamples, len(samples))
		if _, err := p.step(samples[off:end]); err != nil {
			return err
		}
	}
	return nil
}

func (p *player) waitForAgentSpeech(timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		loud, err := p.step(nil)
		if err != nil {
			return false
		}
		if loud {
			return true
		}
	}
	return false
}

func (p *player) waitForAgentQuiet(timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if _, err := p.step(nil); err != nil {
			return false
		}
		if !p.speaking && !p.lastLoud.IsZero() && time.Since(p.lastLoud) >= agentQuietGap {
			return true
		}
	}
	return false
}

func writeTrace(path string, events []TraceEvent) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	for _, ev := range events {
		if err := enc.Encode(ev); err != nil {
			return err
		}
	}
	return nil
}

func writeJSON(path string, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o644)
}

func durationOr(ms int, fallback time.Duration) time.Duration {
	if ms > 0 {
		return time.Duration(ms) * time.Millisecond
	}
	return fallback
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
