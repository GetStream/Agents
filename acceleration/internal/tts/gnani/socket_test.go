package gnani

import (
	_ "embed"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/providerfailure"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tts"
)

//go:embed testdata/speech.sse
var speech string

//go:embed testdata/error.sse
var failure string

type TimbreSocketSuite struct {
	suite.Suite
	server *httptest.Server
}

func TestTimbreSocketSuite(t *testing.T) { suite.Run(t, new(TimbreSocketSuite)) }

func (s *TimbreSocketSuite) SetupSuite() {
	s.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/tts/sse" || r.Header.Get("X-API-Key-ID") != "test-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var req streamRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		switch req.Text {
		case "Hello दुनिया":
			if req.Model != timbre30 || req.Voice != "Avinash" || req.Language != "hi-IN" || req.Speed == nil || *req.Speed != 1.2 ||
				req.AudioConfig.Container != "raw" || req.AudioConfig.SampleRate != 24_000 {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
		case "interrupted stream", "truncated stream":
			first, _, _ := strings.Cut(speech, "event: complete")
			_, _ = io.WriteString(w, first)
			if req.Text == "interrupted stream" {
				w.(http.Flusher).Flush()
				<-r.Context().Done()
			}
			return
		case "missing audio":
			_, end, _ := strings.Cut(speech, "event: complete")
			_, _ = io.WriteString(w, "event: complete"+end)
			return
		case "refused":
			w.WriteHeader(http.StatusBadRequest)
			return
		case "abandoned":
			start, _, _ := strings.Cut(speech, "event: complete")
			for range 100 {
				if _, err := io.WriteString(w, start); err != nil {
					return
				}
			}
			return
		case "error event":
			_, _ = io.WriteString(w, failure)
			return
		}
		_, _ = io.WriteString(w, speech)
	}))
}

func (s *TimbreSocketSuite) start(opts Options) *TTS {
	opts.APIKey = "test-key"
	opts.BaseURL = s.server.URL
	p, err := New(opts)
	s.Require().NoError(err)
	s.Require().NoError(p.Start(s.T().Context()))
	return p
}

func next[T tts.Event](t *testing.T, p *TTS) T {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case event, open := <-p.Events():
			require.True(t, open, "stream closed before expected event")
			if wanted, ok := event.(T); ok {
				return wanted
			}
			if failure, failed := event.(tts.Error); failed {
				t.Fatalf("unexpected provider error: %v", failure.Err)
			}
		case <-deadline:
			t.Fatal("timed out waiting for event")
		}
	}
}

func (s *TimbreSocketSuite) TestDeltasMakeOneRequestWithTheRequestedVoiceLanguageAndSpeed() {
	speed := 1.2
	p := s.start(Options{Voice: "Avinash", Speed: &speed})
	s.Require().NoError(p.Synthesize(tts.Request{ID: "first", Text: "Hello ", Language: "hi"}))
	s.Require().NoError(p.Synthesize(tts.Request{ID: "first", Text: "दुनिया", Final: true}))
	started := next[tts.SynthesisStarted](s.T(), p)
	s.Equal("Avinash", started.Voice)
	chunk := next[tts.AudioChunk](s.T(), p)
	s.Equal("first", chunk.SynthesisID)
	s.Equal([]int16{1, -2}, chunk.Audio.Samples)
	s.Equal(24_000, chunk.Audio.SampleRate)
	s.Equal(1, chunk.Audio.Channels)
	chunk = next[tts.AudioChunk](s.T(), p)
	s.Equal(1, chunk.Index)
	s.Equal([]int16{-256}, chunk.Audio.Samples)
	complete := next[tts.SynthesisComplete](s.T(), p)
	s.EqualValues(12, complete.Characters)
	s.False(complete.Interrupted)
	s.NoError(p.Close())
}

func (s *TimbreSocketSuite) TestBargeInCancelsTheResponseAndAnotherSentenceCanSpeak() {
	p := s.start(Options{})
	s.Require().NoError(p.Synthesize(tts.Request{ID: "one", Text: "interrupted stream", Final: true}))
	next[tts.AudioChunk](s.T(), p)
	s.Require().NoError(p.Interrupt())
	s.True(next[tts.SynthesisComplete](s.T(), p).Interrupted)
	s.Require().NoError(p.Synthesize(tts.Request{ID: "two", Text: "another sentence", Final: true}))
	complete := next[tts.SynthesisComplete](s.T(), p)
	s.Equal("two", complete.SynthesisID)
	s.False(complete.Interrupted)
	s.NoError(p.Close())
}

func (s *TimbreSocketSuite) TestAStreamThatEndsBeforeCompletionIsAnInterruptedProviderFailure() {
	p := s.start(Options{})
	s.Require().NoError(p.Synthesize(tts.Request{Text: "truncated stream", Final: true}))
	err := next[tts.Error](s.T(), p)
	s.ErrorIs(err, io.ErrUnexpectedEOF)
	var upstream *providerfailure.Error
	s.ErrorAs(err, &upstream)
	s.True(next[tts.SynthesisComplete](s.T(), p).Interrupted)
	s.NoError(p.Close())
}

func (s *TimbreSocketSuite) TestAnErrorEventSettlesTheUtteranceAsInterrupted() {
	p := s.start(Options{})
	s.Require().NoError(p.Synthesize(tts.Request{Text: "error event", Final: true}))
	err := next[tts.Error](s.T(), p)
	var upstream *providerfailure.Error
	s.ErrorAs(err, &upstream)
	s.True(next[tts.SynthesisComplete](s.T(), p).Interrupted)
	s.NoError(p.Close())
}

func (s *TimbreSocketSuite) TestAnHTTPRefusalDoesNotBillTheRejectedText() {
	p := s.start(Options{})
	s.Require().NoError(p.Synthesize(tts.Request{Text: "refused", Final: true}))
	s.ErrorContains(next[tts.Error](s.T(), p), "HTTP 400")
	complete := next[tts.SynthesisComplete](s.T(), p)
	s.True(complete.Interrupted)
	s.Zero(complete.Characters)
	s.NoError(p.Close())
}

func (s *TimbreSocketSuite) TestACompletionWithoutAudioIsAProviderFailure() {
	p := s.start(Options{})
	s.Require().NoError(p.Synthesize(tts.Request{Text: "missing audio", Final: true}))
	s.ErrorIs(next[tts.Error](s.T(), p), io.ErrUnexpectedEOF)
	s.True(next[tts.SynthesisComplete](s.T(), p).Interrupted)
	s.NoError(p.Close())
}

func (s *TimbreSocketSuite) TestClosingASessionWithAnAbandonedAudioStreamReturns() {
	p := s.start(Options{})
	s.Require().NoError(p.Synthesize(tts.Request{Text: "abandoned", Final: true}))
	s.Require().Eventually(func() bool { blocked, _ := p.emitter.Blocked(); return blocked }, 3*time.Second, time.Millisecond)
	done := make(chan error, 1)
	go func() { done <- p.Close() }()
	select {
	case err := <-done:
		s.NoError(err)
	case <-time.After(3 * time.Second):
		s.FailNow("close is waiting for an abandoned reader")
	}
}
