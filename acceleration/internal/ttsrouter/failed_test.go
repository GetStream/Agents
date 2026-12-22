package ttsrouter

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	"github.com/gorilla/websocket"

	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tts"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tts/cartesia"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tts/elevenlabs"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tts/fish"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tts/inworld"
)

// billedVoice is a session over a provider whose every character costs 50 micros, with a gate
// that holds what is reserved.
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
	// A closed writer logs each row whole instead of writing it, so the test reads rows with no database.
	writer.Close(context.Background())
	recorder := routing.NewRecorderOn(routing.TTS, writer, prices, slog.New(slog.DiscardHandler))
	voice.Session = newSession(s.ctx, provider, config, routing.Owner{CustomerID: "acme", Spent: voice.spent}, recorder, logger)
	s.T().Cleanup(func() { _ = voice.Close() })
	return voice
}

func (v *billedVoice) say(id, text string) {
	v.suite.Require().NoError(v.Synthesize(tts.Request{ID: id, Text: text, Final: true}))
}

// billed closes the session and returns its rows in order. It checks what holds for every row:
// its timing line and the caller's own total say the same cost, and nothing stays reserved for
// a sentence that cost nothing.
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

func (s *TTSRouterSuite) TestAnUnnamedFailureReachesEverySentenceSentAndNotCompleted() {
	provider := newStubTTS()
	voice := s.billedVoice(provider)
	voice.say("u1", "one")
	s.Require().NoError(voice.Interrupt())
	voice.say("u1", "again")
	voice.say("u2", "two")
	// A refused reconnect reports its error before the provider says it started anything.
	provider.emitter.Send(tts.Error{Context: "server", Err: errors.New("Invalid API key")})
	provider.emitter.Send(tts.Error{Fatal: true, Context: "read", Err: errors.New("close 1008")})
	for _, id := range []string{"u1", "u1", "u2"} {
		provider.emitter.Send(tts.SynthesisStarted{SynthesisID: id, At: time.Now()})
		provider.emitter.Send(tts.SynthesisComplete{SynthesisID: id, Characters: 5, Interrupted: true})
	}

	rows := voice.billed()
	s.Require().Len(rows, 5, "a row for each failure of the session and one for each sentence")
	s.free(rows[0], "", "server")
	s.free(rows[1], "", "provider_fatal")
	s.free(rows[2], "u1", "server")
	s.free(rows[3], "u1", "server")
	s.free(rows[4], "u2", "server")
	s.Equal("Invalid API key", s.synthesisLines(&voice.logs)[2]["error"], "the first failure explains the sentence")
}

func (s *TTSRouterSuite) TestAFailureNamingASentenceNotStartedLeavesTheOthersCharged() {
	provider := newStubTTS()
	voice := s.billedVoice(provider)
	voice.say("u1", "one")
	voice.say("u2", "two")
	provider.emitter.Send(tts.Error{SynthesisID: "u1", Context: "server", Err: errors.New("Invalid API key")})
	provider.emitter.Send(tts.SynthesisComplete{SynthesisID: "u1", Characters: 3, Interrupted: true})
	provider.emitter.Send(tts.SynthesisComplete{SynthesisID: "u2", Characters: 3, Interrupted: true})

	rows := voice.billed()
	s.Require().Len(rows, 3)
	s.free(rows[1], "u1", "server")
	s.charged(rows[2], "u2", "", 3)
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
	provider.emitter.Send(tts.Error{Fatal: true, Err: errors.New("socket reset")})
	provider.emitter.Send(tts.SynthesisComplete{SynthesisID: "dropped", Characters: 3, AudioDurationMs: 0.5, Interrupted: true})

	rows := voice.billed()
	s.Require().Len(rows, 3)
	s.charged(rows[0], "named", "audio", 5)
	s.free(rows[1], "", "provider_fatal")
	s.charged(rows[2], "dropped", "", 3)
}

func (s *TTSRouterSuite) TestAFailureDoesNotReachASentenceSentAfterIt() {
	provider := newStubTTS()
	voice := s.billedVoice(provider)
	voice.say("refused", "hello")
	voice.gate.hold = true
	sent := make(chan error, 1)
	go func() { sent <- voice.Synthesize(tts.Request{ID: "reserving", Text: "bye", Final: true}) }()
	<-voice.gate.in
	provider.emitter.Send(tts.Error{Context: "server", Err: errors.New("Invalid API key")})
	provider.emitter.Send(tts.SynthesisComplete{SynthesisID: "refused", Characters: 5, Interrupted: true})
	// An event is forwarded only once it is recorded.
	<-voice.Events()
	<-voice.Events()
	close(voice.gate.release)
	s.Require().NoError(<-sent)
	voice.say("refused", "heard")
	provider.emitter.Send(tts.SynthesisComplete{SynthesisID: "reserving", Characters: 3, Interrupted: true})
	provider.emitter.Send(tts.SynthesisComplete{SynthesisID: "refused", Characters: 5, AudioDurationMs: 900})

	rows := voice.billed()
	s.Require().Len(rows, 4)
	s.free(rows[1], "refused", "server")
	s.charged(rows[2], "reserving", "", 3)
	s.charged(rows[3], "refused", "", 5)
}

// failingSend is a voice whose socket fails as text is written to it: it reports the failure and
// completes the utterance, and answers the send with an error too.
type failingSend struct {
	*stubTTS
	report []tts.Event
}

func (f *failingSend) Synthesize(tts.Request) error {
	for _, event := range f.report {
		f.emitter.Send(event)
	}
	return errors.New("broken pipe")
}

