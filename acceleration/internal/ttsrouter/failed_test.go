package ttsrouter

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tts"
)

// billedVoice is a session over a provider that charges 50 micros per character. Its gate keeps
// each reservation so that the test can check it.
type billedVoice struct {
	*Session
	suite *TTSRouterSuite
	gate  *blockingReserver
	logs  bytes.Buffer
	spent *routing.Spent
}

func (s *TTSRouterSuite) billedVoice(provider tts.TTS) *billedVoice {
	config := routing.ProviderConfig{Provider: provider.Provider(), Model: provider.Model(), Price: routing.Price{PerMillionChars: 50}}
	prices, err := routing.Prices(routing.Config{routing.TTS: {Providers: []routing.ProviderConfig{config}}}, slog.New(slog.DiscardHandler))
	s.Require().NoError(err)
	voice := &billedVoice{suite: s, gate: &blockingReserver{in: make(chan struct{}, 1), release: make(chan struct{})}, spent: new(routing.Spent)}
	logger := slog.New(slog.NewJSONHandler(&voice.logs, nil))
	writer := routing.NewWriter(routing.WriterOptions{Store: new(store.Store), Gate: voice.gate, Logger: logger})
	// The writer is closed, so it logs each whole row instead of storing it, and the test needs no database.
	writer.Close(context.Background())
	recorder := routing.NewRecorderOn(routing.TTS, writer, prices, slog.New(slog.DiscardHandler))
	voice.Session = newSession(s.ctx, provider, config, routing.Owner{CustomerID: "acme", Spent: voice.spent}, recorder, logger)
	s.T().Cleanup(func() { _ = voice.Close() })
	return voice
}

func (v *billedVoice) say(id, text string) {
	v.suite.Require().NoError(v.Synthesize(tts.Request{ID: id, Text: text, Final: true}))
}

// billed closes the session and returns its rows in order. It also checks that each timing line and
// the caller's total match the rows, and that a free row keeps nothing reserved.
func (v *billedVoice) billed() []store.Request {
	v.suite.settled(v.Session)
	logged := v.logs.String()
	var rows []store.Request
	var total int64
	for line := range strings.Lines(logged) {
		var lost struct {
			Row string `json:"row_hex"`
		}
		v.suite.Require().NoError(json.Unmarshal([]byte(line), &lost))
		if lost.Row == "" {
			continue
		}
		raw, err := hex.DecodeString(lost.Row)
		v.suite.Require().NoError(err)
		var row store.Request
		v.suite.Require().NoError(json.Unmarshal(raw, &row))
		rows = append(rows, row)
		total += row.CostMicros
		if row.CostMicros == 0 {
			v.suite.NotContains(v.gate.reserved, row.UsageID)
		}
	}
	lines := v.suite.synthesisLines(bytes.NewBufferString(logged))
	v.suite.Require().Len(lines, len(rows))
	for i, row := range rows {
		v.suite.EqualValues(row.CostMicros, lines[i]["cost_micros"])
		v.suite.Equal(row.Success, lines[i]["success"])
		v.suite.Equal(row.ErrorCode, lines[i]["error_code"])
	}
	spent, _, _ := v.spent.Total()
	v.suite.Equal(total, spent)
	return rows
}

func (s *TTSRouterSuite) free(row store.Request, operation, code string) {
	s.Equal(operation, row.OperationID)
	s.False(row.Success)
	s.Equal(code, row.ErrorCode)
	s.Zero(row.CostMicros)
	s.Zero(row.BaseCostMicros, "the margin report reads the vendor's cost")
	s.Zero(row.Characters)
}

func (s *TTSRouterSuite) charged(row store.Request, operation, code string, characters int64) {
	s.Equal(operation, row.OperationID)
	s.Equal(code == "", row.Success)
	s.Equal(code, row.ErrorCode)
	s.Equal(characters, row.Characters)
	s.Equal(characters*50, row.CostMicros)
	s.NotZero(row.BaseCostMicros)
}

func (s *TTSRouterSuite) TestASynthesisItsProviderFailedWithNoAudioIsNotCharged() {
	provider := newStubTTS()
	voice := s.billedVoice(provider)
	voice.say("u1", "hello")
	provider.emitter.Send(tts.SynthesisStarted{SynthesisID: "u1", At: time.Now()})
	failure := tts.Error{SynthesisID: "u1", Context: "server", Err: errors.New("Invalid API key")}
	provider.emitter.Send(failure)
	provider.emitter.Send(tts.SynthesisComplete{SynthesisID: "u1", Characters: 5, Interrupted: true, Failure: &failure})

	rows := voice.billed()
	s.Require().Len(rows, 1)
	s.free(rows[0], "u1", "server")
	line := s.synthesisLines(&voice.logs)[0]
	s.EqualValues(5, line["characters"], "the line still says how much text was sent")
	s.Equal("Invalid API key", line["error"])
}

