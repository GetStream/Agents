package bytedance

import (
	"encoding/base64"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/audio"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tts"
)

type BytedanceSuite struct {
	suite.Suite
}

func TestBytedanceSuite(t *testing.T) {
	suite.Run(t, new(BytedanceSuite))
}

func (s *BytedanceSuite) newTTS(options Options) *TTS {
	if options.APIKey == "" {
		options.APIKey = "test-key"
	}
	provider, err := New(options)
	s.Require().NoError(err)
	return provider
}

// drain returns what the provider has emitted so far without waiting for more.
func (s *BytedanceSuite) drain(provider *TTS) []tts.Event {
	var events []tts.Event
	for {
		select {
		case event := <-provider.Events():
			events = append(events, event)
		default:
			return events
		}
	}
}

// withActive puts one utterance in flight on a provider that was never dialled, enough for
// handleMessage to be fed a frame without a socket.
func (s *BytedanceSuite) withActive(provider *TTS, id string) (*utterance, *websocket.Conn) {
	conn := &websocket.Conn{}
	current := &utterance{
		tracker:   tts.NewSynthesis(id),
		voice:     provider.options.VoiceID,
		announced: make(chan struct{}),
		state:     utteranceActive,
	}
	current.announce()
	provider.mu.Lock()
	provider.conn = conn
	provider.state = connConnected
	provider.active = current
	provider.byID[id] = current
	provider.mu.Unlock()
	return current, conn
}

func (s *BytedanceSuite) TestNewRequiresAPIKey() {
	s.T().Setenv(apiKeyEnvVar, "")

	_, err := New(Options{})
	s.ErrorContains(err, "api key is required")
}

func (s *BytedanceSuite) TestNewFallsBackToEnv() {
	s.T().Setenv(apiKeyEnvVar, "from-env")

	provider, err := New(Options{})
	s.Require().NoError(err)
	s.Equal("from-env", provider.options.APIKey)
}

func (s *BytedanceSuite) TestNewDefaultsToSeedTTS30() {
	provider := s.newTTS(Options{})
	s.Equal(DefaultModel, provider.Model())
	s.Equal(DefaultVoiceID, provider.Voice())
	s.Equal(ProviderName, provider.Provider())
	s.Equal(DefaultSampleRate, provider.SampleRate())
	s.True(provider.Streaming(), "the socket accepts incremental text")
	s.True(provider.Performs(), "the model acts audio tags")
	s.NotEmpty(provider.Prompt())
}

func (s *BytedanceSuite) TestNewRefusesARateWithNoPcmFormat() {
	_, err := New(Options{APIKey: "test-key", SampleRate: 12_000})
	s.ErrorContains(err, "sample rate 12000")
}

func (s *BytedanceSuite) TestNewRefusesANonWebSocketBaseURL() {
	_, err := New(Options{APIKey: "test-key", BaseURL: "https://voice.example.test"})
	s.ErrorContains(err, "base url must be ws:// or wss://")
}

func (s *BytedanceSuite) TestSynthesizeFailsBeforeStart() {
	err := s.newTTS(Options{}).Synthesize(tts.Request{Text: "hello", Final: true})
	s.ErrorContains(err, "not started")
}

func (s *BytedanceSuite) TestSynthesizeFailsAfterClose() {
	provider := s.newTTS(Options{})
	s.Require().NoError(provider.Close())

	err := provider.Synthesize(tts.Request{Text: "hello", Final: true})
	s.ErrorContains(err, "session closed")
}

func (s *BytedanceSuite) TestAPartialWithoutAnIDIsRejected() {
	provider := s.newTTS(Options{})
	provider.mu.Lock()
	provider.state = connConnected
	provider.conn = &websocket.Conn{}
	provider.mu.Unlock()

	err := provider.Synthesize(tts.Request{Text: "hello"})
	s.ErrorContains(err, "a partial request needs an id")
}

func (s *BytedanceSuite) TestAnUtteranceInAnotherVoiceIsRefused() {
	provider := s.newTTS(Options{})
	err := provider.Synthesize(tts.Request{ID: "u1", Text: "hello", Voice: "someone-else", Final: true})
	s.ErrorContains(err, "connection is bound to voice")
}

