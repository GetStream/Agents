package muse

import (
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/llm"
	"github.com/GetStream/Vision-Agents/acceleration/internal/sts"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
)

func newUnstarted(t *testing.T) *STS {
	provider, err := New(Options{APIKey: "k"})
	require.NoError(t, err)
	return provider
}

// feed decodes each frame as it arrives on the wire and handles it.
func feed(t *testing.T, provider *STS, frames ...string) {
	for _, raw := range frames {
		var frame serverFrame
		require.NoError(t, json.Unmarshal([]byte(raw), &frame))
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

func TestATurnIsHeardTranscribedAndAnswered(t *testing.T) {
	provider := newUnstarted(t)
	feed(t, provider, aTurn[:4]...)
	time.Sleep(5 * time.Millisecond)
	feed(t, provider, aTurn[4:]...)
	events := drain(provider)

	heard := only[sts.InputTranscript](events)
	require.Len(t, heard, 3)
	require.Equal(t, stt.ModeDelta, heard[0].Mode)
	require.Equal(t, sts.FinalityProvisional, heard[0].ProviderFinality)
	final := heard[2]
	require.Equal(t, stt.ModeFinal, final.Mode)
	require.Equal(t, "What's the weather like?", final.Text)
	require.True(t, final.GroupClosed)
	require.Equal(t, "i1", final.SegmentID)

	said := only[sts.OutputTranscript](events)
	require.Len(t, said, 2, "an empty delta is not a transcript")
	require.Equal(t, "I can't check", said[0].Text)
	require.Equal(t, "I can't check the weather.", said[1].Text)
	require.Equal(t, stt.ModeFinal, said[1].Mode)

	chunks := only[sts.AudioChunk](events)
	require.Len(t, chunks, 2)
	for _, chunk := range chunks {
		require.Equal(t, "r1", chunk.ResponseID)
		require.Equal(t, SampleRate, chunk.Audio.SampleRate)
	}

	done := only[sts.ResponseComplete](events)
	require.Len(t, done, 1)
	require.Equal(t, "r1", done[0].ResponseID)
	require.False(t, done[0].Interrupted)
	// 12288 + 22528 bytes of 16-bit audio at 24 kHz.
	require.InDelta(t, 725.3, done[0].AudioDurationMs, 0.1)
	require.GreaterOrEqual(t, done[0].TimeToFirstByteMs, 5.0, "the reply is timed from when the caller stopped")
}

func TestAReplyTheCallerSpokeOverCompletesInterrupted(t *testing.T) {
	provider := newUnstarted(t)
	feed(t, provider,
		`{"event_id":"e","type":"response.created","message":{"type":"response.created","response":{"id":"r1"}}}`,
		audioFrame("r1", 4800),
		`{"event_id":"e","type":"response.done","message":{"type":"response.done","response":{"id":"r1","status":"cancelled","status_details":{"type":"cancelled","reason":"turn_detected"}}}}`,
	)
	done := only[sts.ResponseComplete](drain(provider))
	require.Len(t, done, 1)
	require.True(t, done[0].Interrupted)
}

func TestADoneForAnotherReplySettlesNothing(t *testing.T) {
	provider := newUnstarted(t)
	feed(t, provider,
		`{"event_id":"e","type":"response.created","message":{"type":"response.created","response":{"id":"r2"}}}`,
		`{"event_id":"e","type":"response.done","message":{"type":"response.done","response":{"id":"r1","status":"completed"}}}`,
	)
	require.Empty(t, only[sts.ResponseComplete](drain(provider)))
	require.Equal(t, "r2", provider.currentID())
}

func TestAFailedReplyReportsItsErrorAndCompletes(t *testing.T) {
	provider := newUnstarted(t)
	feed(t, provider,
		`{"event_id":"e","type":"response.created","message":{"type":"response.created","response":{"id":"r1"}}}`,
		`{"event_id":"e","type":"response.done","message":{"type":"response.done","response":{"id":"r1","status":"failed","status_details":{"type":"failed","error":{"type":"server_error","message":"upstream"}}}}}`,
	)
	events := drain(provider)
	failures := only[sts.Error](events)
	require.Len(t, failures, 1)
	require.Equal(t, "r1", failures[0].ResponseID)
	require.False(t, failures[0].Fatal)
	require.ErrorContains(t, failures[0].Err, "upstream")
	require.Len(t, only[sts.ResponseComplete](events), 1)
}

func TestARejectedEventIsAnErrorThatKeepsTheSession(t *testing.T) {
	provider := newUnstarted(t)
	feed(t, provider, `{"event_id":"","type":"error","message":{"type":"error","error":{"type":"invalid_request_error","message":"conversation.item.create doesn't accept role 'user' with type 'message'"}}}`)
	failures := only[sts.Error](drain(provider))
	require.Len(t, failures, 1)
	require.False(t, failures[0].Fatal)
	require.ErrorContains(t, failures[0].Err, "doesn't accept role 'user'")
}

func TestAudioBeforeItsReplyOpensStillReachesTheCaller(t *testing.T) {
	provider := newUnstarted(t)
	feed(t, provider, audioFrame("r9", 4800))
	events := drain(provider)
	require.Len(t, only[sts.ResponseStarted](events), 1)
	chunks := only[sts.AudioChunk](events)
	require.Len(t, chunks, 1)
	require.Equal(t, "r9", chunks[0].ResponseID)
}

func TestWhatTheModelCannotDoIsRefused(t *testing.T) {
	provider := newUnstarted(t)
	require.ErrorIs(t, provider.SendText("hi", sts.Participant{}), sts.ErrNoText)
	require.ErrorIs(t, provider.SetInstructions("be terse"), sts.ErrInstructionsFixed)
	require.ErrorIs(t, provider.SetTools([]llm.Tool{{Name: "lookup"}}), sts.ErrNoTools)
	require.ErrorIs(t, provider.Answer("c1", "{}", nil), sts.ErrNoTools)
	require.ErrorIs(t, provider.SendFrame(llm.ImagePart{}), sts.ErrNoImages)
}

func TestTheKeyIsRequired(t *testing.T) {
	t.Setenv(apiKeyEnvVar, "")
	_, err := New(Options{})
	require.Error(t, err)
}

func TestCloseBeforeStartEndsTheEvents(t *testing.T) {
	provider := newUnstarted(t)
	require.NoError(t, provider.Close())
	select {
	case _, open := <-provider.Events():
		require.False(t, open)
	case <-time.After(time.Second):
		t.Fatal("the events never closed")
	}
	require.Error(t, provider.Start(t.Context()), "a closed session does not open")
}
