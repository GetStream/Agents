package ttsrouter

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"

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
			v.suite.NotContains(v.gate.held(), row.UsageID)
		}
	}
	// A text that never completed has a line with no cost, and no row.
	lines := slices.DeleteFunc(v.suite.synthesisLines(bytes.NewBufferString(logged)), func(line map[string]any) bool {
		return line["cost_micros"] == nil && !slices.ContainsFunc(rows, func(row store.Request) bool {
			return row.OperationID == line["operation"]
		})
	})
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
	voice.reserves(150, 250)
	provider.emitter.Send(tts.SynthesisComplete{SynthesisID: "u1", Characters: 3, AudioDurationMs: 300})

	rows := voice.billed()
	s.Require().Len(rows, 2)
	s.free(rows[0], "u1", "read")
	s.charged(rows[1], "u1", "", 8)
	s.NotEqual(rows[0].UsageID, rows[1].UsageID)
	voice.heldFor(rows)
	s.Contains(voice.gate.held(), rows[1].UsageID)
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

	voice.reserves(250)
	rows := voice.billed()
	s.Require().Len(rows, 1)
	s.free(rows[0], "u1", "read")
	voice.heldFor(rows)
}

func (s *TTSRouterSuite) TestTextRefusedForMoneyLeavesTheHoldOfWhatWasSent() {
	provider := newStubTTS()
	voice := s.billedVoice(provider)
	s.Require().NoError(voice.Synthesize(tts.Request{ID: "u1", Text: "hello"}))
	voice.gate.refuse = errors.New("no credit left")

	s.ErrorIs(voice.Synthesize(tts.Request{ID: "u1", Text: "bye"}), voice.gate.refuse)

	s.Require().Len(voice.gate.held(), 1)
	for _, held := range voice.gate.held() {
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

// takingTTS calls taking from Synthesize, so a test can act before the voice has taken the text. It
// calls cut from Interrupt, so a test can act before the voice has been cut off.
type takingTTS struct {
	*stubTTS
	taking func(request tts.Request) error
	cut    func()
}

func (t *takingTTS) Interrupt() error {
	if t.cut != nil {
		t.cut()
	}
	return t.stubTTS.Interrupt()
}

func (t *takingTTS) Synthesize(request tts.Request) error {
	if t.taking != nil {
		if err := t.taking(request); err != nil {
			return err
		}
	}
	return t.stubTTS.Synthesize(request)
}

// ends completes "u1" and waits until the session has settled it.
func (v *billedVoice) ends(provider *takingTTS, complete tts.SynthesisComplete) {
	complete.SynthesisID = "u1"
	provider.emitter.Send(complete)
	v.heard()
}

// heldFor checks that no reservation is left for text that has no row. It waits, since the session releases
// those reservations just after it sends its last event.
func (v *billedVoice) heldFor(rows []store.Request) {
	v.suite.Eventually(func() bool {
		held := v.gate.held()
		for _, row := range rows {
			delete(held, row.UsageID)
		}
		return len(held) == 0
	}, 5*time.Second, time.Millisecond, "text with no row is still reserved")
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

// The voice refuses "bye". While the session reserves the cost of "hello" again, "hello" fails.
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

	voice.reserves(250)
	rows := voice.billed()
	s.Require().Len(rows, 1)
	s.free(rows[0], "u1", "read")
	voice.heldFor(rows)
}
