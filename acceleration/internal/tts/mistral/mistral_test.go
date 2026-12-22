package mistral

import (
	"bytes"
	"context"
	"io"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/audio"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tts"
)

type MistralSuite struct {
	suite.Suite
}

func TestMistralSuite(t *testing.T) {
	suite.Run(t, new(MistralSuite))
}

// newTTS returns a provider that is wired up but never started.
func (s *MistralSuite) newTTS(options Options) *TTS {
	if options.APIKey == "" {
		options.APIKey = "test-key"
	}
	provider, err := New(options)
	s.Require().NoError(err)
	s.T().Cleanup(func() { _ = provider.Close() })
	return provider
}

// drain returns what the provider has emitted so far without waiting for more.
func (s *MistralSuite) drain(provider *TTS) []tts.Event {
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

// failingReader hands back its audio and then the error a transfer aborted mid-stream ends
// with.
type failingReader struct {
	audio []byte
	err   error
}

func (r *failingReader) Read(buffer []byte) (int, error) {
	if len(r.audio) == 0 {
		return 0, r.err
	}
	read := copy(buffer, r.audio)
	r.audio = r.audio[read:]
	return read, nil
}

func (s *MistralSuite) TestNewRequiresAPIKey() {
	s.T().Setenv("MISTRAL_API_KEY", "")

	_, err := New(Options{})
	s.ErrorContains(err, "api key is required")
	s.ErrorContains(err, "MISTRAL_API_KEY")
}

func (s *MistralSuite) TestNewFallsBackToEnv() {
	s.T().Setenv("MISTRAL_API_KEY", "from-env")

	provider, err := New(Options{})
	s.Require().NoError(err)
	s.Equal("from-env", provider.options.APIKey)
}

func (s *MistralSuite) TestNewDefaultsToTheModel() {
	provider := s.newTTS(Options{})
	s.Equal("voxtral-mini-tts-3-1", DefaultModel)
	s.Equal(DefaultModel, provider.Model())
	s.Equal(ProviderName, provider.Provider())
	s.Equal(DefaultSampleRate, provider.SampleRate())
	s.Empty(provider.Voice())
	s.False(provider.Streaming(), "one POST per utterance means whole sentences only")
	s.False(provider.Performs())
	s.Empty(provider.Prompt())
}

func (s *MistralSuite) TestSynthesizeFailsBeforeStart() {
	err := s.newTTS(Options{}).Synthesize(tts.Request{Text: "hello", Final: true})
	s.ErrorContains(err, "not started")
}

func (s *MistralSuite) TestSynthesizeFailsAfterClose() {
	provider := s.newTTS(Options{})
	s.Require().NoError(provider.Close())

	err := provider.Synthesize(tts.Request{Text: "hello", Final: true})
	s.ErrorContains(err, "session closed")
}

func (s *MistralSuite) TestAPartialWithoutAnIdIsRejected() {
	provider := s.newTTS(Options{})
	s.Require().NoError(provider.Start(context.Background()))

	err := provider.Synthesize(tts.Request{Text: "hello"})
	s.ErrorContains(err, "a partial request needs an id")
}

func (s *MistralSuite) TestAnEmptyUtteranceIsRejected() {
	provider := s.newTTS(Options{})
	s.Require().NoError(provider.Start(context.Background()))

	err := provider.Synthesize(tts.Request{Text: "   ", Final: true})
	s.ErrorContains(err, "nothing to say")
}

func (s *MistralSuite) TestStreamCarriesAnOddByteIntoTheNextChunk() {
	provider := s.newTTS(Options{})
	synthesis := tts.NewSynthesis("u1")
	// 4097 bytes is one chunk plus a byte, then the second half of that sample arrives.
	body := io.MultiReader(bytes.NewReader(make([]byte, chunkBytes+1)), bytes.NewReader([]byte{0}))

	interrupted := provider.stream(synthesis, body)

	s.False(interrupted)
	var total int
	for _, event := range s.drain(provider) {
		chunk, ok := event.(tts.AudioChunk)
		s.Require().True(ok)
		s.Equal(DefaultSampleRate, chunk.Audio.SampleRate)
		total += len(chunk.Audio.Samples)
	}
	s.Equal((chunkBytes+2)/2, total, "no sample should be split or lost")
}

func (s *MistralSuite) TestAnAbortedTransferIsAnErrorAndCutsTheUtteranceShort() {
	provider := s.newTTS(Options{})
	synthesis := tts.NewSynthesis("u1")
	pcm := audio.PcmData{Samples: make([]int16, 1000), SampleRate: DefaultSampleRate, Channels: 1}

	interrupted := provider.stream(synthesis, &failingReader{audio: pcm.Bytes(), err: io.ErrUnexpectedEOF})

	s.True(interrupted)
	events := s.drain(provider)
	s.Require().Len(events, 2)
	s.IsType(tts.AudioChunk{}, events[0])
	failure, ok := events[1].(tts.Error)
	s.Require().True(ok)
	s.ErrorIs(failure.Err, io.ErrUnexpectedEOF)
	s.Equal("audio", failure.Context)
}

func (s *MistralSuite) TestACancelledReadIsBargeInNotAFailure() {
	provider := s.newTTS(Options{})

	interrupted := provider.stream(tts.NewSynthesis("u1"), &failingReader{err: context.Canceled})

	s.True(interrupted)
	s.Empty(s.drain(provider), "barge-in is not an error")
}

func (s *MistralSuite) TestCloseIsIdempotentAndClosesEvents() {
	provider := s.newTTS(Options{})

	s.Require().NoError(provider.Close())
	s.Require().NoError(provider.Close())

	for range provider.Events() {
	}
}

func (s *MistralSuite) TestSatisfiesTTSInterface() {
	var _ tts.TTS = s.newTTS(Options{})
	var _ tts.Voiced = s.newTTS(Options{})
}
