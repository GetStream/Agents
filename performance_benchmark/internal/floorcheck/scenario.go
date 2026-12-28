// Package floorcheck runs reproducible, programmatic end-to-end voice-loop and
// floor-control scenarios over real WebRTC audio and validates outcomes against
// structured router events.
package floorcheck

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// Scenario is a declarative, replayable voice conversation test case.
type Scenario struct {
	Name             string      `yaml:"name" json:"name"`
	Description      string      `yaml:"description,omitempty" json:"description,omitempty"`
	SkipGreetingWait bool        `yaml:"skip_greeting_wait,omitempty" json:"skip_greeting_wait,omitempty"`
	Agent            AgentConfig `yaml:"agent" json:"agent"`
	Steps            []Step      `yaml:"steps" json:"steps"`
}

// AgentConfig configures the agent under test. CLI flags may override STT/LLM/TTS.
type AgentConfig struct {
	Instructions string `yaml:"instructions,omitempty" json:"instructions,omitempty"`
	Greeting     string `yaml:"greeting,omitempty" json:"greeting,omitempty"`
	STT          string `yaml:"stt,omitempty" json:"stt,omitempty"`
	LLM          string `yaml:"llm,omitempty" json:"llm,omitempty"`
	TTS          string `yaml:"tts,omitempty" json:"tts,omitempty"`
}

// Step is one caller action (speech, multi-segment hesitation, or silence) and its assertions.
type Step struct {
	ID string `yaml:"id" json:"id"`

	// Trigger controls when this step starts relative to agent speech or the previous step.
	WaitAgentQuiet     bool `yaml:"wait_agent_quiet,omitempty" json:"wait_agent_quiet,omitempty"`
	AfterAgentSpeechMs int  `yaml:"after_agent_speech_ms,omitempty" json:"after_agent_speech_ms,omitempty"`
	DelayMs            int  `yaml:"delay_ms,omitempty" json:"delay_ms,omitempty"`
	ObserveAfterMs     int  `yaml:"observe_after_ms,omitempty" json:"observe_after_ms,omitempty"`
	WaitResponseAfter  bool `yaml:"wait_response_after,omitempty" json:"wait_response_after,omitempty"`
	WaitQuietAfter     bool `yaml:"wait_quiet_after,omitempty" json:"wait_quiet_after,omitempty"`
	MaxWaitMs          int  `yaml:"max_wait_ms,omitempty" json:"max_wait_ms,omitempty"`

	// Audio to play: either a single Speak/ClipFile, multi-segment Segments, or SilenceMs.
	Speak     string    `yaml:"speak,omitempty" json:"speak,omitempty"`
	ClipFile  string    `yaml:"clip_file,omitempty" json:"clip_file,omitempty"`
	Voice     string    `yaml:"voice,omitempty" json:"voice,omitempty"`
	Segments  []Segment `yaml:"segments,omitempty" json:"segments,omitempty"`
	SilenceMs int       `yaml:"silence_ms,omitempty" json:"silence_ms,omitempty"`

	Acoustics Acoustics `yaml:"acoustics,omitempty" json:"acoustics,omitempty"`
	Expect    Expect    `yaml:"expect,omitempty" json:"expect,omitempty"`
}

// Segment is one spoken phrase followed by a pause inside a single turn (hesitations, fillers, dictation).
type Segment struct {
	Speak        string `yaml:"speak,omitempty" json:"speak,omitempty"`
	ClipFile     string `yaml:"clip_file,omitempty" json:"clip_file,omitempty"`
	Voice        string `yaml:"voice,omitempty" json:"voice,omitempty"`
	PauseAfterMs int    `yaml:"pause_after_ms,omitempty" json:"pause_after_ms,omitempty"`
}

