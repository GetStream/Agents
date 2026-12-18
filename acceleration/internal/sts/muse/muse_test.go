package muse

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/llm"
	"github.com/GetStream/Vision-Agents/acceleration/internal/providerfailure"
	"github.com/GetStream/Vision-Agents/acceleration/internal/sts"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
)

type MuseSuite struct {
	suite.Suite
}

func TestMuseSuite(t *testing.T) {
	suite.Run(t, new(MuseSuite))
}

func (s *MuseSuite) newUnstarted() *STS {
	provider, err := New(Options{APIKey: "k"})
	s.Require().NoError(err)
	return provider
}

// feed decodes each frame as it arrives on the wire and handles it.
func (s *MuseSuite) feed(provider *STS, frames ...string) {
	for _, raw := range frames {
		var frame serverFrame
		s.Require().NoError(json.Unmarshal([]byte(raw), &frame))
		provider.handleMessage(frame.Message)
	}
}

func drain(provider *STS) []sts.Event {
	var events []sts.Event
	for {
		select {
		case event := <-provider.Events():
			events = append(events, event)
		default:
			return events
		}
	}
}

func only[E sts.Event](events []sts.Event) []E {
	var matched []E
	for _, event := range events {
		if match, ok := event.(E); ok {
			matched = append(matched, match)
		}
	}
	return matched
}

func audioFrame(responseID string, bytes int) string {
	return `{"event_id":"e","type":"response.output_audio.delta","message":{"type":"response.output_audio.delta","response_id":"` +
		responseID + `","delta":"` + base64.StdEncoding.EncodeToString(make([]byte, bytes)) + `"}}`
}

// A turn as the server sent it on 2026-12-17, with the audio cut short.
var aTurn = []string{
	`{"event_id":"e","type":"input_audio_buffer.speech_started","message":{"type":"input_audio_buffer.speech_started","item_id":"i1","audio_start_ms":1200}}`,
	`{"event_id":"e","type":"conversation.item.input_audio_transcription.delta","message":{"type":"conversation.item.input_audio_transcription.delta","item_id":"i1","delta":"What's the"}}`,
	`{"event_id":"e","type":"conversation.item.input_audio_transcription.delta","message":{"type":"conversation.item.input_audio_transcription.delta","item_id":"i1","delta":" weather"}}`,
	`{"event_id":"e","type":"input_audio_buffer.speech_stopped","message":{"type":"input_audio_buffer.speech_stopped","item_id":"i1","audio_end_ms":2400}}`,
	`{"event_id":"e","type":"response.created","message":{"type":"response.created","response":{"id":"r1","status":"in_progress","usage":{"total_tokens":0}}}}`,
	`{"event_id":"e","type":"conversation.item.input_audio_transcription.completed","message":{"type":"conversation.item.input_audio_transcription.completed","item_id":"i1","transcript":"What's the weather like?"}}`,
	audioFrame("r1", 12288),
	`{"event_id":"e","type":"response.output_audio_transcript.delta","message":{"type":"response.output_audio_transcript.delta","response_id":"r1","delta":""}}`,
	`{"event_id":"e","type":"response.output_audio_transcript.delta","message":{"type":"response.output_audio_transcript.delta","response_id":"r1","delta":"I can't check"}}`,
	audioFrame("r1", 22528),
	`{"event_id":"e","type":"response.output_audio_transcript.done","message":{"type":"response.output_audio_transcript.done","response_id":"r1","transcript":"I can't check the weather."}}`,
	`{"event_id":"e","type":"response.done","message":{"type":"response.done","response":{"id":"r1","status":"completed","usage":{"total_tokens":412}}}}`,
}

