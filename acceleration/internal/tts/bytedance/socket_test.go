package bytedance

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/audio"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tts"
)

// fakeSeed is a WebSocket server that answers the Seed TTS 3.0 socket the way the vendor
// does, so the provider can be driven over a real connection without an API key.
type fakeSeed struct {
	server *httptest.Server
	wsURL  string

	mu     sync.Mutex
	paths  []string
	heads  []http.Header
	frames []map[string]any

	// Behaviour for the next utterance. SetupTest resets these to defaults.
	errorOnInit        string
	errorOnFlush       string
	dropOnFlush        bool
	audioOnTextSamples int
	audioSamples       int
	audioChunks        int
	audioPause         time.Duration
	interruptFinal     bool
}

func newFakeSeed() *fakeSeed {
	fake := &fakeSeed{audioSamples: 2400, audioChunks: 1}
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	fake.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()

		fake.mu.Lock()
		fake.paths = append(fake.paths, r.URL.Path)
		fake.heads = append(fake.heads, r.Header.Clone())
		fake.mu.Unlock()

		for {
			_, raw, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var frame map[string]any
			if err := json.Unmarshal(raw, &frame); err != nil {
				continue
			}
			event, _ := frame["event"].(string)

			fake.mu.Lock()
			fake.frames = append(fake.frames, frame)
			errorOnInit := fake.errorOnInit
			errorOnFlush := fake.errorOnFlush
			dropOnFlush := fake.dropOnFlush
			audioOnText := fake.audioOnTextSamples
			samples := fake.audioSamples
			chunks := fake.audioChunks
			pause := fake.audioPause
			interruptFinal := fake.interruptFinal
			fake.mu.Unlock()

			switch event {
			case controlInit:
				if errorOnInit != "" {
					_ = conn.WriteJSON(serverMessage{
						Event: eventError,
						Error: &serverError{Type: "authentication_error", Code: "invalid_api_key", Message: errorOnInit},
					})
					continue
				}
				_ = conn.WriteJSON(serverMessage{Event: eventReady, SessionID: "s1"})
			case controlText:
				if audioOnText > 0 {
					fake.sendAudio(conn, audioOnText, 1, pause)
				}
			case controlFlush:
				if dropOnFlush {
					_ = conn.UnderlyingConn().Close()
					return
				}
				if errorOnFlush != "" {
					_ = conn.WriteJSON(serverMessage{
						Event: eventError,
						Error: &serverError{Type: "validation_error", Code: "invalid_voice_id", Message: errorOnFlush},
					})
					continue
				}
				fake.sendAudio(conn, samples, chunks, pause)
				_ = conn.WriteJSON(serverMessage{Event: eventFinal, Reason: finalFlushed, IsFinal: true})
			case controlInterrupt:
				if interruptFinal {
					_ = conn.WriteJSON(serverMessage{Event: eventFinal, Reason: finalInterrupted, IsFinal: true})
				}
			case controlClose:
				_ = conn.WriteJSON(serverMessage{Event: eventFinal, Reason: finalClosed, IsFinal: true})
				return
			}
		}
	}))
	fake.wsURL = "ws" + strings.TrimPrefix(fake.server.URL, "http")
	return fake
}

func (f *fakeSeed) sendAudio(conn *websocket.Conn, samples, chunks int, pause time.Duration) {
	if samples <= 0 {
		return
	}
	if chunks <= 1 {
		chunks = 1
	}
	per := samples / chunks
	if per < 1 {
		per = 1
	}
	sent := 0
	for i := 0; i < chunks && sent < samples; i++ {
		n := per
		if i == chunks-1 {
			n = samples - sent
		}
		pcm := audio.PcmData{Samples: make([]int16, n), SampleRate: 24_000, Channels: 1}
		if err := conn.WriteJSON(serverMessage{
			Event: eventAudio,
			Audio: base64.StdEncoding.EncodeToString(pcm.Bytes()),
		}); err != nil {
			return
		}
		sent += n
		if pause > 0 {
			time.Sleep(pause)
		}
	}
}