func (s *TTSRouterSuite) TestAnUtteranceWhoseSendFailedIsNotCharged() {
	failure := tts.Error{Fatal: true, Err: errors.New("close 1008")}
	started := tts.SynthesisStarted{SynthesisID: "u1", At: time.Now()}
	complete := tts.SynthesisComplete{SynthesisID: "u1", Characters: 5, Interrupted: true}
	for _, report := range [][]tts.Event{{failure, started, complete}, {started, failure, complete}} {
		provider := &failingSend{stubTTS: newStubTTS(), report: report}
		voice := s.billedVoice(provider)
		// Nobody reads the session's events, so it records nothing more until billed drains them.
		for range cap(voice.events) + 1 {
			provider.emitter.Send(tts.Connected{})
		}
		s.Error(voice.Synthesize(tts.Request{ID: "u1", Text: "hello", Final: true}))

		rows := voice.billed()
		s.Require().Len(rows, 2)
		s.free(rows[0], "", "provider_fatal")
		s.free(rows[1], "u1", "provider_fatal")
	}
}

// refusingSocket is a vendor that accepts the handshake, refuses the key in a frame, and closes
// with code once it has read frames of them, so that a sentence of that many frames is always
// sent before the close.
func (s *TTSRouterSuite) refusingSocket(frame string, code, frames int) string {
	upgrader := websocket.Upgrader{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.WriteMessage(websocket.TextMessage, []byte(frame))
		for range frames {
			_, _, _ = conn.ReadMessage()
		}
		_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(code, ""), time.Now().Add(time.Second))
		_, _, _ = conn.ReadMessage()
	}))
	s.T().Cleanup(server.Close)
	return "ws" + strings.TrimPrefix(server.URL, "http")
}

// refusedTurns speaks three turns on a voice whose vendor refuses its key.
func (s *TTSRouterSuite) refusedTurns(provider tts.TTS, err error) {
	s.Require().NoError(err)
	s.Require().NoError(provider.Start(s.ctx))
	voice := s.billedVoice(provider)
	for _, id := range []string{"t1", "t2", "t3"} {
		if voice.Synthesize(tts.Request{ID: id, Text: "hello", Final: true}) != nil {
			continue
		}
		for event := range voice.Events() {
			if complete, ok := event.(tts.SynthesisComplete); ok && complete.SynthesisID == id {
				break
			}
		}
	}
	turns := 0
	for _, row := range voice.billed() {
		s.False(row.Success, row.OperationID)
		s.Zero(row.CostMicros, row.OperationID)
		if row.OperationID != "" {
			turns++
		}
	}
	s.NotZero(turns)
}

func (s *TTSRouterSuite) TestElevenLabsRefusingItsKeyIsNotCharged() {
	url := s.refusingSocket(`{"message":"API key is invalid.","error":"invalid_api_key","code":1008}`, websocket.ClosePolicyViolation, 1)
	provider, err := elevenlabs.New(elevenlabs.Options{APIKey: "test-key", BaseURL: url})
	s.refusedTurns(provider, err)
}

func (s *TTSRouterSuite) TestInworldRefusingItsKeyIsNotCharged() {
	url := s.refusingSocket(`{"error":{"code":7,"message":"API key does not exist or was deleted","details":[]}}`, websocket.CloseNormalClosure, inworldFrames)
	provider, err := inworld.New(inworld.Options{APIKey: "test-key", BaseURL: url})
	s.refusedTurns(provider, err)
}

func (s *TTSRouterSuite) TestFishRefusingItsKeyIsNotCharged() {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"message":"Invalid token","status":401}`, http.StatusUnauthorized)
	}))
	s.T().Cleanup(server.Close)
	provider, err := fish.New(fish.Options{APIKey: "test-key", BaseURL: server.URL})
	s.refusedTurns(provider, err)
}

// inworldFrames is how many frames Inworld sends for one final utterance: a create, the text
// and a flush.
const inworldFrames = 3

// droppingSocket is a vendor that reads one utterance's frames and then drops the connection
// with no close frame and no audio.
func (s *TTSRouterSuite) droppingSocket(frames int) string {
	upgrader := websocket.Upgrader{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		for range frames {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}))
	s.T().Cleanup(server.Close)
	return "ws" + strings.TrimPrefix(server.URL, "http")
}

// droppedTurn speaks one turn on a voice whose socket drops before any audio.
func (s *TTSRouterSuite) droppedTurn(provider tts.TTS, err error) {
	s.Require().NoError(err)
	s.Require().NoError(provider.Start(s.ctx))
	voice := s.billedVoice(provider)
	voice.say("t1", "hello")
	for event := range voice.Events() {
		if failure, ok := event.(tts.Error); ok && failure.Fatal {
			break
		}
	}

	rows := voice.billed()
	s.Require().Len(rows, 2)
	s.free(rows[0], "t1", "read")
	s.free(rows[1], "", "provider_fatal")
}

func (s *TTSRouterSuite) TestACartesiaSocketThatDropsWithNoAudioIsNotCharged() {
	provider, err := cartesia.New(cartesia.Options{APIKey: "test-key", BaseURL: s.droppingSocket(1)})
	s.droppedTurn(provider, err)
}

func (s *TTSRouterSuite) TestAnInworldSocketThatDropsWithNoAudioIsNotCharged() {
	provider, err := inworld.New(inworld.Options{APIKey: "test-key", BaseURL: s.droppingSocket(inworldFrames)})
	s.droppedTurn(provider, err)
}
