package bytedance

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
)

type BytedanceSuite struct {
	suite.Suite
}

func TestBytedanceSuite(t *testing.T) {
	suite.Run(t, new(BytedanceSuite))
}

// newSTT returns a provider that is wired up but never connected, so the event mapping
// can be exercised without touching the network.
func (s *BytedanceSuite) newSTT(options Options) *STT {
	if options.APIKey == "" {
		options.APIKey = "test-key"
	}
	if options.AppKey == "" {
		options.AppKey = "test-app"
	}
	provider, err := New(options)
	s.Require().NoError(err)
	return provider
}

// drain collects the events emitted so far without blocking on an empty channel. A closed
// channel reads forever, so a session that has been hung up ends the drain.
func (s *BytedanceSuite) drain(provider *STT) []stt.Event {
	var events []stt.Event
	for {
		select {
		case event, open := <-provider.Events():
			if !open {
				return events
			}
			events = append(events, event)
		default:
			return events
		}
	}
}

func (s *BytedanceSuite) transcripts(provider *STT) []stt.Transcript {
	var found []stt.Transcript
	for _, event := range s.drain(provider) {
		transcript, ok := event.(stt.Transcript)
		s.Require().True(ok, "expected only transcripts, got %T", event)
		found = append(found, transcript)
	}
	return found
}

func (s *BytedanceSuite) texts(provider *STT) []string {
	var said []string
	for _, transcript := range s.transcripts(provider) {
		said = append(said, transcript.Text)
	}
	return said
}

func interim(text string) serverMessage {
	return serverMessage{
		AudioInfo: audioInfo{Duration: 1500},
		Result: result{
			Text:       text,
			Utterances: []utterance{{Text: text, Definite: false}},
		},
	}
}

func definite(text string, start, end int64) serverMessage {
	return serverMessage{
		AudioInfo: audioInfo{Duration: end},
		Result: result{
			Text: text,
			Utterances: []utterance{{
				Text:      text,
				Definite:  true,
				StartTime: start,
				EndTime:   end,
			}},
		},
	}
}

func (s *BytedanceSuite) TestNewRequiresAPIKey() {
	s.T().Setenv(apiKeyEnvVar, "")

	_, err := New(Options{AppKey: "app"})
	s.ErrorContains(err, "api key is required")
}

func (s *BytedanceSuite) TestNewFallsBackToTheEnvironment() {
	s.T().Setenv(apiKeyEnvVar, "key-from-env")
	s.T().Setenv(appKeyEnvVar, "app-from-env")

	provider, err := New(Options{})
	s.Require().NoError(err)
	s.Equal("key-from-env", provider.options.APIKey)
	s.Equal("app-from-env", provider.options.AppKey)
}

func (s *BytedanceSuite) TestAppKeyIsOptional() {
	s.T().Setenv(appKeyEnvVar, "")

	provider, err := New(Options{APIKey: "key"})
	s.Require().NoError(err)
	s.Empty(provider.options.AppKey)
}

func (s *BytedanceSuite) TestNewRejectsAnUnsupportedURL() {
	_, err := New(Options{APIKey: "k", AppKey: "a", URL: "ftp://example.invalid/socket"})
	s.ErrorContains(err, "url must be ws://")
}

func (s *BytedanceSuite) TestABaseURLFindsTheStreamingSocket() {
	provider := s.newSTT(Options{BaseURL: "https://example.invalid"})

	s.Equal("wss://example.invalid/api/v3/sauc/bigmodel", provider.options.URL)
}

func (s *BytedanceSuite) TestAFullSocketURLIsKept() {
	provider := s.newSTT(Options{URL: "wss://example.invalid/custom/path"})

	s.Equal("wss://example.invalid/custom/path", provider.options.URL)
}

func (s *BytedanceSuite) TestProviderAndModelAreReported() {
	provider := s.newSTT(Options{})
	s.Equal(ProviderName, provider.Provider())
	s.Equal(DefaultModel, provider.Model())
}