func (f *fakeSeed) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.paths = nil
	f.heads = nil
	f.frames = nil
	f.errorOnInit = ""
	f.errorOnFlush = ""
	f.dropOnFlush = false
	f.audioOnTextSamples = 0
	f.audioSamples = 2400
	f.audioChunks = 1
	f.audioPause = 0
	f.interruptFinal = false
}

func (f *fakeSeed) received() []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]map[string]any(nil), f.frames...)
}

func (f *fakeSeed) events() []string {
	var names []string
	for _, frame := range f.received() {
		if event, _ := frame["event"].(string); event != "" {
			names = append(names, event)
		}
	}
	return names
}

func (f *fakeSeed) pathsSeen() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.paths...)
}

func (f *fakeSeed) headersSeen() []http.Header {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]http.Header(nil), f.heads...)
}

type BytedanceSocketSuite struct {
	suite.Suite
	fake *fakeSeed
}

func TestBytedanceSocketSuite(t *testing.T) {
	suite.Run(t, new(BytedanceSocketSuite))
}

func (s *BytedanceSocketSuite) SetupSuite() {
	s.fake = newFakeSeed()
}

func (s *BytedanceSocketSuite) TearDownSuite() {
	s.fake.server.Close()
}

func (s *BytedanceSocketSuite) SetupTest() {
	s.fake.reset()
}

func (s *BytedanceSocketSuite) start(options Options) *TTS {
	options.APIKey = "test-key"
	options.BaseURL = s.fake.wsURL
	provider, err := New(options)
	s.Require().NoError(err)
	s.Require().NoError(provider.Start(context.Background()))
	s.T().Cleanup(func() { _ = provider.Close() })
	return provider
}

// collect reads events until until(event) is true or the wait runs out.
func (s *BytedanceSocketSuite) collect(provider *TTS, until func(tts.Event) bool) []tts.Event {
	var events []tts.Event
	deadline := time.After(5 * time.Second)
	for {
		select {
		case event, open := <-provider.Events():
			if !open {
				return events
			}
			events = append(events, event)
			if until(event) {
				return events
			}
		case <-deadline:
			s.FailNow("timed out waiting for events")
			return events
		}
	}
}

// settle reads events until the utterance in flight completes.
func (s *BytedanceSocketSuite) settle(provider *TTS) []tts.Event {
	return s.collect(provider, func(event tts.Event) bool {
		_, done := event.(tts.SynthesisComplete)
		return done
	})
}

func first[T tts.Event](s *BytedanceSocketSuite, events []tts.Event) T {
	for _, event := range events {
		if typed, ok := event.(T); ok {
			return typed
		}
	}
	var zero T
	s.FailNowf("event not emitted", "no %T among %d events", zero, len(events))
	return zero
}

func (s *BytedanceSocketSuite) TestStartSendsInitForTheVoiceAndModel() {
	provider := s.start(Options{VoiceID: "voice-test", Language: "fr", SampleRate: 16_000})

	s.Require().Eventually(func() bool {
		return len(s.fake.received()) >= 1
	}, time.Second, time.Millisecond, "init frame arrives")

	s.Equal("/api/v3/text-to-speech/voice-test/streaming-input", s.fake.pathsSeen()[0])
	header := s.fake.headersSeen()[0]
	s.Equal("test-key", header.Get("X-Api-Key"))
	s.NotEmpty(header.Get("X-Request-Id"))

	frames := s.fake.received()
	s.Equal("init", frames[0]["event"])
	s.Equal(DefaultModel, frames[0]["model_id"])
	s.Equal("fr", frames[0]["language_code"])
	format, ok := frames[0]["output_format"].(map[string]any)
	s.Require().True(ok)
	s.Equal("pcm", format["format"])
	s.EqualValues(16_000, format["sample_rate"])
	s.Equal(false, frames[0]["enable_subtitle"])
	s.Equal(DefaultModel, provider.Model())
}