// Acoustics models real-world microphone conditions for a step.
type Acoustics struct {
	// GainDB scales the caller clip in dB (0 = unity, -9 = quiet/distant speaker).
	GainDB float64 `yaml:"gain_db,omitempty" json:"gain_db,omitempty"`
	// NoiseDB sets continuous room/cafe noise floor in dBFS (0 defaults to -68 dB quiet mic).
	NoiseDB float64 `yaml:"noise_db,omitempty" json:"noise_db,omitempty"`
	// NoiseProfile selects noise spectral shape: "" or "white" (flat), or "pink" (1/f room/cafe tone).
	NoiseProfile string `yaml:"noise_profile,omitempty" json:"noise_profile,omitempty"`
	// EchoDB mixes agent inbound audio back into the caller mic at EchoDB dB (0 = off, e.g. -16).
	EchoDB float64 `yaml:"echo_db,omitempty" json:"echo_db,omitempty"`
	// EchoDelayMs is the speakerphone acoustic roundtrip delay in milliseconds (default 60).
	EchoDelayMs int `yaml:"echo_delay_ms,omitempty" json:"echo_delay_ms,omitempty"`
	// EchoLowpass applies a 1-pole speakerphone coloration filter (~3.4 kHz) to the echo path.
	EchoLowpass bool `yaml:"echo_lowpass,omitempty" json:"echo_lowpass,omitempty"`
	// BgSpeak / BgClipFile mixes a continuous looping background talker or TV audio track
	// simultaneously into the caller's mic at BgDB (default -12 dB).
	BgSpeak    string  `yaml:"bg_speak,omitempty" json:"bg_speak,omitempty"`
	BgClipFile string  `yaml:"bg_clip_file,omitempty" json:"bg_clip_file,omitempty"`
	BgVoice    string  `yaml:"bg_voice,omitempty" json:"bg_voice,omitempty"`
	BgDB       float64 `yaml:"bg_db,omitempty" json:"bg_db,omitempty"`
	// RoomEvents overlays timed one-shot background sounds or additional speakers in the room
	// (e.g. two roommates talking back and forth, a cough/sneeze burst, or TV chatter) mixed
	// simultaneously into the caller's mic at their scheduled AtMs offsets.
	RoomEvents []RoomEvent `yaml:"room_events,omitempty" json:"room_events,omitempty"`
	// PacketLossPct simulates bursty uplink packet loss by dropping complete 20 ms caller
	// frames (0 = off, valid range 0..50).
	PacketLossPct float64 `yaml:"packet_loss_pct,omitempty" json:"packet_loss_pct,omitempty"`
}

// RoomEvent is a timed background speaker or room sound overlaid into a step's mic audio.
type RoomEvent struct {
	AtMs     int     `yaml:"at_ms,omitempty" json:"at_ms,omitempty"`
	Speak    string  `yaml:"speak,omitempty" json:"speak,omitempty"`
	ClipFile string  `yaml:"clip_file,omitempty" json:"clip_file,omitempty"`
	Voice    string  `yaml:"voice,omitempty" json:"voice,omitempty"`
	DB       float64 `yaml:"db,omitempty" json:"db,omitempty"`
}

// Expect holds programmatic assertions checked against the step's structured event window
// and recorded WebRTC acoustic envelope.
type Expect struct {
	MustInterrupt       bool     `yaml:"must_interrupt,omitempty" json:"must_interrupt,omitempty"`
	MustNotInterrupt    bool     `yaml:"must_not_interrupt,omitempty" json:"must_not_interrupt,omitempty"`
	MaxInterrupts       int      `yaml:"max_interrupts,omitempty" json:"max_interrupts,omitempty"`
	MaxInterruptMs      int      `yaml:"max_interrupt_ms,omitempty" json:"max_interrupt_ms,omitempty"`
	MaxAudioCutMs       int      `yaml:"max_audio_cut_ms,omitempty" json:"max_audio_cut_ms,omitempty"`
	NoPrematureAudio    bool     `yaml:"no_premature_audio,omitempty" json:"no_premature_audio,omitempty"`
	MaxAudioResponseMs  int      `yaml:"max_audio_response_ms,omitempty" json:"max_audio_response_ms,omitempty"`
	MustNotHear         bool     `yaml:"must_not_hear,omitempty" json:"must_not_hear,omitempty"`
	HeardContains       []string `yaml:"heard_contains,omitempty" json:"heard_contains,omitempty"`
	HeardAnyOf          []string `yaml:"heard_any_of,omitempty" json:"heard_any_of,omitempty"`
	HeardNotContains    []string `yaml:"heard_not_contains,omitempty" json:"heard_not_contains,omitempty"`
	MaxHeardTurns       int      `yaml:"max_heard_turns,omitempty" json:"max_heard_turns,omitempty"`
	Responded           bool     `yaml:"responded,omitempty" json:"responded,omitempty"`
	MustNotRespond      bool     `yaml:"must_not_respond,omitempty" json:"must_not_respond,omitempty"`
	ResponseContains    []string `yaml:"response_contains,omitempty" json:"response_contains,omitempty"`
	ResponseAnyOf       []string `yaml:"response_any_of,omitempty" json:"response_any_of,omitempty"`
	ResponseNotContains []string `yaml:"response_not_contains,omitempty" json:"response_not_contains,omitempty"`
	DecisionKinds       []string `yaml:"decision_kinds,omitempty" json:"decision_kinds,omitempty"`
	ForbiddenDecisions  []string `yaml:"forbidden_decisions,omitempty" json:"forbidden_decisions,omitempty"`
	FloorActive         bool     `yaml:"floor_active,omitempty" json:"floor_active,omitempty"`
	MaxRoundtripMs      int      `yaml:"max_roundtrip_ms,omitempty" json:"max_roundtrip_ms,omitempty"`
}

