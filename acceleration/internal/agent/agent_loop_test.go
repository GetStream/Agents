package agent

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/emit"
	"github.com/GetStream/Vision-Agents/acceleration/internal/harness"
	"github.com/GetStream/Vision-Agents/acceleration/internal/llm"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tts"
	"github.com/GetStream/Vision-Agents/acceleration/internal/ttsrouter"
)

func (s *AgentSuite) TestKeepTurnAnswersOpenToolCallsBeforeAppendingUserMessage() {
	// When a new user turn is recorded while assistant tool calls are still open (either
	// before prepareTool registered toolHolds or while a cancelling tool unwinds),
	// keepTurnLocked must close each open call with a ToolResult before appending User,
	// prepareTool must preserve answered=true, and resolveToolLocked must not emit a
	// duplicate ToolResult.
	s.join(false)
	p := stt.Participant{ID: "alice"}

	s.agent.mu.Lock()
	s.agent.pendingTools = 2
	s.agent.history = []llm.Message{
		{Role: llm.User, Content: "check order and transfer me"},
		{Role: llm.Assistant, ToolCalls: []llm.ToolCall{
			{ID: "call-read", Name: "lookup_order"},
			{ID: "call-cancel", Name: toolTransfer},
		}},
	}
	s.agent.keepTurnLocked(p, "actually never mind", 0, nil, false)
	history := append([]llm.Message(nil), s.agent.history...)
	s.agent.mu.Unlock()

	s.False(callsOpen(history), "history must have no unanswered tool calls before a user turn")
	s.Require().Len(history, 5)
	s.Equal(llm.ToolResult, history[2].Role)
	s.Equal("call-read", history[2].ToolCallID)
	s.Contains(history[2].Content, "lookup_order")
	s.Equal(llm.ToolResult, history[3].Role)
	s.Equal("call-cancel", history[3].ToolCallID)
	s.Contains(history[3].Content, toolTransfer)
	s.Equal(llm.User, history[4].Role)

	// prepareTool for the non-cancelling tool must not overwrite the answered hold, and
	// prepareTool for the cancelling tool must remain cancellable by stopTools().
	readCtx, readCancel := s.agent.prepareTool(harness.ToolRequested{
		TurnID: "turn-1", Call: llm.ToolCall{ID: "call-read", Name: "lookup_order"},
	})
	defer readCancel()
	cancelCtx, cancelCancel := s.agent.prepareTool(harness.ToolRequested{
		TurnID: "turn-1", Call: llm.ToolCall{ID: "call-cancel", Name: toolTransfer},
	})
	defer cancelCancel()

	s.agent.stopTools()
	s.NoError(readCtx.Err(), "non-cancelling tool must still outlive stopTools")
	s.Error(cancelCtx.Err(), "cancelling tool answered by keepTurnLocked must still cancel on stopTools")

	// Late resolution of the cancelled tool must not append a duplicate ToolResult.
	s.agent.mu.Lock()
	hold := s.agent.toolHolds["call-cancel"]
	s.agent.resolveToolLocked(llm.ToolCall{ID: "call-cancel", Name: toolTransfer}, llm.TextParts("cancelled"), hold, true)
	after := append([]llm.Message(nil), s.agent.history...)
	s.agent.mu.Unlock()
	s.Len(after, 5, "cancelled already-answered tool must not append a duplicate ToolResult")
}

func (s *AgentSuite) TestSpeakSentenceReturnsNilOnTTSInterruptedWithoutEmittingError() {
	// A streaming TTS synthesis aborted in ttsrouter.Session.reserve() by a concurrent
	// barge-in returns ttsrouter.ErrInterrupted. speakSentence must balance a.utterances
	// and clear openTurn, and return nil so no spurious Error event is emitted.
	s.join(false)
	s.voice.mu.Lock()
	s.voice.refuses = ttsrouter.ErrInterrupted
	s.voice.mu.Unlock()

	err := s.agent.speakSentence("turn-1", "Hello there.", MessageSpan{Start: 0, End: 12})
	s.NoError(err)

	s.agent.mu.Lock()
	utterances := s.agent.utterances
	openTurn := s.agent.openTurn
	s.agent.mu.Unlock()
	s.Zero(utterances, "interrupted opening sentence must settle a.utterances back to 0")
	s.Empty(openTurn, "interrupted opening sentence must clear openTurn")
	s.Zero(countOf[Error](s.reported()), "ErrInterrupted must not emit a user-facing Error")
}