func (s *BytedanceSocketSuite) TestOneUtteranceStreamsAudioAndSettles() {
	s.fake.audioSamples, s.fake.audioChunks = 4800, 2
	provider := s.start(Options{})

	s.Require().NoError(provider.Synthesize(tts.Request{ID: "u1", Text: "hello there", Final: true}))
	events := s.settle(provider)

	s.Require().Len(events, 5, "connected, started, two chunks and complete")
	started := first[tts.SynthesisStarted](s, events)
	s.Equal("u1", started.SynthesisID)
	s.Equal(DefaultVoiceID, started.Voice)
	complete := events[len(events)-1].(tts.SynthesisComplete)
	s.Equal("u1", complete.SynthesisID)
	s.EqualValues(11, complete.Characters)
	s.InDelta(200.0, complete.AudioDurationMs, 1.0)
	s.Positive(complete.TimeToFirstByteMs)
	s.False(complete.Interrupted)

	s.Equal([]string{"init", "text", "flush"}, s.fake.events())
	frames := s.fake.received()
	s.Equal("hello there", frames[1]["content"])
}

func (s *BytedanceSocketSuite) TestDeltasBecomeOneUtterance() {
	provider := s.start(Options{})

	s.Require().NoError(provider.Synthesize(tts.Request{ID: "u1", Text: "hello "}))
	s.Require().NoError(provider.Synthesize(tts.Request{ID: "u1", Text: "there"}))
	s.Require().NoError(provider.Synthesize(tts.Request{ID: "u1", Final: true}))

	events := s.settle(provider)
	complete := events[len(events)-1].(tts.SynthesisComplete)
	s.Equal("u1", complete.SynthesisID)
	s.EqualValues(11, complete.Characters)

	frames := s.fake.received()
	s.Require().Len(frames, 4, "init, two text frames and a flush")
	s.Equal("hello ", frames[1]["content"])
	s.Equal("there", frames[2]["content"])
	s.Equal("flush", frames[3]["event"])
}

func (s *BytedanceSocketSuite) TestAnUtteranceWaitsForTheOneBeforeIt() {
	provider := s.start(Options{})

	s.Require().NoError(provider.Synthesize(tts.Request{ID: "u1", Text: "first", Final: true}))
	s.Require().NoError(provider.Synthesize(tts.Request{ID: "u2", Text: "second", Final: true}))

	firstDone := s.settle(provider)
	s.Equal("u1", firstDone[len(firstDone)-1].(tts.SynthesisComplete).SynthesisID)
	secondDone := s.settle(provider)
	s.Equal("u2", secondDone[len(secondDone)-1].(tts.SynthesisComplete).SynthesisID)

	s.Equal([]string{"init", "text", "flush", "text", "flush"}, s.fake.events())
	frames := s.fake.received()
	s.Equal("first", frames[1]["content"])
	s.Equal("second", frames[3]["content"])
}

func (s *BytedanceSocketSuite) TestAnInterruptSendsInterruptAndReconnectsForTheNextUtterance() {
	s.fake.audioOnTextSamples = 2400
	provider := s.start(Options{})

	s.Require().NoError(provider.Synthesize(tts.Request{ID: "u1", Text: "a long sentence"}))
	s.collect(provider, func(event tts.Event) bool {
		_, ok := event.(tts.AudioChunk)
		return ok
	})
	s.Require().NoError(provider.Interrupt())

	events := s.settle(provider)
	complete := events[len(events)-1].(tts.SynthesisComplete)
	s.Equal("u1", complete.SynthesisID)
	s.True(complete.Interrupted)
	s.Require().Eventually(func() bool {
		for _, event := range s.fake.events() {
			if event == "interrupt" {
				return true
			}
		}
		return false
	}, time.Second, time.Millisecond, "interrupt frame is sent")

	// The session is not reused after interrupt, so the next utterance opens a fresh one.
	s.Require().NoError(provider.Synthesize(tts.Request{ID: "u2", Text: "again", Final: true}))
	next := s.settle(provider)
	nextComplete := next[len(next)-1].(tts.SynthesisComplete)
	s.Equal("u2", nextComplete.SynthesisID)
	s.False(nextComplete.Interrupted)
	initCount := 0
	for _, event := range s.fake.events() {
		if event == "init" {
			initCount++
		}
	}
	s.Equal(2, initCount, "the utterance after interrupt reopens the session")
}