func (s *MuseSuite) TestATurnIsHeardTranscribedAndAnswered() {
	provider := s.newUnstarted()
	s.feed(provider, aTurn[:4]...)
	time.Sleep(5 * time.Millisecond)
	s.feed(provider, aTurn[4:]...)
	events := drain(provider)

	heard := only[sts.InputTranscript](events)
	s.Require().Len(heard, 3)
	s.Equal(stt.ModeDelta, heard[0].Mode)
	s.Equal(sts.FinalityProvisional, heard[0].ProviderFinality)
	final := heard[2]
	s.Equal(stt.ModeFinal, final.Mode)
	s.Equal("What's the weather like?", final.Text)
	s.True(final.GroupClosed)
	s.Equal("i1", final.SegmentID)

	said := only[sts.OutputTranscript](events)
	s.Require().Len(said, 2, "an empty delta is not a transcript")
	s.Equal("I can't check", said[0].Text)
	s.Equal("I can't check the weather.", said[1].Text)
	s.Equal(stt.ModeFinal, said[1].Mode)

	chunks := only[sts.AudioChunk](events)
	s.Require().Len(chunks, 2)
	for _, chunk := range chunks {
		s.Equal("r1", chunk.ResponseID)
		s.Equal(SampleRate, chunk.Audio.SampleRate)
	}

	done := only[sts.ResponseComplete](events)
	s.Require().Len(done, 1)
	s.Equal("r1", done[0].ResponseID)
	s.False(done[0].Interrupted)
	// 12288 + 22528 bytes of 16-bit audio at 24 kHz.
	s.InDelta(725.3, done[0].AudioDurationMs, 0.1)
	s.GreaterOrEqual(done[0].TimeToFirstByteMs, 5.0, "the reply is timed from when the caller stopped")
}

func (s *MuseSuite) TestAReplyTheCallerSpokeOverCompletesInterrupted() {
	provider := s.newUnstarted()
	s.feed(provider,
		`{"event_id":"e","type":"response.created","message":{"type":"response.created","response":{"id":"r1"}}}`,
		audioFrame("r1", 4800),
		`{"event_id":"e","type":"response.done","message":{"type":"response.done","response":{"id":"r1","status":"cancelled","status_details":{"type":"cancelled","reason":"turn_detected"}}}}`,
	)
	done := only[sts.ResponseComplete](drain(provider))
	s.Require().Len(done, 1)
	s.True(done[0].Interrupted)
}

func (s *MuseSuite) TestADoneForAnotherReplySettlesNothing() {
	provider := s.newUnstarted()
	s.feed(provider,
		`{"event_id":"e","type":"response.created","message":{"type":"response.created","response":{"id":"r2"}}}`,
		`{"event_id":"e","type":"response.done","message":{"type":"response.done","response":{"id":"r1","status":"completed"}}}`,
	)
	s.Empty(only[sts.ResponseComplete](drain(provider)))
	turn := provider.activeTurn("")
	s.Require().NotNil(turn)
	s.Equal("r2", turn.ID)
}

func (s *MuseSuite) TestStaleAudioAndTranscriptsAreDropped() {
	provider := s.newUnstarted()
	s.feed(provider,
		`{"event_id":"e","type":"response.created","message":{"type":"response.created","response":{"id":"r2"}}}`,
		audioFrame("r1", 4800),
		`{"event_id":"e","type":"response.output_audio_transcript.delta","message":{"type":"response.output_audio_transcript.delta","response_id":"r1","delta":"stale"}}`,
		`{"event_id":"e","type":"response.output_audio_transcript.done","message":{"type":"response.output_audio_transcript.done","response_id":"r1","transcript":"stale"}}`,
	)
	events := drain(provider)
	s.Empty(only[sts.AudioChunk](events), "audio for an earlier response must not attach to the active turn")
	s.Empty(only[sts.OutputTranscript](events), "transcripts for an earlier response must be dropped")
}

func (s *MuseSuite) TestNewReplySupersedesUnclosedReplyAsInterrupted() {
	provider := s.newUnstarted()
	s.feed(provider,
		`{"event_id":"e","type":"response.created","message":{"type":"response.created","response":{"id":"r1"}}}`,
		`{"event_id":"e","type":"response.created","message":{"type":"response.created","response":{"id":"r2"}}}`,
	)
	done := only[sts.ResponseComplete](drain(provider))
	s.Require().Len(done, 1)
	s.Equal("r1", done[0].ResponseID)
	s.True(done[0].Interrupted)
}

