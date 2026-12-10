package session

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	getstream "github.com/GetStream/getstream-go/v5"
	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/agent"
	"github.com/GetStream/Vision-Agents/acceleration/internal/llmrouter"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
	"github.com/GetStream/Vision-Agents/acceleration/internal/streamapp"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
	"github.com/GetStream/Vision-Agents/acceleration/internal/sttrouter"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tts"
	"github.com/GetStream/Vision-Agents/acceleration/internal/ttsrouter"
)

type SafetyLimitsSuite struct {
	suite.Suite
	ctx context.Context
}

func TestSafetyLimitsSuite(t *testing.T) {
	suite.Run(t, new(SafetyLimitsSuite))
}

func (s *SafetyLimitsSuite) SetupTest() {
	s.ctx = context.Background()
}

func intPtr(v int) *int { return &v }

func voiceSpec(limits store.AgentLimits) Spec {
	return Spec{
		Origin:     OriginBackend,
		CustomerID: "app-1",
		LLMTarget:  "llm-flow",
		STTTarget:  "en-low-latency",
		TTSTarget:  "en-low-latency",
		Limits:     limits,
	}
}

func (s *SafetyLimitsSuite) newManager(
	configure func(*ManagerOptions),
	present ...stt.Participant,
) (*Manager, func() *quietEdge) {
	logger := slog.New(slog.DiscardHandler)

	ears := &stubSTT{emitter: stt.NewEmitter(64)}
	transcription := sttrouter.NewRegistry()
	transcription.Register("stub", func(routing.Spec) (stt.STT, error) { return ears, nil })
	transcriber, err := sttrouter.New(sttrouter.Options{Config: stubConfig(), Registry: transcription, Logger: logger})
	s.Require().NoError(err)
	s.T().Cleanup(transcriber.Close)

	reasoning := llmrouter.NewRegistry()
	reasoning.Register("stub", func(routing.Spec) (llmrouter.Provider, error) {
		return &stubLLM{reply: "Hello."}, nil
	})
	reasoner, err := llmrouter.New(llmrouter.Options{Config: stubConfig(), Registry: reasoning, Logger: logger})
	s.Require().NoError(err)
	s.T().Cleanup(reasoner.Close)

	voice := &stubTTS{emitter: tts.NewEmitter(64)}
	speech := ttsrouter.NewRegistry()
	speech.Register("stub", func(routing.Spec) (tts.TTS, error) { return voice, nil })
	speaker, err := ttsrouter.New(ttsrouter.Options{Config: stubConfig(), Registry: speech, Logger: logger})
	s.Require().NoError(err)
	s.T().Cleanup(speaker.Close)

	var edgesMu sync.Mutex
	var edges []*quietEdge

	opts := ManagerOptions{
		Permissions: shadowPermissions,
		LLM:         reasoner,
		STT:         transcriber,
		TTS:         speaker,
		Logger:      logger,
		Edge: func(_ context.Context, _ Spec, _ streamapp.Bound, _ *slog.Logger) (agent.Edge, error) {
			edge := newQuietEdge(present...)
			edgesMu.Lock()
			edges = append(edges, edge)
			edgesMu.Unlock()
			return attendedEdge{edge}, nil
		},
	}
	if configure != nil {
		configure(&opts)
	}
	manager, err := NewManager(opts)
	s.Require().NoError(err)
	s.T().Cleanup(func() { _ = manager.Shutdown() })

	latestEdge := func() *quietEdge {
		edgesMu.Lock()
		defer edgesMu.Unlock()
		s.Require().NotEmpty(edges)
		return edges[len(edges)-1]
	}
	return manager, latestEdge
}