func (s *TTSRouterSuite) TestASynthesisWhoseConnectionFailedWithNoAudioIsNotCharged() {
	provider := newStubTTS()
	voice := s.billedVoice(provider)
	voice.say("u1", "hello")
	provider.emitter.Send(tts.SynthesisComplete{SynthesisID: "u1", Characters: 5, Interrupted: true,
		Failure: &tts.Error{Context: "read", Err: errors.New("socket reset")}})

	rows := voice.billed()
	s.Require().Len(rows, 1)
	s.free(rows[0], "u1", "read")
	line := s.synthesisLines(&voice.logs)[0]
	s.EqualValues(5, line["characters"], "the line still says how much text was sent")
	s.Equal("socket reset", line["error"])
}

func (s *TTSRouterSuite) TestAnErrorThatNamedTheSynthesisIsKeptOverItsConnectionsFailure() {
	provider := newStubTTS()
	voice := s.billedVoice(provider)
	voice.say("u1", "hello")
	provider.emitter.Send(tts.SynthesisStarted{SynthesisID: "u1", At: time.Now()})
	provider.emitter.Send(tts.Error{SynthesisID: "u1", Context: "server", Err: errors.New("bad text")})
	provider.emitter.Send(tts.SynthesisComplete{SynthesisID: "u1", Characters: 5, Interrupted: true,
		Failure: &tts.Error{Context: "read", Err: errors.New("socket reset")}})

	rows := voice.billed()
	s.Require().Len(rows, 1)
	s.free(rows[0], "u1", "server")
	s.Equal("bad text", s.synthesisLines(&voice.logs)[0]["error"])
}

func (s *TTSRouterSuite) TestAnErrorThatNamedTheSynthesisAndDidNotEndItLeavesItCharged() {
	provider := newStubTTS()
	voice := s.billedVoice(provider)
	voice.say("u1", "hello")
	provider.emitter.Send(tts.SynthesisStarted{SynthesisID: "u1", At: time.Now()})
	provider.emitter.Send(tts.Error{SynthesisID: "u1", Context: "audio", Err: errors.New("bad chunk")})
	provider.emitter.Send(tts.SynthesisComplete{SynthesisID: "u1", Characters: 5})

	rows := voice.billed()
	s.Require().Len(rows, 1)
	s.charged(rows[0], "u1", "audio", 5)
}

func (s *TTSRouterSuite) TestAnErrorThatNamesNoSynthesisLeavesThemCharged() {
	provider := newStubTTS()
	voice := s.billedVoice(provider)
	voice.say("cut", "hello")
	provider.emitter.Send(tts.SynthesisStarted{SynthesisID: "cut", At: time.Now()})
	provider.emitter.Send(tts.Error{Context: "server", Err: errors.New("Invalid context")})
	voice.say("later", "bye")
	provider.emitter.Send(tts.SynthesisComplete{SynthesisID: "cut", Characters: 5, Interrupted: true})
	provider.emitter.Send(tts.SynthesisComplete{SynthesisID: "later", Characters: 3})

	rows := voice.billed()
	s.Require().Len(rows, 3)
	s.free(rows[0], "", "server")
	s.charged(rows[1], "cut", "", 5)
	s.charged(rows[2], "later", "", 3)
}

func (s *TTSRouterSuite) TestASynthesisWithNoAudioAndNoFailureIsChargedAsBefore() {
	provider := newStubTTS()
	voice := s.billedVoice(provider)
	voice.say("cut", "hello")
	voice.say("whole", "bye")
	provider.emitter.Send(tts.SynthesisComplete{SynthesisID: "cut", Characters: 5, Interrupted: true})
	provider.emitter.Send(tts.SynthesisComplete{SynthesisID: "whole", Characters: 3})

	rows := voice.billed()
	s.Require().Len(rows, 2)
	s.charged(rows[0], "cut", "", 5)
	s.charged(rows[1], "whole", "", 3)
}