func (s *BytedanceSuite) TestAnInterimUtteranceProducesAReplacementTranscript() {
	provider := s.newSTT(Options{})
	speaker := stt.Participant{ID: "p1", UserID: "u1"}
	provider.participant = speaker

	provider.handleMessage(serverMessage{
		AudioInfo: audioInfo{Duration: 1500},
		Result: result{
			Text:       "  in a quiet vill  ",
			Utterances: []utterance{{Text: "  in a quiet vill  ", Definite: false, Language: "en"}},
		},
	})

	heard := s.transcripts(provider)
	s.Require().Len(heard, 1)
	s.Equal("in a quiet vill", heard[0].Text, "surrounding whitespace should be trimmed")
	s.Equal(stt.ModeReplacement, heard[0].Mode)
	s.False(heard[0].Final())
	s.Equal(speaker, heard[0].Participant)
	s.Equal("en", heard[0].Language)
	s.Equal(ProviderName, heard[0].Provider)
	s.Equal(DefaultModel, heard[0].Model)
	s.InDelta(1500.0, heard[0].AudioDurationMs, 0.001)
}

func (s *BytedanceSuite) TestADefiniteUtteranceSettlesTheTurn() {
	provider := s.newSTT(Options{})

	provider.handleMessage(definite("In a quiet village.", 0, 9800))

	heard := s.transcripts(provider)
	s.Require().Len(heard, 1)
	s.Equal("In a quiet village.", heard[0].Text)
	s.True(heard[0].Final())
	s.Equal(stt.ModeFinal, heard[0].Mode)
	s.InDelta(9800.0, heard[0].AudioDurationMs, 0.001)
}

func (s *BytedanceSuite) TestTheHypothesisGrowsUntilTheUtteranceIsDefinite() {
	provider := s.newSTT(Options{})

	provider.handleMessage(interim("in a quiet"))
	provider.handleMessage(interim("in a quiet village"))
	provider.handleMessage(definite("In a quiet village.", 0, 4000))

	heard := s.transcripts(provider)
	s.Require().Len(heard, 3)
	s.Equal("in a quiet", heard[0].Text)
	s.Equal("in a quiet village", heard[1].Text)
	s.Equal(stt.ModeReplacement, heard[1].Mode)
	s.Equal("In a quiet village.", heard[2].Text)
	s.True(heard[2].Final())
	for _, transcript := range heard {
		s.Equal(int64(1), transcript.Utterance)
	}
}

func (s *BytedanceSuite) TestAFrameThatChangesNothingIsNotRepeated() {
	provider := s.newSTT(Options{})

	provider.handleMessage(interim("Hello"))
	provider.handleMessage(interim("Hello"))

	s.Equal([]string{"Hello"}, s.texts(provider))
}

func (s *BytedanceSuite) TestASecondRunOfSpeechIsNumberedApartFromTheFirst() {
	provider := s.newSTT(Options{})

	provider.handleMessage(interim("in a quiet"))
	provider.handleMessage(definite("In a quiet village.", 0, 4000))
	provider.handleMessage(interim("forgotten"))

	heard := s.transcripts(provider)
	s.Require().Len(heard, 3)
	s.Equal(int64(1), heard[0].Utterance)
	s.Equal(int64(1), heard[1].Utterance, "the end of a run belongs to the run it ends")
	s.Equal(int64(2), heard[2].Utterance)
}

func (s *BytedanceSuite) TestACumulativeUtteranceListDoesNotRepeatASettledTurn() {
	provider := s.newSTT(Options{})

	provider.handleMessage(serverMessage{
		Result: result{Utterances: []utterance{{Text: "In a quiet village.", Definite: true, EndTime: 4000}}},
	})
	provider.handleMessage(serverMessage{
		Result: result{Utterances: []utterance{
			{Text: "In a quiet village.", Definite: true, EndTime: 4000},
			{Text: "forgotten", Definite: false, StartTime: 4200, EndTime: 5000},
		}},
	})

	heard := s.transcripts(provider)
	s.Require().Len(heard, 2)
	s.True(heard[0].Final())
	s.Equal("In a quiet village.", heard[0].Text)
	s.Equal(stt.ModeReplacement, heard[1].Mode)
	s.Equal("forgotten", heard[1].Text)
	s.Equal(int64(2), heard[1].Utterance)
}