func (s *SafetyLimitsSuite) TestAVoiceSessionAloneEndsAfterAPIVerification() {
	var queries atomic.Int32
	manager, _ := s.newManager(func(o *ManagerOptions) {
		o.AloneTimeout = 60 * time.Millisecond
		o.AlonePollInterval = 40 * time.Millisecond
		o.AloneRetryInterval = 20 * time.Millisecond
		o.CallParticipants = func(_ context.Context, _, _ string) (CallSnapshot, error) {
			queries.Add(1)
			return CallSnapshot{
				Participants: []stt.Participant{{ID: "agent-sess", UserID: "vision-agent"}},
			}, nil
		}
	})

	created, err := manager.Create(s.ctx, voiceSpec(store.AgentLimits{}))
	s.Require().NoError(err)

	var endCallCalled atomic.Bool
	created.endCall = func(_ context.Context, _ Spec) error {
		endCallCalled.Store(true)
		return nil
	}

	s.Require().Eventually(func() bool {
		return created.State() == Ended
	}, 2*time.Second, 10*time.Millisecond)
	s.Equal(TimeoutAlone, created.EndReason())
	s.GreaterOrEqual(queries.Load(), int32(1), "the router must verify participants via API before ending")
	s.True(endCallCalled.Load(), "the router must end the Stream call when ending for alone")
}

func (s *SafetyLimitsSuite) TestAMissedParticipantJoinedEventIsCaughtByTheAPIAndKeepsTheCallAlive() {
	var queries atomic.Int32
	manager, _ := s.newManager(func(o *ManagerOptions) {
		o.AloneTimeout = 50 * time.Millisecond
		o.AlonePollInterval = 50 * time.Millisecond
		o.CallParticipants = func(_ context.Context, _, _ string) (CallSnapshot, error) {
			queries.Add(1)
			return CallSnapshot{
				Participants: []stt.Participant{
					{ID: "agent-sess", UserID: "vision-agent"},
					{ID: "human-sess", UserID: "alice"},
				},
			}, nil
		}
	})

	created, err := manager.Create(s.ctx, voiceSpec(store.AgentLimits{}))
	s.Require().NoError(err)

	// Wait for at least two API checks to confirm the call stays open.
	s.Require().Eventually(func() bool {
		return queries.Load() >= 2
	}, 2*time.Second, 10*time.Millisecond)
	s.Equal(Live, created.State(), "a missed ParticipantJoined must not cause the call to end")
}

func (s *SafetyLimitsSuite) TestAMissedParticipantLeftEventIsCaughtByThePeriodicPollAndEndsTheCall() {
	var humanPresent atomic.Bool
	humanPresent.Store(true)

	manager, _ := s.newManager(func(o *ManagerOptions) {
		o.AloneTimeout = 60 * time.Millisecond
		o.AlonePollInterval = 40 * time.Millisecond
		o.CallParticipants = func(_ context.Context, _, _ string) (CallSnapshot, error) {
			if humanPresent.Load() {
				return CallSnapshot{
					Participants: []stt.Participant{
						{ID: "agent-sess", UserID: "vision-agent"},
						{ID: "human-sess", UserID: "alice"},
					},
				}, nil
			}
			return CallSnapshot{
				Participants: []stt.Participant{{ID: "agent-sess", UserID: "vision-agent"}},
			}, nil
		}
	}, stt.Participant{ID: "human-sess", UserID: "alice"})

	created, err := manager.Create(s.ctx, voiceSpec(store.AgentLimits{}))
	s.Require().NoError(err)

	time.Sleep(80 * time.Millisecond)
	s.Equal(Live, created.State(), "call stays live while API still reports the participant")

	// Simulate missed ParticipantLeft: API stops reporting alice, no edge event arrives.
	humanPresent.Store(false)

	s.Require().Eventually(func() bool {
		return created.State() == Ended
	}, 2*time.Second, 10*time.Millisecond)
	s.Equal(TimeoutAlone, created.EndReason())
}

func (s *SafetyLimitsSuite) TestAParticipantRejoiningBeforeAloneTimeoutCancelsTheTimeout() {
	var humanPresent atomic.Bool
	manager, latestEdge := s.newManager(func(o *ManagerOptions) {
		o.AloneTimeout = 100 * time.Millisecond
		o.AlonePollInterval = 60 * time.Millisecond
		o.CallParticipants = func(_ context.Context, _, _ string) (CallSnapshot, error) {
			if humanPresent.Load() {
				return CallSnapshot{
					Participants: []stt.Participant{
						{ID: "human-2", UserID: "alice"},
					},
				}, nil
			}
			return CallSnapshot{}, nil
		}
	})

	created, err := manager.Create(s.ctx, voiceSpec(store.AgentLimits{}))
	s.Require().NoError(err)

	time.Sleep(40 * time.Millisecond)
	humanPresent.Store(true)
	latestEdge().arrives(stt.Participant{ID: "human-2", UserID: "alice"})

	time.Sleep(150 * time.Millisecond)
	s.Equal(Live, created.State(), "a participant joining before the alone timeout cancels it")
}

