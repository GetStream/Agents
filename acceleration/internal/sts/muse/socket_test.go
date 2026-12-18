package muse

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/audio"
	"github.com/GetStream/Vision-Agents/acceleration/internal/keypool"
	"github.com/GetStream/Vision-Agents/acceleration/internal/keypool/keypooltest"
	"github.com/GetStream/Vision-Agents/acceleration/internal/providerfailure"
	"github.com/GetStream/Vision-Agents/acceleration/internal/sts"
)

// SocketSuite runs the provider against a server that answers, which is where the
// handshake, the audio clock and the frames sent upstream live.
type SocketSuite struct {
	suite.Suite
}

func TestSocketSuite(t *testing.T) {
	suite.Run(t, new(SocketSuite))
}

// fakeMuse accepts one session: it takes the handshake, answers it, and hands the test the
// connection and every frame the client sends after it.
type fakeMuse struct {
	server     *httptest.Server
	handshakes chan handshake
	query      chan url.Values
	conns      chan *websocket.Conn
	frames     chan clientFrame
	closes     chan int
	answer     string
}

const sessionCreated = `{"event_id":"e1","type":"session.created","message":{"type":"session.created","session":{"id":"s1","audio":{"output":{"voice":"rain"}}}}}`

func newFakeMuse(t *testing.T, answer string) *fakeMuse {
	fake := &fakeMuse{
		handshakes: make(chan handshake, 1),
		query:      make(chan url.Values, 1),
		conns:      make(chan *websocket.Conn, 1),
		frames:     make(chan clientFrame, 1024),
		closes:     make(chan int, 1),
		answer:     answer,
	}
	upgrader := websocket.Upgrader{}
	fake.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fake.query <- r.URL.Query()
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		_, raw, err := conn.ReadMessage()
		if err != nil {
			return
		}
		var first handshake
		if err := json.Unmarshal(raw, &first); err != nil {
			return
		}
		fake.handshakes <- first
		if err := conn.WriteMessage(websocket.TextMessage, []byte(fake.answer)); err != nil {
			return
		}
		fake.conns <- conn
		for {
			_, raw, err := conn.ReadMessage()
			if err != nil {
				if closeErr, ok := errors.AsType[*websocket.CloseError](err); ok {
					fake.closes <- closeErr.Code
				}
				close(fake.frames)
				return
			}
			var frame clientFrame
			if err := json.Unmarshal(raw, &frame); err != nil {
				continue
			}
			fake.frames <- frame
		}
	}))
	t.Cleanup(fake.server.Close)
	return fake
}

func (f *fakeMuse) endpoint() string {
	return "ws://" + strings.TrimPrefix(f.server.URL, "http://")
}

// send writes a server event in Muse's envelope.
func (s *SocketSuite) send(conn *websocket.Conn, message map[string]any) {
	raw, err := json.Marshal(map[string]any{"event_id": "e", "type": message["type"], "message": message})
	s.Require().NoError(err)
	s.Require().NoError(conn.WriteMessage(websocket.TextMessage, raw))
}

// frame waits for the next client frame of the type, passing over the others.
func (s *SocketSuite) frame(fake *fakeMuse, eventType string) clientFrame {
	deadline := time.After(5 * time.Second)
	for {
		select {
		case frame, ok := <-fake.frames:
			s.Require().True(ok, "the connection closed before a %s", eventType)
			if frame.Type == eventType {
				return frame
			}
		case <-deadline:
			s.FailNow("no " + eventType + " arrived")
		}
	}
}

// connect returns a started provider and the server side of its connection.
func (s *SocketSuite) connect(fake *fakeMuse, options Options) (*STS, *websocket.Conn) {
	options.URL = fake.endpoint()
	if options.APIKey == "" {
		options.APIKey = "test-key"
	}
	provider, err := New(options)
	s.Require().NoError(err)
	ctx, cancel := context.WithTimeout(s.T().Context(), 5*time.Second)
	s.T().Cleanup(cancel)
	s.Require().NoError(provider.Start(ctx))
	s.T().Cleanup(func() { _ = provider.Close() })
	select {
	case conn := <-fake.conns:
		return provider, conn
	case <-time.After(5 * time.Second):
		s.FailNow("the provider never connected")
		return nil, nil
	}
}

// next waits for the next event of type E, passing over the others.
func next[E sts.Event](s *SocketSuite, provider *STS) E {
	deadline := time.After(5 * time.Second)
	for {
		select {
		case event, ok := <-provider.Events():
			s.Require().True(ok, "the events closed before the one awaited")
			if match, ok := event.(E); ok {
				return match
			}
		case <-deadline:
			var zero E
			s.FailNowf("no event arrived", "%T", zero)
			return zero
		}
	}
}