func (s *AgentSuite) TestSayAgainCoalescesStreamingChunksForNonStreamingFallback() {
	// When a streaming voice is replaced by a non-streaming fallback (wrapped in tts.InOrder),
	// sayAgain must drop empty flush items, coalesce consecutive chunks of the same synthesis,
	// and send Final: true so tts.InOrder speaks and completes without deadlocking.
	s.join(false)

	fallbackStub := newStubTTS(false)
	reg := ttsrouter.NewRegistry()
	reg.Register("stub", func(routing.Spec) (tts.TTS, error) { return fallbackStub, nil })
	router, err := ttsrouter.New(ttsrouter.Options{
		Config:   stubConfig(),
		Registry: reg,
		Logger:   slog.New(slog.DiscardHandler),
	})
	s.Require().NoError(err)
	s.T().Cleanup(router.Close)

	fallbackSession, err := router.Start(s.ctx, ttsrouter.Request{CustomerID: "acme", Target: "en-low-latency"})
	s.Require().NoError(err)
	s.T().Cleanup(func() { _ = fallbackSession.Close() })
	s.Require().False(fallbackSession.Streaming())

	held := &heldReply{
		turnID:  "turn-1",
		written: true,
		unsaid: []unsaidUtterance{
			{synthesisID: "turn-1", text: "First sentence.", message: MessageSpan{Start: 0, End: 15}, final: false, counts: true, counted: true},
			{synthesisID: "turn-1", text: "Second sentence.", message: MessageSpan{Start: 16, End: 32}, final: false, counts: false, counted: false},
			{synthesisID: "turn-1", text: "", message: MessageSpan{}, final: true, counts: false, counted: false},
		},
	}
	s.agent.mu.Lock()
	oldVoice := s.agent.tts
	s.agent.tts = fallbackSession
	s.agent.speakingTurn = "turn-1"
	s.agent.utterances = 1
	s.agent.held = held
	p := s.agent.pipe
	p.running.Add(1)
	s.agent.mu.Unlock()
	_ = oldVoice.Close()
	go s.agent.consumeTTS(p, fallbackSession)

	s.agent.sayAgain(fallbackSession, held)

	s.eventually(func() bool {
		s.agent.mu.Lock()
		defer s.agent.mu.Unlock()
		return s.agent.utterances == 0
	}, "non-streaming fallback never completed coalesced utterance (tts.InOrder deadlock)")

	fallbackStub.mu.Lock()
	said := append([]tts.Request(nil), fallbackStub.said...)
	fallbackStub.mu.Unlock()
	s.Require().Len(said, 1, "chunks of the same synthesis must coalesce into one Final: true request")
	s.True(said[0].Final)
	s.Equal("First sentence. Second sentence.", said[0].Text)
}

func (s *AgentSuite) TestActInterruptFollowedByAnswerDoesNotFireRespondQueued() {
	// When act() runs [ActInterrupt, ActAnswer(B)], abandonReply must not run respondQueued()
	// in between and launch an older queued turn Q before ActAnswer(B) executes.
	s.join(false)
	p := stt.Participant{ID: "alice"}

	// Seed a held queued turn Q and an active speaking reply A.
	s.agent.converse.hold(queuedCandidate{
		candidate: candidate{ID: "turn-Q", Participant: p, Text: "older queued question"},
		heard:     true,
	})
	s.agent.mu.Lock()
	s.agent.speakingTurn = "turn-A"
	s.agent.saying = "Long reply A."
	s.agent.mu.Unlock()

	s.agent.act([]Action{
		{Kind: ActInterrupt, Participant: p, TurnID: "turn-A"},
		{Kind: ActAnswer, Participant: p, Candidate: candidate{ID: "turn-B", Participant: p, Text: "new barge-in request"}},
	})

	s.eventually(func() bool { return len(s.model.requests()) == 1 }, "turn-B never ran")
	reqs := s.model.requests()
	s.Equal("turn-B", reqs[0].ID, "ActAnswer(B) must run directly without respondQueued launching turn-Q first")
}