func (s *MuseSuite) TestAFailedReplyReportsItsErrorAndCompletes() {
	provider := s.newUnstarted()
	s.feed(provider,
		`{"event_id":"e","type":"response.created","message":{"type":"response.created","response":{"id":"r1"}}}`,
		`{"event_id":"e","type":"response.done","message":{"type":"response.done","response":{"id":"r1","status":"failed","status_details":{"type":"failed","error":{"type":"server_error","message":"upstream"}}}}}`,
	)
	events := drain(provider)
	failures := only[sts.Error](events)
	s.Require().Len(failures, 1)
	s.Equal("r1", failures[0].ResponseID)
	s.False(failures[0].Fatal)
	s.ErrorContains(failures[0].Err, "upstream")
	_, vendor := errors.AsType[*providerfailure.Error](failures[0].Err)
	s.True(vendor)
	s.Len(only[sts.ResponseComplete](events), 1)
}

func (s *MuseSuite) TestSafetyViolationReportsVendorError() {
	provider := s.newUnstarted()
	s.feed(provider,
		`{"event_id":"e","type":"response.created","message":{"type":"response.created","response":{"id":"r1"}}}`,
		`{"event_id":"e","type":"safety_violation","message":{"type":"safety_violation","violation_type":"OUTPUT"}}`,
		`{"event_id":"e","type":"safety_violation","message":{"type":"safety_violation"}}`,
	)
	failures := only[sts.Error](drain(provider))
	s.Require().Len(failures, 2)
	s.Equal("r1", failures[0].ResponseID)
	s.ErrorContains(failures[0].Err, "blocked the output")
	s.ErrorContains(failures[1].Err, "blocked the content")
	for _, failure := range failures {
		s.False(failure.Fatal)
		_, vendor := errors.AsType[*providerfailure.Error](failure.Err)
		s.True(vendor, "a safety refusal from Meta is the vendor's failure")
	}
}

func (s *MuseSuite) TestARejectedEventIsAnErrorThatKeepsTheSession() {
	provider := s.newUnstarted()
	s.feed(provider, `{"event_id":"","type":"error","message":{"type":"error","error":{"type":"invalid_request_error","message":"conversation.item.create doesn't accept role 'user' with type 'message'"}}}`)
	failures := only[sts.Error](drain(provider))
	s.Require().Len(failures, 1)
	s.False(failures[0].Fatal)
	s.ErrorContains(failures[0].Err, "doesn't accept role 'user'")
}

func (s *MuseSuite) TestAudioBeforeItsReplyOpensStillReachesTheCaller() {
	provider := s.newUnstarted()
	s.feed(provider, audioFrame("r9", 4800))
	events := drain(provider)
	s.Len(only[sts.ResponseStarted](events), 1)
	chunks := only[sts.AudioChunk](events)
	s.Require().Len(chunks, 1)
	s.Equal("r9", chunks[0].ResponseID)
}

func (s *MuseSuite) TestWhatTheModelCannotDoIsRefused() {
	provider := s.newUnstarted()
	s.ErrorIs(provider.SendText("hi", sts.Participant{}), sts.ErrNoText)
	s.ErrorIs(provider.SetInstructions("be terse"), sts.ErrInstructionsFixed)
	s.ErrorIs(provider.SetTools([]llm.Tool{{Name: "lookup"}}), sts.ErrNoTools)
	s.ErrorIs(provider.Answer("c1", "{}", nil), sts.ErrNoTools)
	s.ErrorIs(provider.SendFrame(llm.ImagePart{}), sts.ErrNoImages)
}

func (s *MuseSuite) TestValidationRejectsMissingKeyAndBadURL() {
	s.T().Setenv(apiKeyEnvVar, "")
	_, err := New(Options{})
	s.Error(err)

	_, err = New(Options{APIKey: "k", URL: "https://api.meta.ai/v1/voice/realtime"})
	s.Error(err)
}

func (s *MuseSuite) TestCloseBeforeStartEndsTheEvents() {
	provider := s.newUnstarted()
	s.Require().NoError(provider.Close())
	select {
	case _, open := <-provider.Events():
		s.False(open)
	case <-time.After(time.Second):
		s.FailNow("the events never closed")
	}
	s.Error(provider.Start(s.T().Context()), "a closed session does not open")
}