func (s *BytedanceSuite) TestAnEmptyTranscriptIsNotEmitted() {
	provider := s.newSTT(Options{})

	provider.handleMessage(interim("   "))

	s.Empty(s.drain(provider), "whitespace-only transcripts carry no information")
}

func (s *BytedanceSuite) TestAFinalResponseWithoutUtterancesSettlesItsText() {
	provider := s.newSTT(Options{})

	provider.handleMessage(serverMessage{
		AudioInfo: audioInfo{Duration: 4000},
		Result:    result{Text: "In a quiet village."},
		final:     true,
	})

	heard := s.transcripts(provider)
	s.Require().Len(heard, 1)
	s.True(heard[0].Final())
	s.Equal("In a quiet village.", heard[0].Text)
	s.InDelta(4000.0, heard[0].AudioDurationMs, 0.001)
}

func (s *BytedanceSuite) TestTheFinalResponseReleasesAWaitingClose() {
	provider := s.newSTT(Options{})

	provider.handleMessage(serverMessage{
		Result: result{Text: "In a quiet village."},
		final:  true,
	})

	select {
	case <-provider.finished:
	default:
		s.Fail("the final response should release a Close waiting for the tail")
	}
}

func (s *BytedanceSuite) TestHangingUpSettlesWhatTheCallerHadJustSaid() {
	provider := s.newSTT(Options{})

	provider.handleMessage(interim("Can you hear"))
	s.Require().NoError(provider.Close())

	heard := s.transcripts(provider)
	s.Require().NotEmpty(heard)
	last := heard[len(heard)-1]
	s.True(last.Final())
	s.Equal("Can you hear", last.Text)
}

func (s *BytedanceSuite) TestAServerErrorIsFatal() {
	provider := s.newSTT(Options{})

	fatal := provider.handleMessage(serverMessage{Error: &serverError{Message: "invalid resource id"}})

	s.True(fatal)
	events := s.drain(provider)
	s.Require().Len(events, 1)
	failure, ok := events[0].(stt.Error)
	s.Require().True(ok)
	s.True(failure.Fatal)
	s.Equal("server", failure.Context)
	s.ErrorContains(failure, "invalid resource id")
}

func (s *BytedanceSuite) TestProcessAudioRejectsWrongAudioFormat() {
	provider := s.newSTT(Options{})

	err := provider.ProcessAudio(stt.PcmData{SampleRate: 48000, Channels: 1}, stt.Participant{})
	s.ErrorContains(err, "sample rate must be 16000")
}

func (s *BytedanceSuite) TestProcessAudioFailsBeforeStart() {
	provider := s.newSTT(Options{})

	err := provider.ProcessAudio(stt.PcmData{SampleRate: stt.SampleRate, Channels: 1}, stt.Participant{})
	s.ErrorContains(err, "not started")
}

func (s *BytedanceSuite) TestProcessAudioFailsAfterClose() {
	provider := s.newSTT(Options{})
	s.Require().NoError(provider.Close())

	err := provider.ProcessAudio(stt.PcmData{SampleRate: stt.SampleRate, Channels: 1}, stt.Participant{})
	s.ErrorContains(err, "session closed")
}

func (s *BytedanceSuite) TestCloseIsIdempotentAndClosesEvents() {
	provider := s.newSTT(Options{})

	s.Require().NoError(provider.Close())
	s.Require().NoError(provider.Close())

	_, open := <-provider.Events()
	s.False(open, "closing the session should close the event channel")
}

func (s *BytedanceSuite) TestMeteringIsTheRoutersAudioCount() {
	provider := s.newSTT(Options{})

	s.Equal(stt.MeteredByRouter, stt.MeteringOf(provider))
}

func (s *BytedanceSuite) TestSatisfiesSTTInterface() {
	var _ stt.STT = s.newSTT(Options{})
}