func (s *AgentSuite) TestSayForWhileGeneratingAbandonsInFlightTurnWithoutWedgingGenerating() {
	// Calling Say() while a model reply is actively generating must abandon the generating
	// reply first so a.generating is cleared instead of wedging true when ResponseCompleted
	// arrives after speakingTurn moved on.
	s.join(false)
	p := stt.Participant{ID: "alice"}

	hold := make(chan struct{})
	defer close(hold)
	s.model.mu.Lock()
	s.model.holdCreate = hold
	s.model.mu.Unlock()

	s.speak(p)
	s.says(p, "start a slow reply")
	s.eventually(func() bool { return len(s.model.requests()) == 1 }, "reply never entered Create")

	s.Require().NoError(s.agent.Say(s.ctx, "Hold on one moment."))

	s.agent.mu.Lock()
	generating := s.agent.generating
	s.agent.mu.Unlock()
	s.False(generating, "Say() must abandon the in-flight generating reply instead of wedging a.generating=true")
}

func (s *AgentSuite) TestCloseDoesNotDeadlockWhenEventsChannelIsFull() {
	// If the caller stops draining Agent.Events() and the buffer fills up, Agent.Close()
	// must still return promptly instead of deadlocking on <-drained, a.turns.giveUp(), or Left.
	s.join(false)
	// Stop the suite's default event drainer by creating a dedicated agent with no reader.
	edge := newLoopbackEdge()
	agent, err := New(Options{
		Edge:       edge,
		CustomerID: "acme",
		STT:        s.agent.options.STT,
		STTTarget:  s.agent.options.STTTarget,
		LLM:        s.agent.options.LLM,
		LLMTarget:  s.agent.options.LLMTarget,
		TTS:        s.agent.options.TTS,
		TTSTarget:  s.agent.options.TTSTarget,
		Logger:     slog.New(slog.DiscardHandler),
	})
	s.Require().NoError(err)
	s.Require().NoError(agent.Join(s.ctx))

	// Fill the emitter buffer completely without draining agent.Events().
	for range eventBuffer + 5 {
		if !agent.emitter.SendWithin(Speaking{TurnID: "fill"}, 5*time.Millisecond) {
			break
		}
	}
	// Seed an open caller turn so a.turns.giveUp() tries to emit a Turn during Close().
	agent.turns.started("turn-open", kindCaller)

	done := make(chan error, 1)
	go func() {
		done <- agent.Close()
	}()
	select {
	case closeErr := <-done:
		s.NoError(closeErr)
	case <-time.After(3 * time.Second):
		s.Require().Fail("Agent.Close() deadlocked when Agent.Events() was full and unread")
	}
}

func (s *AgentSuite) TestQuiesceDropsHeldSpeculations() {
	// quiesce() must drop any held speculations before SetTools/SetSettings mutates
	// instructions or tools, so a stale speculation cannot be adopted after the swap.
	s.speculates = true
	s.delegates()
	s.join(true)
	p := stt.Participant{ID: "caller"}
	s.speak(p)

	pauseAsker{s.agent}.PreSpeculate(p, "check my account")
	s.eventually(func() bool { return len(s.model.requests()) == 1 }, "pre-EOT speculation never started")

	s.Require().NoError(s.agent.quiesce(s.ctx, true))
	s.agent.mu.Lock()
	remaining := len(s.agent.speculations)
	s.agent.mu.Unlock()
	s.agent.endSwitching()
	s.Zero(remaining, "quiesce must drop held speculations")
}