func (s *SafetyLimitsSuite) TestAParticipantJoiningWhileAPIVerificationIsInFlightPreventsEnding() {
	started := make(chan struct{})
	release := make(chan struct{})
	var callNum atomic.Int32

	manager, latestEdge := s.newManager(func(o *ManagerOptions) {
		o.AloneTimeout = 40 * time.Millisecond
		o.AlonePollInterval = 100 * time.Millisecond
		o.CallParticipants = func(_ context.Context, _, _ string) (CallSnapshot, error) {
			if callNum.Add(1) == 1 {
				close(started)
				<-release
				// Return stale empty snapshot even though human joined while in flight.
				return CallSnapshot{}, nil
			}
			return CallSnapshot{
				Participants: []stt.Participant{{ID: "human-1", UserID: "alice"}},
			}, nil
		}
	})

	created, err := manager.Create(s.ctx, voiceSpec(store.AgentLimits{}))
	s.Require().NoError(err)

	<-started
	latestEdge().arrives(stt.Participant{ID: "human-1", UserID: "alice"})
	// Give the event loop a moment to process ParticipantJoined before releasing QueryCallParticipants.
	time.Sleep(30 * time.Millisecond)
	close(release)

	time.Sleep(120 * time.Millisecond)
	s.Equal(Live, created.State(), "a stale empty API snapshot must not end the call after a participant joined")
}

func (s *SafetyLimitsSuite) TestATransientAPIErrorDoesNotEndTheCallAndRetries() {
	var attempts atomic.Int32
	manager, _ := s.newManager(func(o *ManagerOptions) {
		o.AloneTimeout = 40 * time.Millisecond
		o.AloneRetryInterval = 40 * time.Millisecond
		o.CallParticipants = func(_ context.Context, _, _ string) (CallSnapshot, error) {
			if attempts.Add(1) == 1 {
				return CallSnapshot{}, errors.New("stream 503")
			}
			return CallSnapshot{}, nil
		}
	})

	created, err := manager.Create(s.ctx, voiceSpec(store.AgentLimits{}))
	s.Require().NoError(err)

	s.Require().Eventually(func() bool {
		return created.State() == Ended
	}, 2*time.Second, 10*time.Millisecond)
	s.Equal(TimeoutAlone, created.EndReason())
	s.GreaterOrEqual(attempts.Load(), int32(2), "must retry after a transient API failure instead of ending immediately")
}

func (s *SafetyLimitsSuite) TestAnAnonymousParticipantConnectedKeepsTheCallAlive() {
	var queries atomic.Int32
	manager, _ := s.newManager(func(o *ManagerOptions) {
		o.AloneTimeout = 40 * time.Millisecond
		o.AlonePollInterval = 40 * time.Millisecond
		o.CallParticipants = func(_ context.Context, _, _ string) (CallSnapshot, error) {
			queries.Add(1)
			return CallSnapshot{Anonymous: 1}, nil
		}
	})

	created, err := manager.Create(s.ctx, voiceSpec(store.AgentLimits{}))
	s.Require().NoError(err)

	s.Require().Eventually(func() bool {
		return queries.Load() >= 2
	}, 2*time.Second, 10*time.Millisecond)
	s.Equal(Live, created.State())
}