func (s *BytedanceSocketSuite) TestCloseSendsCloseAndEndsEvents() {
	provider := s.start(Options{})
	s.Require().NoError(provider.Synthesize(tts.Request{ID: "u1", Text: "hello", Final: true}))
	s.settle(provider)

	s.Require().NoError(provider.Close())
	s.Require().Eventually(func() bool {
		for _, event := range s.fake.events() {
			if event == "close" {
				return true
			}
		}
		return false
	}, time.Second, time.Millisecond, "close frame is sent")

	for range provider.Events() {
	}
}

func (s *BytedanceSocketSuite) TestCloseSettlesAnUtteranceStillStreaming() {
	s.fake.audioOnTextSamples = 2400
	provider := s.start(Options{})
	s.Require().NoError(provider.Synthesize(tts.Request{ID: "u1", Text: "still speaking"}))
	s.collect(provider, func(event tts.Event) bool {
		_, ok := event.(tts.AudioChunk)
		return ok
	})

	s.Require().NoError(provider.Close())

	var completes []tts.SynthesisComplete
	for event := range provider.Events() {
		if complete, ok := event.(tts.SynthesisComplete); ok {
			completes = append(completes, complete)
		}
	}
	s.Require().Len(completes, 1)
	s.Equal("u1", completes[0].SynthesisID)
	s.True(completes[0].Interrupted)
	s.EqualValues(14, completes[0].Characters, "the text sent before the hang-up")
}

func (s *BytedanceSocketSuite) TestAServerErrorReachesTheCallerAndStillSettles() {
	s.fake.errorOnFlush = "bad voice"
	provider := s.start(Options{})

	s.Require().NoError(provider.Synthesize(tts.Request{ID: "u1", Text: "hello", Final: true}))
	events := s.settle(provider)

	failure := first[tts.Error](s, events)
	s.Equal("u1", failure.SynthesisID)
	s.Equal("server", failure.Context)
	s.Contains(failure.Err.Error(), "invalid_voice_id")
	s.Contains(failure.Err.Error(), "bad voice")

	complete := events[len(events)-1].(tts.SynthesisComplete)
	s.True(complete.Interrupted, "a failed synthesis produced no speech")
	s.EqualValues(5, complete.Characters)
}

func (s *BytedanceSocketSuite) TestADroppedConnectionIsAProviderFailureAndSettles() {
	s.fake.dropOnFlush = true
	provider := s.start(Options{})

	s.Require().NoError(provider.Synthesize(tts.Request{ID: "u1", Text: "hello", Final: true}))
	events := s.settle(provider)

	failure := first[tts.Error](s, events)
	s.Equal("read", failure.Context)
	s.True(failure.Fatal)
	complete := events[len(events)-1].(tts.SynthesisComplete)
	s.True(complete.Interrupted)
	s.EqualValues(5, complete.Characters)
}

func (s *BytedanceSocketSuite) TestStartFailsWhenTheHandshakeIsRejected() {
	s.fake.errorOnInit = "invalid key"
	provider, err := New(Options{APIKey: "test-key", BaseURL: s.fake.wsURL})
	s.Require().NoError(err)
	err = provider.Start(context.Background())
	s.Require().Error(err)
	s.ErrorContains(err, "handshake rejected")
	s.ErrorContains(err, "invalid_api_key")
	s.ErrorContains(err, "invalid key")
	_ = provider.Close()
}