func (s *BytedanceSuite) TestAudioEventBecomesPcmAtTheConfiguredRate() {
	provider := s.newTTS(Options{SampleRate: 16_000})
	current, conn := s.withActive(provider, "u1")
	pcm := audio.PcmData{Samples: make([]int16, 120), SampleRate: 16_000, Channels: 1}

	provider.handleMessage(conn, serverMessage{
		Event: eventAudio,
		Audio: base64.StdEncoding.EncodeToString(pcm.Bytes()),
	})

	events := s.drain(provider)
	s.Require().Len(events, 1)
	chunk, ok := events[0].(tts.AudioChunk)
	s.Require().True(ok)
	s.Equal("u1", chunk.SynthesisID)
	s.Equal(0, chunk.Index)
	s.Equal(16_000, chunk.Audio.SampleRate)
	s.Equal(1, chunk.Audio.Channels)
	s.Equal(120, len(chunk.Audio.Samples))
	s.Equal(current.tracker.ID, chunk.SynthesisID)
}

func (s *BytedanceSuite) TestAnOddByteCarriesIntoTheNextAudioEvent() {
	provider := s.newTTS(Options{})
	_, conn := s.withActive(provider, "u1")

	provider.handleMessage(conn, serverMessage{
		Event: eventAudio,
		Audio: base64.StdEncoding.EncodeToString([]byte{1, 2, 3}),
	})
	provider.handleMessage(conn, serverMessage{
		Event: eventAudio,
		Audio: base64.StdEncoding.EncodeToString([]byte{4}),
	})

	var total int
	for _, event := range s.drain(provider) {
		chunk, ok := event.(tts.AudioChunk)
		s.Require().True(ok)
		total += len(chunk.Audio.Samples)
	}
	s.Equal(2, total, "three bytes then one more is two whole samples")
}

func (s *BytedanceSuite) TestFinalFlushedSettlesTheUtterance() {
	provider := s.newTTS(Options{})
	current, conn := s.withActive(provider, "u1")
	current.tracker.AddText("hello")

	provider.handleMessage(conn, serverMessage{Event: eventFinal, Reason: finalFlushed, IsFinal: true})

	events := s.drain(provider)
	s.Require().Len(events, 1)
	complete, ok := events[0].(tts.SynthesisComplete)
	s.Require().True(ok)
	s.Equal("u1", complete.SynthesisID)
	s.EqualValues(5, complete.Characters)
	s.False(complete.Interrupted)
	provider.mu.Lock()
	s.Nil(provider.active)
	provider.mu.Unlock()
}

func (s *BytedanceSuite) TestFinalFlushedPromotesTheNextUtterance() {
	provider := s.newTTS(Options{})
	first, conn := s.withActive(provider, "u1")
	first.tracker.AddText("one")
	second := &utterance{
		tracker:   tts.NewSynthesis("u2"),
		voice:     provider.options.VoiceID,
		announced: make(chan struct{}),
		state:     utteranceQueued,
	}
	second.announce()
	provider.mu.Lock()
	provider.queue = append(provider.queue, second)
	provider.byID["u2"] = second
	provider.mu.Unlock()

	provider.handleMessage(conn, serverMessage{Event: eventFinal, Reason: finalFlushed, IsFinal: true})

	events := s.drain(provider)
	s.Require().Len(events, 1)
	s.Equal("u1", events[0].(tts.SynthesisComplete).SynthesisID)
	provider.mu.Lock()
	s.Equal(second, provider.active)
	provider.mu.Unlock()
}

func (s *BytedanceSuite) TestAlignmentEventsEmitNothing() {
	provider := s.newTTS(Options{})
	_, conn := s.withActive(provider, "u1")

	provider.handleMessage(conn, serverMessage{Event: eventAlignment})

	s.Empty(s.drain(provider))
}

func (s *BytedanceSuite) TestCloseIsIdempotentAndClosesEvents() {
	provider := s.newTTS(Options{})

	s.Require().NoError(provider.Close())
	s.Require().NoError(provider.Close())

	for range provider.Events() {
	}
}

func (s *BytedanceSuite) TestSatisfiesTTSInterface() {
	var _ tts.TTS = s.newTTS(Options{})
	var _ tts.Voiced = s.newTTS(Options{})
}

func (s *BytedanceSuite) TestDescribeErrorNamesCodeAndMessage() {
	message := serverMessage{Event: eventError, Error: &serverError{
		Type: "validation_error", Code: "invalid_voice_id", Message: "no such voice", Param: "voice_id",
	}}
	s.Contains(describeError(message), "validation_error")
	s.Contains(describeError(message), "invalid_voice_id")
	s.Contains(describeError(message), "no such voice")
	s.Contains(describeError(message), "param=voice_id")
}

func (s *BytedanceSuite) TestWaitAnnouncedCanBeBounded() {
	current := &utterance{announced: make(chan struct{})}
	s.False(current.waitAnnouncedWithin(time.Millisecond))
	current.announce()
	s.True(current.waitAnnouncedWithin(time.Millisecond))
}