func (s *SafetyLimitsSuite) TestStreamCallParticipantsQueriesCallParticipants() {
	var mode atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.Equal(http.MethodPost, r.Method)
		s.Equal("/api/v2/video/call/agent/call-1/participants", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch mode.Load() {
		case 0:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"total_participants": 3,
				"participants": []map[string]any{
					{"user_session_id": "u-sess-1", "user": map[string]any{"id": "alice"}},
				},
				"call": map[string]any{
					"type": "agent",
					"id":   "call-1",
					"session": map[string]any{
						"id":                          "sess-1",
						"anonymous_participant_count": 2,
					},
				},
			})
		case 1:
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 16, "message": "not found"})
		case 2:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"total_participants": 0,
				"participants":       []map[string]any{},
				"call": map[string]any{
					"type": "agent",
					"id":   "call-1",
					"session": map[string]any{
						"id":       "sess-1",
						"ended_at": time.Now().UnixNano(),
					},
				},
			})
		case 3:
			// Participants returned without call.session must still be treated as active,
			// and total_participants beyond the page count as additional participants.
			_ = json.NewEncoder(w).Encode(map[string]any{
				"total_participants": 5,
				"participants": []map[string]any{
					{"user_session_id": "u-sess-2", "user": map[string]any{"id": "bob"}},
				},
				"call": map[string]any{
					"type": "agent",
					"id":   "call-1",
				},
			})
		}
	}))
	s.T().Cleanup(srv.Close)

	client, err := getstream.NewClient("test-key", "test-secret", getstream.WithBaseUrl(srv.URL))
	s.Require().NoError(err)
	query := streamCallParticipants(client)

	snap, err := query(s.ctx, "agent", "call-1")
	s.Require().NoError(err)
	s.False(snap.Ended)
	s.Equal(2, snap.Anonymous)
	s.Require().Len(snap.Participants, 1)
	s.Equal("u-sess-1", snap.Participants[0].ID)
	s.Equal("alice", snap.Participants[0].UserID)

	mode.Store(1)
	snap, err = query(s.ctx, "agent", "call-1")
	s.Require().NoError(err)
	s.True(snap.Ended, "404 must be treated as ended")

	mode.Store(2)
	snap, err = query(s.ctx, "agent", "call-1")
	s.Require().NoError(err)
	s.True(snap.Ended, "non-nil session ended_at must be treated as ended")

	mode.Store(3)
	snap, err = query(s.ctx, "agent", "call-1")
	s.Require().NoError(err)
	s.False(snap.Ended, "missing call.session must not be treated as ended")
	s.Equal(4, snap.Anonymous, "unenumerated total_participants must keep the call alive")
	s.Require().Len(snap.Participants, 1)
	s.Equal("u-sess-2", snap.Participants[0].ID)
	s.Equal("bob", snap.Participants[0].UserID)
}

func (s *SafetyLimitsSuite) TestAVoiceSessionEndsAtItsMaxDuration() {
	manager, _ := s.newManager(nil)

	created, err := manager.Create(s.ctx, voiceSpec(store.AgentLimits{MaxDurationSeconds: intPtr(1)}))
	s.Require().NoError(err)

	var endCallCalled atomic.Bool
	created.endCall = func(_ context.Context, _ Spec) error {
		endCallCalled.Store(true)
		return nil
	}

	s.Require().Eventually(func() bool {
		return created.State() == Ended
	}, 3*time.Second, 20*time.Millisecond)
	s.Equal(TimeoutMaxDuration, created.EndReason())
	s.True(endCallCalled.Load())
}

func (s *SafetyLimitsSuite) TestZeroMaxDurationAllowsUnlimitedVoiceSession() {
	manager, _ := s.newManager(nil)

	created, err := manager.Create(s.ctx, voiceSpec(store.AgentLimits{MaxDurationSeconds: intPtr(0)}))
	s.Require().NoError(err)
	s.Require().NotNil(created.MaxDurationSeconds())
	s.Equal(0, *created.MaxDurationSeconds())

	time.Sleep(100 * time.Millisecond)
	s.Equal(Live, created.State())
}

func (s *SafetyLimitsSuite) TestSetMaxDurationCanExtendCancelOrShortenALiveVoiceSession() {
	manager, _ := s.newManager(nil)

	created, err := manager.Create(s.ctx, voiceSpec(store.AgentLimits{MaxDurationSeconds: intPtr(1)}))
	s.Require().NoError(err)

	// Cancel the 1s timer by setting unlimited (0).
	created.SetMaxDuration(0)
	s.Equal(0, *created.MaxDurationSeconds())

	// Outlive the original 1s limit cleanly.
	time.Sleep(1100 * time.Millisecond)
	s.Equal(Live, created.State(), "setting max duration to 0 must cancel the active timer")

	// Shorten below elapsed time (1s < 1.1s elapsed) -> ends immediately.
	created.SetMaxDuration(time.Second)
	s.Require().Eventually(func() bool {
		return created.State() == Ended
	}, 2*time.Second, 10*time.Millisecond)
	s.Equal(TimeoutMaxDuration, created.EndReason())
}