func (s *TTSRouterSuite) TestAFailureAfterSomeAudioIsChargedAsBefore() {
	provider := newStubTTS()
	voice := s.billedVoice(provider)
	voice.say("named", "hello")
	voice.say("dropped", "bye")
	provider.emitter.Send(tts.SynthesisStarted{SynthesisID: "named", At: time.Now()})
	provider.emitter.Send(tts.Error{SynthesisID: "named", Context: "audio", Err: errors.New("cut off")})
	provider.emitter.Send(tts.SynthesisComplete{SynthesisID: "named", Characters: 5, AudioDurationMs: 0.5})
	provider.emitter.Send(tts.SynthesisComplete{SynthesisID: "dropped", Characters: 3, AudioDurationMs: 0.5, Interrupted: true,
		Failure: &tts.Error{Fatal: true, Err: errors.New("socket reset")}})

	rows := voice.billed()
	s.Require().Len(rows, 2)
	s.charged(rows[0], "named", "audio", 5)
	s.charged(rows[1], "dropped", "", 3)
}

// textWhileSettling adds "bye" to an utterance that has sent "hello", and lets settle run while
// the new text is still being reserved.
func (s *TTSRouterSuite) textWhileSettling(provider *stubTTS, settle func(voice *billedVoice)) *billedVoice {
	voice := s.billedVoice(provider)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	voice.gate.hold = true
	sent := make(chan error, 1)
	go func() { sent <- voice.Synthesize(tts.Request{ID: "u1", Text: "bye", Final: true}) }()
	s.arrives(voice.gate.in)
	settle(voice)
	voice.gate.mu.Lock()
	voice.gate.hold = false
	voice.gate.mu.Unlock()
	close(voice.gate.release)
	select {
	case err := <-sent:
		s.Require().NoError(err)
	case <-time.After(5 * time.Second):
		s.FailNow("the text was never sent")
	}
	return voice
}

func (s *TTSRouterSuite) arrives(signal <-chan struct{}) {
	select {
	case <-signal:
	case <-time.After(5 * time.Second):
		s.FailNow("timed out waiting for a reservation")
	}
}

// heard returns how much audio came before the next completion. The router forwards a completion
// after it records the row.
func (v *billedVoice) heard() (ms float64) {
	deadline := time.After(5 * time.Second)
	for {
		select {
		case event := <-v.Events():
			switch typed := event.(type) {
			case tts.AudioChunk:
				ms += typed.Audio.DurationMs()
			case tts.SynthesisComplete:
				return ms
			}
		case <-deadline:
			v.suite.FailNow("no synthesis completed")
		}
	}
}

func (s *TTSRouterSuite) TestTextReservedAsItsSentenceFailsIsASentenceOfItsOwn() {
	provider := newStubTTS()
	voice := s.textWhileSettling(provider, func(voice *billedVoice) {
		provider.emitter.Send(tts.SynthesisComplete{SynthesisID: "u1", Characters: 5, Interrupted: true,
			Failure: &tts.Error{Context: "read", Err: errors.New("socket reset")}})
		voice.heard()
	})
	s.Len(voice.gate.reserved, 1, "only the new sentence is held")
	provider.emitter.Send(tts.SynthesisComplete{SynthesisID: "u1", Characters: 3, AudioDurationMs: 300})

	rows := voice.billed()
	s.Require().Len(rows, 2)
	s.free(rows[0], "u1", "read")
	s.charged(rows[1], "u1", "", 3)
	s.NotEqual(rows[0].UsageID, rows[1].UsageID)
	s.Len(voice.gate.reserved, 1)
	s.Contains(voice.gate.reserved, rows[1].UsageID)
}

func (s *TTSRouterSuite) TestTextReservedAsItsSentenceSettlesIsChargedOnce() {
	provider := newStubTTS()
	voice := s.textWhileSettling(provider, func(voice *billedVoice) {
		provider.emitter.Send(tts.SynthesisComplete{SynthesisID: "u1", Characters: 5, AudioDurationMs: 500})
		voice.heard()
	})
	provider.emitter.Send(tts.SynthesisComplete{SynthesisID: "u1", Characters: 3, AudioDurationMs: 300})

	rows := voice.billed()
	s.Require().Len(rows, 2)
	s.charged(rows[0], "u1", "", 5)
	s.charged(rows[1], "u1", "", 3)
}