func (s *SocketSuite) TestTheHandshakeConfiguresTheSessionAndCarriesTheKey() {
	fake := newFakeMuse(s.T(), sessionCreated)
	provider, _ := s.connect(fake, Options{APIKey: "meta-key", Voice: "rain", Instructions: "Be brief."})

	first := <-fake.handshakes
	s.Equal(DefaultModel, first.Model)
	s.Equal("meta-key", first.Authorization.AccessToken)
	s.Equal("Be brief.", first.Session.Instructions)
	s.Equal(audioFormat{Type: "audio/pcm", Rate: 24_000}, first.Session.Audio.Input.Format)
	s.Equal(audioFormat{Type: "audio/pcm", Rate: 24_000}, first.Session.Audio.Output.Format)
	s.Equal("rain", first.Session.Audio.Output.Voice)
	s.Equal(turnDetection{CreateResponse: true, VADSettings: vadSettings{Type: "native_vad"}}, first.Session.Audio.Input.TurnDetection)
	s.NotEmpty((<-fake.query).Get("session_id"), "the session is named so a bug report can point at it")
	next[sts.Connected](s, provider)
}

func (s *SocketSuite) TestTheVoiceIsTheOneTheServerReports() {
	fallback := `{"event_id":"e1","type":"session.created","message":{"type":"session.created","session":{"audio":{"output":{"voice":"jade"}}}}}`
	fake := newFakeMuse(s.T(), fallback)
	provider, _ := s.connect(fake, Options{Voice: "no-such-voice"})
	s.Equal("jade", provider.Voice())
}

func (s *SocketSuite) TestARefusedHandshakeFailsStartAsTheVendors() {
	refused := `{"event_id":"","type":"error","message":{"type":"error","error":{"type":"invalid_request_error","code":"invalid_value","message":"must be 24000","param":"session.audio.input.format.rate"}}}`
	fake := newFakeMuse(s.T(), refused)
	provider, err := New(Options{APIKey: "k", URL: fake.endpoint()})
	s.Require().NoError(err)

	err = provider.Start(s.T().Context())
	s.Require().Error(err)
	s.ErrorContains(err, "must be 24000")
	_, vendor := errors.AsType[*providerfailure.Error](err)
	s.True(vendor, "a refusal by Meta is the vendor's failure")
	s.Error(provider.ProcessAudio(audio.FromBytes(make([]byte, 320), 16_000, 1), sts.Participant{}),
		"a session that never opened takes no audio")
}

func (s *SocketSuite) TestAnInvalidAccessTokenRefusalCountsAgainstKeypool() {
	refused := `{"event_id":"","type":"error","message":{"type":"error","error":{"type":"authentication_error","code":"invalid_api_key","message":"bad token","param":"authorization.access_token"}}}`
	fake := newFakeMuse(s.T(), refused)
	provider, err := New(Options{APIKey: rand.Text(), URL: fake.endpoint()})
	s.Require().NoError(err)
	before := keypooltest.Series(s.T(), "router_keypool_refused_attempts_total", apiKeyEnvVar)["/customer/sts/invalid_key"]

	err = provider.Start(keypool.WithCaller(s.T().Context(), "sts", DefaultModel))
	s.Require().Error(err)
	after := keypooltest.Series(s.T(), "router_keypool_refused_attempts_total", apiKeyEnvVar)["/customer/sts/invalid_key"]
	s.Equal(1.0, after-before)
}

func (s *SocketSuite) TestCallerAudioGoesUpAt24kHz() {
	fake := newFakeMuse(s.T(), sessionCreated)
	provider, _ := s.connect(fake, Options{})

	// 100 ms at 16 kHz is 2400 samples at 24 kHz.
	s.Require().NoError(provider.ProcessAudio(audio.FromBytes(make([]byte, 3200), 16_000, 1), sts.Participant{UserID: "u1"}))
	frame := s.frame(fake, eventAudioAppend)
	pcm, err := base64.StdEncoding.DecodeString(frame.Message.Audio)
	s.Require().NoError(err)
	s.Len(pcm, 4800)
}

func (s *SocketSuite) TestAudioAtAnotherRateIsRefused() {
	fake := newFakeMuse(s.T(), sessionCreated)
	provider, _ := s.connect(fake, Options{})
	s.Error(provider.ProcessAudio(audio.FromBytes(make([]byte, 4800), 24_000, 1), sts.Participant{}))
}

func (s *SocketSuite) TestSilenceKeepsTheSessionHearingTimePassButNeverRunsAhead() {
	fake := newFakeMuse(s.T(), sessionCreated)
	started := time.Now()
	_, _ = s.connect(fake, Options{})

	var samples int
	deadline := time.After(time.Second)
	for waiting := true; waiting; {
		select {
		case frame := <-fake.frames:
			if frame.Type != eventAudioAppend {
				continue
			}
			pcm, err := base64.StdEncoding.DecodeString(frame.Message.Audio)
			s.Require().NoError(err)
			for _, b := range pcm {
				s.Require().Zero(b, "only silence was sent")
			}
			samples += len(pcm) / 2
		case <-deadline:
			waiting = false
		}
	}
	elapsed := time.Since(started)
	sent := time.Duration(samples) * time.Second / SampleRate
	s.GreaterOrEqual(sent, 500*time.Millisecond, "a quiet second is filled")
	s.LessOrEqual(sent, elapsed, "no more audio than time has passed")
}