func (s *SafetyLimitsSuite) TestATextSessionIsNotEndedByMaxDuration() {
	manager, _ := s.newManager(nil)

	textSpec := voiceSpec(store.AgentLimits{MaxDurationSeconds: intPtr(1)})
	textSpec.Text = true
	created, err := manager.Create(s.ctx, textSpec)
	s.Require().NoError(err)

	time.Sleep(1150 * time.Millisecond)
	s.Equal(Live, created.State(), "max duration applies only to voice sessions")
}

func (s *SafetyLimitsSuite) TestAVoiceSessionWithAConnectedParticipantEndsWhenIdle() {
	manager, _ := s.newManager(nil, stt.Participant{ID: "human-1", UserID: "alice"})

	created, err := manager.Create(s.ctx, voiceSpec(store.AgentLimits{
		MaxDurationSeconds:    intPtr(0),
		MaxIdleTimeoutSeconds: intPtr(1),
	}))
	s.Require().NoError(err)

	var endCallCalled atomic.Bool
	created.endCall = func(_ context.Context, _ Spec) error {
		endCallCalled.Store(true)
		return nil
	}

	s.Require().Eventually(func() bool {
		return created.State() == Ended
	}, 3*time.Second, 20*time.Millisecond)
	s.Equal(TimeoutIdle, created.EndReason())
	s.True(endCallCalled.Load())
}

func (s *SafetyLimitsSuite) TestConversationActivityResetsTheIdleTimer() {
	manager, _ := s.newManager(nil, stt.Participant{ID: "human-1", UserID: "alice"})

	created, err := manager.Create(s.ctx, voiceSpec(store.AgentLimits{
		MaxDurationSeconds:    intPtr(0),
		MaxIdleTimeoutSeconds: intPtr(1),
	}))
	s.Require().NoError(err)

	// Keep resetting idle with speech activity past the 1s idle window.
	for range 4 {
		time.Sleep(350 * time.Millisecond)
		created.observeIdle(agent.SpeechStarted{Participant: stt.Participant{ID: "human-1", UserID: "alice"}})
		s.Equal(Live, created.State())
	}

	// Stop activity and confirm idle timeout now fires.
	s.Require().Eventually(func() bool {
		return created.State() == Ended
	}, 3*time.Second, 20*time.Millisecond)
	s.Equal(TimeoutIdle, created.EndReason())
}

func (s *SafetyLimitsSuite) TestAnInFlightToolCallPausesTheIdleTimerUntilFinished() {
	manager, _ := s.newManager(nil, stt.Participant{ID: "human-1", UserID: "alice"})

	created, err := manager.Create(s.ctx, voiceSpec(store.AgentLimits{
		MaxDurationSeconds:    intPtr(0),
		MaxIdleTimeoutSeconds: intPtr(1),
	}))
	s.Require().NoError(err)

	created.observeIdle(agent.ToolStarted{})
	time.Sleep(1200 * time.Millisecond)
	s.Equal(Live, created.State(), "an active tool call must not trigger idle timeout")

	created.observeIdle(agent.ToolRan{})
	s.Require().Eventually(func() bool {
		return created.State() == Ended
	}, 3*time.Second, 20*time.Millisecond)
	s.Equal(TimeoutIdle, created.EndReason())
}

func (s *SafetyLimitsSuite) TestLeavingTheCallStopsTheIdleTimerSoAloneCheckTakesOver() {
	manager, latestEdge := s.newManager(nil, stt.Participant{ID: "human-1", UserID: "alice"})

	created, err := manager.Create(s.ctx, voiceSpec(store.AgentLimits{
		MaxDurationSeconds:    intPtr(0),
		MaxIdleTimeoutSeconds: intPtr(1),
	}))
	s.Require().NoError(err)

	// Human leaves immediately: idle timer must stop so alone check governs the empty call.
	latestEdge().leaves(stt.Participant{ID: "human-1", UserID: "alice"})
	time.Sleep(1200 * time.Millisecond)
	s.Equal(Live, created.State(), "idle timer must not fire when nobody is connected")
}