func (s *TTSRouterSuite) TestNothingStaysReservedForTextRefusedAsItsSentenceSettles() {
	provider := newStubTTS()
	voice := s.billedVoice(provider)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	voice.gate.hold = true
	sent := make(chan error, 1)
	go func() { sent <- voice.Synthesize(tts.Request{ID: "u1", Text: "bye", Final: true}) }()
	s.arrives(voice.gate.in)
	s.Require().NoError(voice.Interrupt())
	provider.emitter.Send(tts.SynthesisComplete{SynthesisID: "u1", Characters: 5, Interrupted: true,
		Failure: &tts.Error{Context: "read", Err: errors.New("socket reset")}})
	voice.heard()
	close(voice.gate.release)
	select {
	case err := <-sent:
		s.Require().ErrorIs(err, ErrInterrupted)
	case <-time.After(5 * time.Second):
		s.FailNow("the text was never refused")
	}

	rows := voice.billed()
	s.Require().Len(rows, 1)
	s.free(rows[0], "u1", "read")
	s.Empty(voice.gate.reserved)
}

func (s *TTSRouterSuite) TestTextRefusedForMoneyLeavesTheHoldOfWhatWasSent() {
	provider := newStubTTS()
	voice := s.billedVoice(provider)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	voice.gate.refuse = errors.New("no credit left")

	s.ErrorIs(voice.Synthesize(tts.Request{ID: "u1", Text: "bye"}), voice.gate.refuse)

	s.Require().Len(voice.gate.reserved, 1)
	for _, held := range voice.gate.reserved {
		s.EqualValues(250, held)
	}
}

func (s *TTSRouterSuite) TestTextRefusedForMoneyDuringABargeInSaysItWasRefused() {
	voice := s.billedVoice(newStubTTS())
	voice.gate.hold, voice.gate.refuse = true, errors.New("no credit left")
	sent := make(chan error, 1)
	go func() { sent <- voice.Synthesize(tts.Request{ID: "u1", Text: "hello", Final: true}) }()
	s.arrives(voice.gate.in)
	s.Require().NoError(voice.Interrupt())
	close(voice.gate.release)

	select {
	case err := <-sent:
		s.ErrorIs(err, voice.gate.refuse)
	case <-time.After(5 * time.Second):
		s.FailNow("the text was never refused")
	}
}

// takingTTS runs taking when the session hands it a text, before it takes the text.
type takingTTS struct {
	*stubTTS
	taking func(request tts.Request) error
}

func (t *takingTTS) Synthesize(request tts.Request) error {
	if t.taking == nil {
		return nil
	}
	return t.taking(request)
}

// ends completes "u1" and waits until the session has settled it.
func (v *billedVoice) ends(provider *takingTTS, complete tts.SynthesisComplete) {
	complete.SynthesisID = "u1"
	provider.emitter.Send(complete)
	v.heard()
}

// heldFor checks that nothing is held for text that has no row.
func (v *billedVoice) heldFor(rows []store.Request) {
	var ids []uuid.UUID
	for _, row := range rows {
		ids = append(ids, row.UsageID)
	}
	for id := range v.gate.reserved {
		v.suite.Contains(ids, id)
	}
}

func (s *TTSRouterSuite) TestTextTheVoiceTakesAfterItsSentenceFailedIsASentenceOfItsOwn() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	provider.taking = func(tts.Request) error {
		voice.ends(provider, tts.SynthesisComplete{Characters: 5, Interrupted: true,
			Failure: &tts.Error{Context: "read", Err: errors.New("socket reset")}})
		return nil
	}
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "bye"}))
	s.Require().Len(voice.gate.reserved, 1)
	for _, held := range voice.gate.reserved {
		s.EqualValues(150, held)
	}
	provider.taking = nil
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "more", Final: true}))
	voice.ends(provider, tts.SynthesisComplete{Characters: 7, AudioDurationMs: 700})

	rows := voice.billed()
	s.Require().Len(rows, 2)
	s.free(rows[0], "u1", "read")
	s.charged(rows[1], "u1", "", 7)
	voice.heldFor(rows)
}

