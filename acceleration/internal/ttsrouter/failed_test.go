package ttsrouter

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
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
	provider.emitter.Send(tts.Error{SynthesisID: "u1", Context: "server", Err: errors.New("Invalid API key")})
	provider.emitter.Send(tts.SynthesisComplete{SynthesisID: "u1", Characters: 5, Interrupted: true})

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
		Failure: &tts.Error{Context: "write", Err: errors.New("broken pipe")}})

	rows := voice.billed()
	s.Require().Len(rows, 1)
	s.free(rows[0], "u1", "write")
	line := s.synthesisLines(&voice.logs)[0]
	s.EqualValues(5, line["characters"], "the line still says how much text was sent")
	s.Equal("broken pipe", line["error"])
}

func (s *TTSRouterSuite) TestAnErrorThatNamedTheSynthesisIsKeptOverItsConnectionsFailure() {
	provider := newStubTTS()
	voice := s.billedVoice(provider)
	voice.say("u1", "hello")
	provider.emitter.Send(tts.SynthesisStarted{SynthesisID: "u1", At: time.Now()})
	provider.emitter.Send(tts.Error{SynthesisID: "u1", Context: "server", Err: errors.New("bad text")})
	provider.emitter.Send(tts.SynthesisComplete{SynthesisID: "u1", Characters: 5, Interrupted: true,
		Failure: &tts.Error{Context: "write", Err: errors.New("broken pipe")}})

	rows := voice.billed()
	s.Require().Len(rows, 1)
	s.free(rows[0], "u1", "server")
	s.Equal("bad text", s.synthesisLines(&voice.logs)[0]["error"])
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