// LoadScenario reads and validates a single YAML scenario file.
func LoadScenario(path string) (Scenario, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Scenario{}, fmt.Errorf("read scenario %s: %w", path, err)
	}
	var sc Scenario
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&sc); err != nil {
		return Scenario{}, fmt.Errorf("parse scenario %s: %w", path, err)
	}
	if err := sc.Validate(); err != nil {
		return Scenario{}, fmt.Errorf("invalid scenario %s: %w", path, err)
	}
	return sc, nil
}

// LoadDir loads every .yaml/.yml scenario from dir (or a single file if path is a file),
// sorted by filename. If filter is non-empty, only scenarios whose name contains filter are kept.
func LoadDir(path, filter string) ([]Scenario, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	var files []string
	if !info.IsDir() {
		files = []string{path}
	} else {
		entries, err := os.ReadDir(path)
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(e.Name()))
			if ext == ".yaml" || ext == ".yml" {
				files = append(files, filepath.Join(path, e.Name()))
			}
		}
		slices.Sort(files)
	}
	var out []Scenario
	for _, f := range files {
		sc, err := LoadScenario(f)
		if err != nil {
			return nil, err
		}
		if filter != "" && !strings.Contains(strings.ToLower(sc.Name), strings.ToLower(filter)) {
			continue
		}
		out = append(out, sc)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no scenarios matched %q in %s", filter, path)
	}
	return out, nil
}

// Validate checks structural invariants on a Scenario before execution.
func (s Scenario) Validate() error {
	if strings.TrimSpace(s.Name) == "" {
		return errors.New("scenario name is required")
	}
	if len(s.Steps) == 0 {
		return errors.New("scenario must have at least one step")
	}
	seen := make(map[string]struct{}, len(s.Steps))
	for i, step := range s.Steps {
		if strings.TrimSpace(step.ID) == "" {
			return fmt.Errorf("step[%d]: id is required", i)
		}
		if _, dup := seen[step.ID]; dup {
			return fmt.Errorf("step[%d]: duplicate id %q", i, step.ID)
		}
		seen[step.ID] = struct{}{}
		if step.Expect.MustInterrupt && step.Expect.MustNotInterrupt {
			return fmt.Errorf("step %q: must_interrupt and must_not_interrupt cannot both be true", step.ID)
		}
		if step.Expect.Responded && step.Expect.MustNotRespond {
			return fmt.Errorf("step %q: responded and must_not_respond cannot both be true", step.ID)
		}
		if step.Expect.MustNotHear && (len(step.Expect.HeardContains) > 0 || len(step.Expect.HeardAnyOf) > 0) {
			return fmt.Errorf("step %q: must_not_hear cannot be combined with heard_contains/heard_any_of", step.ID)
		}
		if step.Acoustics.PacketLossPct < 0 || step.Acoustics.PacketLossPct > 50 {
			return fmt.Errorf("step %q: packet_loss_pct %.1f out of range [0, 50]", step.ID, step.Acoustics.PacketLossPct)
		}
		switch step.Acoustics.NoiseProfile {
		case "", "white", "pink":
		default:
			return fmt.Errorf("step %q: unsupported noise_profile %q (want white or pink)", step.ID, step.Acoustics.NoiseProfile)
		}
		for j, ev := range step.Acoustics.RoomEvents {
			if ev.AtMs < 0 {
				return fmt.Errorf("step %q room_events[%d]: at_ms %d must be >= 0", step.ID, j, ev.AtMs)
			}
			if ev.Speak == "" && ev.ClipFile == "" {
				return fmt.Errorf("step %q room_events[%d]: must set speak or clip_file", step.ID, j)
			}
		}
		hasAudio := step.Speak != "" || step.ClipFile != "" || len(step.Segments) > 0 || step.SilenceMs > 0
		if !hasAudio {
			return fmt.Errorf("step %q: must set speak, clip_file, segments, or silence_ms", step.ID)
		}
	}
	return nil
}