// The voice ends u1 and takes more text for its id before the session has read the completion.
func (s *TTSRouterSuite) TestTextTheVoiceTookBeforeTheCompletionWasReadIsASentenceOfItsOwn() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "bye"}))
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "more"}))
	provider.emitter.Send(tts.SynthesisStarted{SynthesisID: "u1", At: time.Now()})
	voice.ends(provider, tts.SynthesisComplete{Characters: 5, Interrupted: true,
		Failure: &tts.Error{Context: "read", Err: errors.New("socket reset")}})
	s.Require().Len(voice.gate.reserved, 1)
	for _, held := range voice.gate.reserved {
		s.EqualValues(350, held)
	}
	voice.say("u1", "")
	voice.ends(provider, tts.SynthesisComplete{Characters: 7, AudioDurationMs: 700})

	rows := voice.billed()
	s.Require().Len(rows, 2)
	s.free(rows[0], "u1", "read")
	s.charged(rows[1], "u1", "", 7)
	voice.heldFor(rows)
}

func (s *TTSRouterSuite) TestAnEmptyFinalTextIsNotASentenceOfItsOwn() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	voice.say("u1", "")
	voice.ends(provider, tts.SynthesisComplete{Characters: 5, AudioDurationMs: 500})
	provider.emitter.Send(tts.SynthesisComplete{SynthesisID: "u1", Characters: 5, AudioDurationMs: 500})

	rows := voice.billed()
	s.Require().Len(rows, 1, "the second completion is a repeat")
	s.charged(rows[0], "u1", "", 5)
}

// A barge-in ends every sentence, so text said after it is not part of one that was split off.
func (s *TTSRouterSuite) TestTextAfterABargeInDoesNotJoinASentenceThatWasSplitOff() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "bye"}))
	s.Require().NoError(voice.Interrupt())
	voice.ends(provider, tts.SynthesisComplete{Characters: 5, AudioDurationMs: 500})
	voice.say("u1", "more")
	s.Contains(slices.Collect(maps.Values(voice.gate.reserved)), int64(200), "it has a hold of its own")
	voice.ends(provider, tts.SynthesisComplete{Characters: 3, Interrupted: true,
		Failure: &tts.Error{Context: "read", Err: errors.New("socket reset")}})
	voice.ends(provider, tts.SynthesisComplete{Characters: 4, AudioDurationMs: 400})

	rows := voice.billed()
	s.Require().Len(rows, 3)
	s.charged(rows[0], "u1", "", 5)
	s.free(rows[1], "u1", "read")
	s.charged(rows[2], "u1", "", 4)
}

func (s *TTSRouterSuite) TestASentenceThatWasSplitOffSettlesBeforeTheOneSaidAfterABargeIn() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "bye"}))
	s.Require().NoError(voice.Interrupt())
	voice.say("u1", "more")
	voice.ends(provider, tts.SynthesisComplete{Characters: 5, AudioDurationMs: 500})
	voice.ends(provider, tts.SynthesisComplete{Characters: 3, AudioDurationMs: 300})
	voice.ends(provider, tts.SynthesisComplete{Characters: 4, AudioDurationMs: 400})

	rows := voice.billed()
	s.Require().Len(rows, 3)
	s.charged(rows[0], "u1", "", 5)
	s.charged(rows[1], "u1", "", 3)
	s.charged(rows[2], "u1", "", 4)
}

func (s *TTSRouterSuite) TestTextTheVoiceTookBeforeItsSentenceSettledIsChargedWithIt() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	provider.taking = func(tts.Request) error {
		voice.ends(provider, tts.SynthesisComplete{Characters: 8, AudioDurationMs: 800})
		return nil
	}
	voice.say("u1", "bye")

	rows := voice.billed()
	s.Require().Len(rows, 1)
	s.charged(rows[0], "u1", "", 8)
	voice.heldFor(rows)
}

func (s *TTSRouterSuite) TestASpaceTheVoiceTrimmedDoesNotMoveATextItTook() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	provider.taking = func(tts.Request) error {
		voice.ends(provider, tts.SynthesisComplete{Characters: 5, Uncounted: 1, AudioDurationMs: 800})
		return nil
	}
	voice.say("u1", " ")

	rows := voice.billed()
	s.Require().Len(rows, 1)
	s.charged(rows[0], "u1", "", 6)
}

func (s *TTSRouterSuite) TestTextTheVoiceCountedAndCouldNotSendIsNotCharged() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	broken := errors.New("broken pipe")
	provider.taking = func(tts.Request) error {
		voice.ends(provider, tts.SynthesisComplete{Characters: 8, Uncounted: -3, AudioDurationMs: 500})
		return broken
	}
	s.ErrorIs(voice.Synthesize(tts.Request{ID: "u1", Text: "bye", Final: true}), broken)

	rows := voice.billed()
	s.Require().Len(rows, 1)
	s.charged(rows[0], "u1", "", 5)
	voice.heldFor(rows)
}