func (s *SafetyLimitsSuite) TestSessionsBeyondMaxConcurrentAreRefused() {
	manager, _ := s.newManager(nil)

	spec := func(configID string, maxConcurrent int) Spec {
		sp := voiceSpec(store.AgentLimits{MaxConcurrent: intPtr(maxConcurrent)})
		sp.ConfigID = configID
		sp.Text = true
		return sp
	}

	first, err := manager.Create(s.ctx, spec("cfg-a", 2))
	s.Require().NoError(err)
	second, err := manager.Create(s.ctx, spec("cfg-a", 2))
	s.Require().NoError(err)

	_, err = manager.Create(s.ctx, spec("cfg-a", 2))
	s.Require().ErrorIs(err, ErrConcurrencyLimited)

	owner := Owner{CustomerID: "app-1"}

	// Different config is independent.
	other, err := manager.Create(s.ctx, spec("cfg-b", 1))
	s.Require().NoError(err)
	defer func() { _, _ = manager.Close(other.ID(), owner) }()

	// Closing one session frees its slot for cfg-a.
	closed, err := manager.Close(first.ID(), owner)
	s.Require().NoError(err)
	s.True(closed)
	third, err := manager.Create(s.ctx, spec("cfg-a", 2))
	s.Require().NoError(err)
	_, err = manager.Close(second.ID(), owner)
	s.Require().NoError(err)
	_, err = manager.Close(third.ID(), owner)
	s.Require().NoError(err)
}

func (s *SafetyLimitsSuite) TestZeroMaxConcurrentAllowsUnlimitedSessions() {
	manager, _ := s.newManager(nil)
	owner := Owner{CustomerID: "app-1"}

	for range 5 {
		sp := voiceSpec(store.AgentLimits{MaxConcurrent: intPtr(0)})
		sp.ConfigID = "cfg-unlimited"
		sp.Text = true
		created, err := manager.Create(s.ctx, sp)
		s.Require().NoError(err)
		defer func(id string) { _, _ = manager.Close(id, owner) }(created.ID())
	}
}

func (s *SafetyLimitsSuite) TestUnsetLimitsUseDefaults() {
	manager, _ := s.newManager(nil)
	spec := FromConfig(store.AgentConfig{
		ID:         "cfg-default-limits",
		CustomerID: "app-1",
		Name:       "voice-support",
		Mode:       "voice",
	})
	spec.CustomerID = "app-1"
	spec.Origin = OriginBackend
	spec.CallType = "default"
	spec.CallID = "call-default-limits"
	spec.LLMTarget = "llm-flow"
	spec.STTTarget = "en-low-latency"
	spec.TTSTarget = "en-low-latency"

	created, err := manager.Create(s.ctx, spec)
	s.Require().NoError(err)
	defer func() { _, _ = manager.Close(created.ID(), Owner{CustomerID: "app-1"}) }()

	s.Equal(store.DefaultMaxConcurrent, spec.Limits.EffectiveMaxConcurrent())
	s.Equal(30*time.Minute, created.maxDuration)
	s.Equal(60*time.Second, created.maxIdleTimeout)
	s.Require().NotNil(created.MaxDurationSeconds())
	s.Equal(1800, *created.MaxDurationSeconds())
}

// Regression test: periodic aloneMonitor polls must not reset idleTimer, otherwise any
// max_idle_timeout_seconds > defaultAlonePollInterval (60s) can never fire on a real call.
func (s *SafetyLimitsSuite) TestAloneMonitorPeriodicPollsDoNotResetIdleTimer() {
	var queries atomic.Int32
	manager, _ := s.newManager(func(o *ManagerOptions) {
		o.AloneTimeout = 10 * time.Second
		o.AlonePollInterval = 150 * time.Millisecond
		o.CallParticipants = func(_ context.Context, _, _ string) (CallSnapshot, error) {
			queries.Add(1)
			return CallSnapshot{
				Participants: []stt.Participant{{ID: "p-1", UserID: "alice"}},
			}, nil
		}
	}, stt.Participant{ID: "p-1", UserID: "alice"})

	created, err := manager.Create(s.ctx, voiceSpec(store.AgentLimits{
		MaxDurationSeconds:    intPtr(0),
		MaxIdleTimeoutSeconds: intPtr(1),
	}))
	s.Require().NoError(err)

	s.Require().Eventually(func() bool {
		return created.State() == Ended
	}, 3*time.Second, 20*time.Millisecond, "idle timer must still fire despite repeated aloneMonitor polls")
	s.GreaterOrEqual(queries.Load(), int32(3), "several aloneMonitor polls should have run before idle fired")
	s.Equal(TimeoutIdle, created.EndReason())
}