func (s *AgentSuite) TestAdoptPreEOTSpeculationRekeysHarnessUnderLockBeforeInterrupt() {
	// adoptSpeculation must Rekey the harness under a.mu before speakingTurn = ready.ID
	// becomes visible, so an immediate abandonReply calls ReleaseTalkedOver(ready.ID) and
	// marks notes claimed by the pre-EOT request quiet even before runSpeculation wakes.
	s.speculates = true
	s.delegates()
	s.join(true)
	p := stt.Participant{ID: "caller"}
	s.speak(p)

	// Seed a real pending note in the harness (Pending() == true) that PreSpeculate will claim
	// under its pre-EOT UUID when Respond() enters Create.
	s.agent.mu.Lock()
	h := s.agent.harness
	s.agent.mu.Unlock()
	h.Filter("seed", `<ask skill="unknown_skill">check</ask>`)
	h.Flush()
	s.Require().True(h.Pending(), "harness should hold a pending note before PreSpeculate")

	hold := make(chan struct{})
	defer close(hold)
	s.model.mu.Lock()
	s.model.holdCreate = hold
	s.model.mu.Unlock()

	pauseAsker{s.agent}.PreSpeculate(p, "check flights")
	s.eventually(func() bool { return len(s.model.requests()) == 1 }, "pre-EOT never reached Respond")
	s.Require().False(h.Pending(), "PreSpeculate should have claimed the pending note")

	s.agent.mu.Lock()
	var preID string
	var spec *speculation
	for id, sp := range s.agent.speculations {
		preID, spec = id, sp
	}
	delete(s.agent.speculations, preID)
	s.agent.speculations["turn-final"] = spec
	s.agent.mu.Unlock()

	s.Require().NotEmpty(preID)
	adopted, _ := s.agent.adoptSpeculation(candidate{ID: "turn-final", Participant: p, Text: "check flights"}, "")
	s.Require().True(adopted)

	// Caller interrupts while runSpeculation is still blocked inside Create (so its late Rekey
	// has not run). ReleaseTalkedOver("turn-final") must match the rekeyed note and mark it
	// quiet so it stays non-pending after Create unwinds on context cancel.
	s.True(s.agent.abandonReply(p, nil, interruption{cause: causeTalking}, false))
	s.agent.pumps.Wait()
	s.False(h.Pending(), "note claimed by adopted pre-EOT reply must be marked quiet by ReleaseTalkedOver, not released non-quiet under preID")
}

func (s *AgentSuite) TestDropToolCancelsRunningApprovedToolUnderConfirmTool() {
	// An approval-gated tool runs inside confirm_tool_call, so a.toolsRunning[confirmID] is
	// confirmTool while a.approvedRuns[callID] records {confirmation: confirmID, tool: name}.
	// dropTool(name) must cancel the running confirmation context.
	s.join(false)
	var mu sync.Mutex
	cancelled := false
	ctx, cancel := context.WithCancel(s.ctx)
	defer cancel()

	s.agent.mu.Lock()
	s.agent.toolsRunning = map[string]string{"confirm-1": confirmTool}
	s.agent.toolCancels = map[string]context.CancelFunc{
		"confirm-1": func() {
			mu.Lock()
			cancelled = true
			mu.Unlock()
			cancel()
		},
	}
	s.agent.approvedRuns = map[string]approvedRun{
		"orig-call-1": {confirmation: "confirm-1", tool: "wire_transfer"},
	}
	s.agent.mu.Unlock()

	s.agent.dropTool("wire_transfer")
	mu.Lock()
	wasCancelled := cancelled
	mu.Unlock()
	s.True(wasCancelled, "dropTool must cancel an approved tool running under confirm_tool_call")
	s.Error(ctx.Err())
}

func (s *AgentSuite) TestWaitBeforeEmitterClosePreservesHealthyTeardownAndUnblocksStalled() {
	// A slow teardown (> closeSendWait) with an active consumer must not close the emitter
	// early so final Turn and Left events still deliver, while a Send blocked on a full
	// buffer with zero drain progress across closeSendWait must close the emitter to unblock.
	synctest.Test(s.T(), func(t *testing.T) {
		healthy := &Agent{emitter: emit.New[Event](2)}
		defer healthy.emitter.Close()

		done := make(chan struct{})
		go func() {
			time.Sleep(3 * closeSendWait)
			close(done)
		}()
		healthy.waitBeforeEmitterClose(true, done)

		if !healthy.emitter.SendWithin(Left{At: time.Now()}, time.Second) {
			t.Fatal("slow healthy teardown closed emitter early, dropping Left")
		}
		if _, ok := (<-healthy.emitter.Events()).(Left); !ok {
			t.Fatal("expected Left event after slow healthy teardown")
		}
	})

	synctest.Test(s.T(), func(t *testing.T) {
		stalled := &Agent{emitter: emit.New[Event](1)}
		defer stalled.emitter.Close()
		stalled.emitter.Send(Speaking{TurnID: "fill"})

		done := make(chan struct{})
		go func() {
			defer close(done)
			stalled.emitter.Send(Speaking{TurnID: "blocked"})
		}()
		synctest.Wait()

		stalled.waitBeforeEmitterClose(true, done)
		if stalled.emitter.SendWithin(Left{At: time.Now()}, time.Millisecond) {
			t.Fatal("stalled consumer should have caused waitBeforeEmitterClose to close emitter")
		}
	})
}