func (s *SocketSuite) TestInterruptCancelsTheReplyAndDropsItsLateAudio() {
	fake := newFakeMuse(s.T(), sessionCreated)
	provider, conn := s.connect(fake, Options{})
	chunk := base64.StdEncoding.EncodeToString(make([]byte, 4800))

	s.send(conn, map[string]any{"type": eventResponseCreated, "response": map[string]any{"id": "r1", "status": "in_progress"}})
	s.send(conn, map[string]any{"type": eventAudioDelta, "response_id": "r1", "delta": chunk})
	next[sts.AudioChunk](s, provider)

	s.Require().NoError(provider.Interrupt(0))
	s.frame(fake, eventResponseCancel)
	s.send(conn, map[string]any{"type": eventAudioDelta, "response_id": "r1", "delta": chunk})
	s.send(conn, map[string]any{"type": eventTranscriptDelta, "response_id": "r1", "delta": "late words"})
	s.send(conn, map[string]any{"type": eventResponseDone, "response": map[string]any{
		"id": "r1", "status": "cancelled", "status_details": map[string]any{"type": "cancelled", "reason": "client_cancelled"},
	}})

	for {
		select {
		case event := <-provider.Events():
			switch event := event.(type) {
			case sts.AudioChunk:
				s.FailNow("audio after Interrupt reached the caller", "chunk %d", event.Index)
			case sts.OutputTranscript:
				s.FailNow("transcript after Interrupt reached the caller", "text %q", event.Text)
			case sts.ResponseComplete:
				s.True(event.Interrupted)
				s.InDelta(100, event.AudioDurationMs, 1, "only the audio before the cut is counted")
				return
			}
		case <-time.After(5 * time.Second):
			s.FailNow("the cancelled reply never completed")
		}
	}
}

func (s *SocketSuite) TestPromptSendsADeveloperInstructionAndAsksForAReply() {
	fake := newFakeMuse(s.T(), sessionCreated)
	provider, _ := s.connect(fake, Options{})

	s.Require().NoError(provider.Prompt("Greet the caller."))
	created := s.frame(fake, eventItemCreate)
	s.Equal(&item{Type: "instruction", Role: "developer", Content: []content{{Type: "input_text", Text: "Greet the caller."}}}, created.Message.Item)
	s.frame(fake, eventResponseCreate)
}

func (s *SocketSuite) TestEachReplyReportsTheSecondsSoFarAndCloseTheLast() {
	fake := newFakeMuse(s.T(), sessionCreated)
	provider, conn := s.connect(fake, Options{})

	s.send(conn, map[string]any{"type": eventResponseCreated, "response": map[string]any{"id": "r1"}})
	s.send(conn, map[string]any{"type": eventResponseDone, "response": map[string]any{"id": "r1", "status": "completed"}})
	running := next[sts.SessionUsage](s, provider)
	s.False(running.Final)

	s.send(conn, map[string]any{"type": eventResponseCreated, "response": map[string]any{"id": "r2"}})
	next[sts.ResponseStarted](s, provider)
	s.Require().NoError(provider.Close())

	var settled *sts.ResponseComplete
	var last *sts.SessionUsage
	for event := range provider.Events() {
		switch event := event.(type) {
		case sts.ResponseComplete:
			settled = &event
		case sts.SessionUsage:
			last = &event
		}
	}
	s.Require().NotNil(settled, "the reply open at close is settled")
	s.Equal("r2", settled.ResponseID)
	s.True(settled.Interrupted)
	s.Require().NotNil(last)
	s.True(last.Final)
	s.GreaterOrEqual(last.Seconds, int64(1), "a part of a second is billed as at least one")

	select {
	case code := <-fake.closes:
		s.Equal(websocket.CloseNormalClosure, code)
	case <-time.After(5 * time.Second):
		s.FailNow("the server never got a close frame")
	}
}

func (s *SocketSuite) TestAServerThatEndsTheSessionCleanlyIsADisconnect() {
	fake := newFakeMuse(s.T(), sessionCreated)
	provider, conn := s.connect(fake, Options{})

	s.Require().NoError(conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, "bye")))
	disconnected := next[sts.Disconnected](s, provider)
	s.True(disconnected.Clean)
}

func (s *SocketSuite) TestAServerThatDropsTheSessionIsAFatalVendorError() {
	fake := newFakeMuse(s.T(), sessionCreated)
	provider, conn := s.connect(fake, Options{})

	s.Require().NoError(conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(1013, "rate limited")))
	var billed *sts.SessionUsage
	for {
		select {
		case event := <-provider.Events():
			switch event := event.(type) {
			case sts.SessionUsage:
				billed = &event
			case sts.Error:
				s.True(event.Fatal)
				_, vendor := errors.AsType[*providerfailure.Error](event.Err)
				s.True(vendor)
				s.Require().NotNil(billed, "the seconds up to the drop are billed")
				s.True(billed.Final)
				return
			}
		case <-time.After(5 * time.Second):
			s.FailNow("the drop was never reported")
		}
	}
}