// Regression test: an interrupted reply (barge-in) emits agent.Interrupted instead of
// agent.Responded and must unpause idleTimer rather than wedging idleResponding forever.
func (s *SafetyLimitsSuite) TestInterruptedReplyResumesIdleTimer() {
	manager, _ := s.newManager(nil, stt.Participant{ID: "p-1", UserID: "alice"})

	created, err := manager.Create(s.ctx, voiceSpec(store.AgentLimits{
		MaxDurationSeconds:    intPtr(0),
		MaxIdleTimeoutSeconds: intPtr(1),
	}))
	s.Require().NoError(err)

	created.observeIdle(agent.Responding{})
	time.Sleep(400 * time.Millisecond)
	s.Equal(Live, created.State())

	created.observeIdle(agent.Interrupted{TurnID: "turn-1"})

	s.Require().Eventually(func() bool {
		return created.State() == Ended
	}, 3*time.Second, 20*time.Millisecond, "idle timer must resume after agent.Interrupted")
	s.Equal(TimeoutIdle, created.EndReason())
}

// Regression test: delegated subagent tasks (agent.Delegated -> TaskSettled / TaskCancelled)
// must keep idleTimer paused even after Responded{PendingWork: true} clears idleResponding.
func (s *SafetyLimitsSuite) TestDelegatedTaskPausesIdleTimerUntilSettledOrCancelled() {
	for _, finish := range []struct {
		name  string
		event Event
	}{
		{"settled", agent.TaskSettled{TaskID: "task-1"}},
		{"cancelled", agent.TaskCancelled{TaskID: "task-1"}},
	} {
		s.Run(finish.name, func() {
			manager, _ := s.newManager(nil, stt.Participant{ID: "p-1", UserID: "alice"})

			created, err := manager.Create(s.ctx, voiceSpec(store.AgentLimits{
				MaxDurationSeconds:    intPtr(0),
				MaxIdleTimeoutSeconds: intPtr(1),
			}))
			s.Require().NoError(err)

			created.observeIdle(agent.Responding{})
			created.observeIdle(agent.Delegated{TaskID: "task-1"})
			created.observeIdle(agent.Responded{PendingWork: true})

			time.Sleep(1300 * time.Millisecond)
			s.Equal(Live, created.State(), "idle timer must stay paused while delegated task is running")

			created.observeIdle(finish.event)
			s.Require().Eventually(func() bool {
				return created.State() == Ended
			}, 3*time.Second, 20*time.Millisecond, "idle timer must resume once delegated task finishes")
			s.Equal(TimeoutIdle, created.EndReason())
		})
	}
}

// Regression test: Session.swap() must update s.spec.ownCall across StartVoice / StopVoice so
// callEnder ends router-owned calls and never ends caller-named shared calls.
func (s *SafetyLimitsSuite) TestSwapUpdatesOwnCallOnStartVoiceAndStopVoice() {
	manager, _ := s.newManager(nil)

	sp := voiceSpec(store.AgentLimits{MaxDurationSeconds: intPtr(0)})
	sp.Text = true
	created, err := manager.Create(s.ctx, sp)
	s.Require().NoError(err)
	defer func() { _, _ = manager.Close(created.ID(), Owner{CustomerID: "app-1"}) }()
	s.False(created.Spec().ownCall, "text session starts with ownCall=false")

	// Text -> own voice call: ownCall must become true.
	s.Require().NoError(created.StartVoice(s.ctx, Call{}))
	s.True(created.Spec().ownCall, "StartVoice on own call must set ownCall=true")

	// Own voice call -> text -> StartVoice(Call{}): rejoins own call with ownCall=true.
	s.Require().NoError(created.StopVoice(s.ctx))
	s.Require().NoError(created.StartVoice(s.ctx, Call{}))
	s.True(created.Spec().ownCall, "rejoining held own call must keep ownCall=true")

	// Own voice call -> text -> shared call: ownCall must become false.
	s.Require().NoError(created.StopVoice(s.ctx))
	s.Require().NoError(created.StartVoice(s.ctx, Call{Type: "default", ID: "shared-room"}))
	s.False(created.Spec().ownCall, "StartVoice on caller-named call must set ownCall=false")

	// Shared call -> text -> StartVoice(Call{}): rejoins held shared call with ownCall=false.
	s.Require().NoError(created.StopVoice(s.ctx))
	s.Require().NoError(created.StartVoice(s.ctx, Call{}))
	s.False(created.Spec().ownCall, "rejoining held shared call must keep ownCall=false")
	s.Equal("shared-room", created.Spec().CallID)
}