func (s *AgentSuite) TestSpeakWholeAndCloseUtteranceHandleTTSInterruptedWithoutFailure() {
	// When barge-in cancels a TTS reserve() with ttsrouter.ErrInterrupted, sayFor,
	// backchannel, sayComposed, askLocked, and closeUtterance must clean up unspoken state
	// without emitting a user-facing Error or returning a failure.
	s.join(true)
	p := stt.Participant{ID: "alice"}

	s.voice.mu.Lock()
	s.voice.refuses = ttsrouter.ErrInterrupted
	s.voice.mu.Unlock()

	// 1. Say / sayFor
	s.Require().NoError(s.agent.Say(s.ctx, "Welcome aboard."))
	s.agent.mu.Lock()
	s.Empty(s.agent.opened, "interrupted opening Say must not stay in opened")
	s.Empty(s.agent.speakingTurn)
	s.Zero(s.agent.utterances)
	s.agent.mu.Unlock()

	// 2. backchannel
	s.agent.backchannel(p, "uh-huh")
	s.agent.mu.Lock()
	s.Empty(s.agent.speakingTurn)
	s.Zero(s.agent.utterances)
	s.agent.mu.Unlock()

	// 3. sayComposed
	s.agent.sayComposed(p, "Still checking on that.", idlePurpose, time.Now().Add(time.Second))
	s.agent.mu.Lock()
	s.Empty(s.agent.history, "interrupted sayComposed must not remain in history")
	s.Empty(s.agent.speakingTurn)
	s.Zero(s.agent.utterances)
	s.agent.mu.Unlock()

	// 4. askLocked
	entry := &approval{state: approvalStateQueued}
	s.agent.mu.Lock()
	s.agent.approvals = map[string]*approval{"call-1": entry}
	err := s.agent.askLocked("turn-ask", "Should I proceed?", []*approval{entry})
	s.Require().NoError(err)
	s.agent.mu.Lock()
	s.True(entry.cut, "interrupted approval question must be marked cut")
	s.Equal(approvalStateAsked, entry.state)
	s.Empty(s.agent.history, "interrupted approval question must not remain in history")
	s.Empty(s.agent.speakingTurn)
	s.Zero(s.agent.utterances)
	s.agent.mu.Unlock()

	// 5. closeUtterance
	s.agent.openTurn = "turn-stream"
	s.NoError(s.agent.closeUtterance("turn-stream"))

	s.voice.mu.Lock()
	attempts := len(s.voice.said)
	s.voice.mu.Unlock()
	s.Equal(5, attempts, "all five TTS entry points must have reached Synthesize")

	events := s.reported()
	s.Zero(countOf[Error](events), "ErrInterrupted must never emit an Error event")
	s.Zero(countOf[Backchannel](events), "interrupted backchannel must not emit Backchannel")
	s.Zero(countOf[Responded](events), "interrupted composed/approval lines must not emit Responded")
}