func (s *TTSRouterSuite) TestTheFirstTextOfASentenceIsChargedWhenItSettlesBeforeTheVoiceCountsIt() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	provider.taking = func(tts.Request) error {
		voice.ends(provider, tts.SynthesisComplete{Interrupted: true})
		return nil
	}
	voice.say("u1", "hello")

	rows := voice.billed()
	s.Require().Len(rows, 1)
	s.charged(rows[0], "u1", "", 5)
	voice.heldFor(rows)
}

func (s *TTSRouterSuite) TestAVoiceThatTakesWholeSentencesIsChargedForAllOfOne() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	provider.perSentence = true
	voice := s.billedVoice(provider)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	provider.taking = func(tts.Request) error {
		voice.ends(provider, tts.SynthesisComplete{Characters: 5, AudioDurationMs: 800})
		return nil
	}
	voice.say("u1", "bye")

	rows := voice.billed()
	s.Require().Len(rows, 1)
	s.charged(rows[0], "u1", "", 8)
}

func (s *TTSRouterSuite) TestNothingStaysReservedWhenTheNewSentenceSettlesBeforeTheVoiceReturns() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	provider.taking = func(tts.Request) error {
		voice.ends(provider, tts.SynthesisComplete{Characters: 5, AudioDurationMs: 500})
		voice.ends(provider, tts.SynthesisComplete{Characters: 3, AudioDurationMs: 300})
		return nil
	}
	voice.say("u1", "bye")

	rows := voice.billed()
	s.Require().Len(rows, 2)
	s.charged(rows[0], "u1", "", 5)
	s.charged(rows[1], "u1", "", 3)
	voice.heldFor(rows)
}

// The voice refuses "bye". The sentence fails while the session holds again what "hello" costs.
func (s *TTSRouterSuite) TestNothingStaysReservedWhenASentenceFailsWhileItsHoldIsPutBack() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	broken := errors.New("broken pipe")
	provider.taking = func(tts.Request) error {
		voice.gate.hold = true
		return broken
	}
	sent := make(chan error, 1)
	go func() { sent <- voice.Synthesize(tts.Request{ID: "u1", Text: "bye"}) }()
	s.arrives(voice.gate.in)
	voice.ends(provider, tts.SynthesisComplete{Characters: 5, Interrupted: true,
		Failure: &tts.Error{Context: "read", Err: errors.New("socket reset")}})
	close(voice.gate.release)
	select {
	case err := <-sent:
		s.ErrorIs(err, broken)
	case <-time.After(5 * time.Second):
		s.FailNow("the text was never refused")
	}

	rows := voice.billed()
	s.Require().Len(rows, 1)
	s.free(rows[0], "u1", "read")
	s.Empty(voice.gate.reserved)
}

// Two texts wait for the voice when their sentence settles. The voice says the first in a second
// utterance and the other in a third.
func (s *TTSRouterSuite) TestTwoTextsTheVoiceTakesInTwoNewUtterancesAreEachChargedOnce() {
	provider := &takingTTS{stubTTS: newStubTTS()}
	voice := s.billedVoice(provider)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	taking := make(chan string, 2)
	take := map[string]chan struct{}{"bye": make(chan struct{}), "more": make(chan struct{})}
	provider.taking = func(request tts.Request) error {
		taking <- request.Text
		<-take[request.Text]
		return nil
	}
	sent := map[string]chan error{"bye": make(chan error, 1), "more": make(chan error, 1)}
	for _, text := range []string{"bye", "more"} {
		go func() { sent[text] <- voice.Synthesize(tts.Request{ID: "u1", Text: text}) }()
		s.Equal(text, <-taking)
	}

	voice.ends(provider, tts.SynthesisComplete{Characters: 5, AudioDurationMs: 500})
	close(take["bye"])
	s.Require().NoError(<-sent["bye"])
	voice.ends(provider, tts.SynthesisComplete{Characters: 3, AudioDurationMs: 300})
	close(take["more"])
	s.Require().NoError(<-sent["more"])
	voice.ends(provider, tts.SynthesisComplete{Characters: 4, AudioDurationMs: 400})

	rows := voice.billed()
	s.Require().Len(rows, 3)
	s.charged(rows[0], "u1", "", 5)
	s.charged(rows[1], "u1", "", 3)
	s.charged(rows[2], "u1", "", 4)
	voice.heldFor(rows)
}