// Regression test: superseding a stale session in the same call must free its slot before
// checking max_concurrent, so max_concurrent=1 does not self-block rejoining the same call.
func (s *SafetyLimitsSuite) TestSupersedingSameCallSucceedsAtMaxConcurrentOne() {
	manager, _ := s.newManager(nil)

	spec := voiceSpec(store.AgentLimits{MaxConcurrent: intPtr(1), MaxDurationSeconds: intPtr(0)})
	spec.CallID = "room-1"
	first, err := manager.Create(s.ctx, spec)
	s.Require().NoError(err)

	second, err := manager.Create(s.ctx, spec)
	s.Require().NoError(err, "superseding the stale session on room-1 must not hit concurrency_limited")
	defer func() { _, _ = manager.Close(second.ID(), Owner{CustomerID: "app-1"}) }()
	s.Equal(Ended, first.State())
	s.Equal(Live, second.State())
}

// Regression test: StartVoiceWithMaxDuration applies the duration override before arming the
// timer, and does not mutate the session's limit when StartVoice fails.
func (s *SafetyLimitsSuite) TestStartVoiceWithMaxDurationIsAtomic() {
	manager, _ := s.newManager(nil)

	sp := voiceSpec(store.AgentLimits{MaxDurationSeconds: intPtr(1)})
	sp.Text = true
	created, err := manager.Create(s.ctx, sp)
	s.Require().NoError(err)
	defer func() { _, _ = manager.Close(created.ID(), Owner{CustomerID: "app-1"}) }()

	// Override to unlimited (0) on StartVoice: must outlive the previous 1s limit.
	s.Require().NoError(created.StartVoiceWithMaxDuration(s.ctx, Call{}, 0))
	s.Require().NotNil(created.MaxDurationSeconds())
	s.Equal(0, *created.MaxDurationSeconds())

	// Asking for another call while voice is running must fail without mutating maxDuration.
	s.ErrorIs(created.StartVoiceWithMaxDuration(s.ctx, Call{Type: "default", ID: "other-call"}, 5*time.Second), ErrOnAnotherCall)
	s.Equal(0, *created.MaxDurationSeconds())

	time.Sleep(1200 * time.Millisecond)
	s.Equal(Live, created.State(), "atomic unlimited override must prevent the old 1s limit from firing")
}

// Regression test: when aloneMonitor.verify discovers a participant whose ParticipantJoined
// event was missed, reconcilePeople still fires a held greeting.
func (s *SafetyLimitsSuite) TestReconcilePeopleTriggersHeldGreeting() {
	manager, _ := s.newManager(func(opts *ManagerOptions) {
		opts.AloneTimeout = 30 * time.Millisecond
		opts.CallParticipants = func(context.Context, string, string) (CallSnapshot, error) {
			return CallSnapshot{Participants: []stt.Participant{{ID: "p-1", UserID: "alice"}}}, nil
		}
	})
	prev := greetingDelay
	greetingDelay = 0
	s.T().Cleanup(func() { greetingDelay = prev })

	sp := voiceSpec(store.AgentLimits{MaxDurationSeconds: intPtr(0)})
	sp.Greeting = "Welcome aboard!"
	created, err := manager.Create(s.ctx, sp)
	s.Require().NoError(err)
	defer func() { _, _ = manager.Close(created.ID(), Owner{CustomerID: "app-1"}) }()

	events, detach := created.Watch()
	defer detach()

	greeted := make(chan struct{})
	go func() {
		for ev := range events {
			if _, ok := ev.(agent.Responded); ok {
				close(greeted)
				return
			}
			if _, ok := ev.(agent.Speaking); ok {
				close(greeted)
				return
			}
		}
	}()

	select {
	case <-greeted:
	case <-time.After(2 * time.Second):
		s.FailNow("reconcilePeople must release a held greeting when catching a missed join")
	}
}