func (s *AgentSuite) TestOverAgentSecondOpinionPromptToolChoiceAndCleanup() {
	// An over-agent second opinion must send TalkedThroughNote without the contradictory
	// UnifiedNote/UnifiedReminder instructions, switch off tool calls via tool_choice="none"
	// while keeping tools offered for prefix caching, run ReadOnly (Store=false), and clean
	// up its speculation entry immediately after reading the lead tag.
	s.runner = &stubToolRunner{result: "sunny"}
	s.tools = harness.Tools{Tools: []harness.Tool{{
		Name:        "lookup_weather",
		Description: "Look up weather",
		Parameters:  map[string]any{"type": "object"},
	}}}
	release := s.talkedThrough("That makes sense.", "[ignore]", "unused")
	defer close(release)

	s.eventually(func() bool { return len(s.model.requests()) == 1 }, "over-agent second opinion never ran")
	req := s.model.requests()[0]
	hasText := func(needle string) bool {
		return slices.ContainsFunc(req.Input, func(m llm.Message) bool {
			return strings.Contains(m.Content, needle)
		})
	}
	s.True(hasText(harness.TalkedThroughNote), "over-agent second opinion must carry TalkedThroughNote")
	s.False(hasText(harness.UnifiedNote), "over-agent second opinion must not prepend UnifiedNote")
	s.False(hasText(harness.UnifiedReminder), "over-agent second opinion must not append UnifiedReminder")
	s.NotEmpty(req.Tools, "tools must remain in request prefix for prompt caching")
	s.Equal("none", req.ToolChoice, "over-agent second opinion must disable tool calls via tool_choice")
	s.False(req.Store, "over-agent second opinion must stay read-only")
}

func (s *AgentSuite) TestOverAgentRunSpeculationCancelsAndCleansUpWithoutRelease() {
	// Direct regression check for the early return in runSpeculation: even when nothing sends
	// on spec.release (no consumeHarness/dropSpeculation), an over-agent runSpeculation must
	// cancel its context, close its stream, remove itself from a.speculations, and return.
	s.join(true)
	s.model.mu.Lock()
	s.model.reply = []string{"[ignore] extra tail"}
	s.model.mu.Unlock()

	ctx, cancel := context.WithCancel(s.ctx)
	defer cancel()
	s.agent.mu.Lock()
	h, m := s.agent.harness, s.agent.llm
	spec := &speculation{
		id:      "spec-over-agent",
		ready:   candidate{ID: "cand-over-agent", Participant: stt.Participant{ID: "alice"}, Text: "That makes sense."},
		harness: h,
		model:   m,
		turn: harness.Turn{
			ID:       "cand-over-agent",
			History:  []llm.Message{{Role: llm.User, Content: "That makes sense."}},
			Note:     harness.TalkedThroughNote,
			NoTools:  true,
			ReadOnly: true,
		},
		startedAt: time.Now(),
		ctx:       ctx,
		cancel:    cancel,
		release:   make(chan bool, 1),
		unified:   true,
		opinion:   overAgent,
	}
	s.agent.speculations[spec.ready.ID] = spec
	s.agent.pumps.Add(1)
	s.agent.mu.Unlock()

	done := make(chan struct{})
	go func() {
		defer close(done)
		s.agent.runSpeculation(spec)
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		s.Require().Fail("over-agent runSpeculation blocked waiting on spec.release instead of closing immediately")
	}
	s.Error(ctx.Err(), "over-agent runSpeculation must cancel its context immediately after ruleFromLead")
	s.agent.mu.Lock()
	_, stillStored := s.agent.speculations[spec.ready.ID]
	s.agent.mu.Unlock()
	s.False(stillStored, "over-agent runSpeculation must remove itself from a.speculations without waiting for dropSpeculation")
}

func (s *AgentSuite) TestAfterStopSecondOpinionUsesStoppedNoteWithoutUnifiedBias() {
	// After a stop over the agent, StoppedNote states its own [ignore]/[respond] contract and
	// must not be paired with UnifiedNote or UnifiedReminder pulling a bare "Stop." towards [respond].
	s.onFakeClock(func() {
		participant := stt.Participant{ID: "alice"}
		s.stoppedOver(participant, "Stop.", "Stop.", "[ignore]")

		s.eventually(func() bool { return len(s.model.requests()) == 2 }, "after-stop second opinion never ran")
		req := s.model.requests()[1]
		hasText := func(needle string) bool {
			return slices.ContainsFunc(req.Input, func(m llm.Message) bool {
				return strings.Contains(m.Content, needle)
			})
		}
		s.True(hasText(harness.StoppedNote), "after-stop request must include StoppedNote")
		s.False(hasText(harness.UnifiedNote), "after-stop request must not prepend UnifiedNote")
		s.False(hasText(harness.UnifiedReminder), "after-stop request must not append UnifiedReminder")
	})
}
