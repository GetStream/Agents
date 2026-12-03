package sts

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
)

type TranscriptAssemblerSuite struct {
	suite.Suite
}

func TestTranscriptAssemblerSuite(t *testing.T) {
	suite.Run(t, new(TranscriptAssemblerSuite))
}

func (s *TranscriptAssemblerSuite) TestAppendDeltasPreserveWhitespaceAndRepetition() {
	asm := NewTranscriptAssembler()
	p := Participant{ID: "alice"}

	started := asm.ObserveSpeechStarted(SpeechStarted{Participant: p})
	s.NotEmpty(started.ItemID)

	first, ok := asm.ObserveInput(InputTranscript{
		Participant: p, Mode: stt.ModeDelta, Text: "I, ", EventID: "e1",
	})
	s.Require().True(ok)
	s.Equal(started.ItemID, first.SegmentID)
	s.Equal(1, first.Revision)
	s.Equal("I, ", first.Snapshot)
	s.Equal(FinalityUnspecified, first.ProviderFinality)
	s.False(first.GroupClosed)
	s.Equal(CaptureCompleteSoFar, first.CaptureStatus)

	second, ok := asm.ObserveInput(InputTranscript{
		Participant: p, Mode: stt.ModeDelta, Text: "I think so", EventID: "e2",
	})
	s.Require().True(ok)
	s.Equal(started.ItemID, second.SegmentID)
	s.Equal(2, second.Revision)
	s.Equal("I, I think so", second.Snapshot)
}

func (s *TranscriptAssemblerSuite) TestReplacementReplacesHypothesisIncludingEmptyClear() {
	asm := NewTranscriptAssembler()
	p := Participant{ID: "alice"}

	r1, ok := asm.ObserveInput(InputTranscript{
		Participant: p, Mode: stt.ModeReplacement, Text: "I can", ProviderFinality: FinalityProvisional,
	})
	s.Require().True(ok)
	s.Equal("I can", r1.Snapshot)
	s.Equal(FinalityProvisional, r1.ProviderFinality)

	r2, ok := asm.ObserveInput(InputTranscript{
		Participant: p, Mode: stt.ModeReplacement, Text: "I can't", ProviderFinality: FinalityProvisional,
	})
	s.Require().True(ok)
	s.Equal(r1.SegmentID, r2.SegmentID)
	s.Equal(2, r2.Revision)
	s.Equal("I can't", r2.Snapshot)

	cleared, ok := asm.ObserveInput(InputTranscript{
		Participant: p, Mode: stt.ModeReplacement, Text: "", ProviderFinality: FinalityProvisional,
	})
	s.Require().True(ok)
	s.Equal(r1.SegmentID, cleared.SegmentID)
	s.Equal(3, cleared.Revision)
	s.Equal("", cleared.Snapshot)
}

func (s *TranscriptAssemblerSuite) TestDuplicateEventIDIsDroppedWhileRepeatedWordsStay() {
	asm := NewTranscriptAssembler()
	p := Participant{ID: "alice"}

	first, ok := asm.ObserveInput(InputTranscript{Participant: p, Mode: stt.ModeDelta, Text: "yes ", EventID: "ev-1"})
	s.Require().True(ok)
	s.Equal("yes ", first.Snapshot)

	_, dup := asm.ObserveInput(InputTranscript{Participant: p, Mode: stt.ModeDelta, Text: "yes ", EventID: "ev-1"})
	s.False(dup, "replayed event with the same provider event ID must be deduplicated")

	second, ok := asm.ObserveInput(InputTranscript{Participant: p, Mode: stt.ModeDelta, Text: "yes", EventID: "ev-2"})
	s.Require().True(ok)
	s.Equal("yes yes", second.Snapshot, "distinct events with identical text must both be kept")
}

func (s *TranscriptAssemblerSuite) TestLateAsyncFinalUpdatesOriginalSegmentWithoutCorruptingNewTurn() {
	asm := NewTranscriptAssembler()
	p := Participant{ID: "alice"}

	s1 := asm.ObserveSpeechStarted(SpeechStarted{Participant: p, ItemID: "item-1"})
	s.Equal("item-1", s1.ItemID)

	// Turn 2 starts before Turn 1's async transcription finishes.
	s2 := asm.ObserveSpeechStarted(SpeechStarted{Participant: p, ItemID: "item-2"})
	s.Equal("item-2", s2.ItemID)

	late, ok := asm.ObserveInput(InputTranscript{
		Participant: p, SegmentID: "item-1", Mode: stt.ModeFinal, Text: "First turn",
		ProviderFinality: FinalityFinal, GroupClosed: true,
	})
	s.Require().True(ok)
	s.Equal("item-1", late.SegmentID)
	s.Equal("First turn", late.Snapshot)
	s.Equal(FinalityFinal, late.ProviderFinality)
	s.True(late.GroupClosed)

	turn2, ok := asm.ObserveInput(InputTranscript{
		Participant: p, SegmentID: "item-2", Mode: stt.ModeFinal, Text: "Second turn",
		ProviderFinality: FinalityFinal, GroupClosed: true,
	})
	s.Require().True(ok)
	s.Equal("item-2", turn2.SegmentID)
	s.Equal("Second turn", turn2.Snapshot)
}

func (s *TranscriptAssemblerSuite) TestSpeechStoppedKeepsSegmentIDAfterFinalAndClosesSilentTurn() {
	asm := NewTranscriptAssembler()
	p := Participant{ID: "alice"}

	// Gemini/GPT-Live emit ModeFinal before SpeechStopped{ItemID: ""}.
	started := asm.ObserveSpeechStarted(SpeechStarted{Participant: p})
	_, ok := asm.ObserveInput(InputTranscript{Participant: p, Mode: stt.ModeFinal, Text: "hello", GroupClosed: true})
	s.Require().True(ok)
	stopped := asm.ObserveSpeechStopped(SpeechStopped{Participant: p})
	s.Equal(started.ItemID, stopped.ItemID, "SpeechStopped after ModeFinal must carry the closed segment ID")

	// A silent turn with no transcript must close on SpeechStopped so the next turn gets a fresh ID.
	silentStart := asm.ObserveSpeechStarted(SpeechStarted{Participant: p})
	silentStop := asm.ObserveSpeechStopped(SpeechStopped{Participant: p})
	s.Equal(silentStart.ItemID, silentStop.ItemID)
	nextStart := asm.ObserveSpeechStarted(SpeechStarted{Participant: p})
	s.NotEqual(silentStart.ItemID, nextStart.ItemID)
}

func (s *TranscriptAssemblerSuite) TestCompleteResponseSynthesizesClosingOutputWithoutFabricatingProviderFinality() {
	asm := NewTranscriptAssembler()

	d1, ok := asm.ObserveOutput(OutputTranscript{ResponseID: "r1", Generation: 1, Mode: stt.ModeDelta, Text: "Hello "})
	s.Require().True(ok)
	s.Equal(1, d1.Revision)
	s.Equal("Hello ", d1.Snapshot)
	s.False(d1.GroupClosed)

	d2, ok := asm.ObserveOutput(OutputTranscript{ResponseID: "r1", Generation: 1, Mode: stt.ModeDelta, Text: "world."})
	s.Require().True(ok)
	s.Equal(2, d2.Revision)
	s.Equal("Hello world.", d2.Snapshot)

	closing, complete := asm.CompleteResponse(ResponseComplete{ResponseID: "r1", Generation: 1})
	s.Require().NotNil(closing)
	s.Equal(stt.ModeFinal, closing.Mode)
	s.Equal(3, closing.Revision)
	s.Equal("Hello world.", closing.Snapshot)
	s.True(closing.GroupClosed)
	s.Equal(FinalityUnspecified, closing.ProviderFinality, "closing a display group must not fabricate provider finality")
	s.Equal("Hello world.", complete.Text)
}

func (s *TranscriptAssemblerSuite) TestCompleteResponseDoesNotDuplicateAlreadyFinalizedOutput() {
	asm := NewTranscriptAssembler()

	_, ok := asm.ObserveOutput(OutputTranscript{ResponseID: "r1", Generation: 1, Mode: stt.ModeDelta, Text: "Hi"})
	s.Require().True(ok)
	final, ok := asm.ObserveOutput(OutputTranscript{
		ResponseID: "r1", Generation: 1, Mode: stt.ModeFinal, Text: "Hi",
		ProviderFinality: FinalityFinal, GroupClosed: true,
	})
	s.Require().True(ok)
	s.True(final.GroupClosed)
	s.Equal(FinalityFinal, final.ProviderFinality)

	closing, complete := asm.CompleteResponse(ResponseComplete{ResponseID: "r1", Generation: 1})
	s.Nil(closing)
	s.Equal("Hi", complete.Text)
}

func (s *TranscriptAssemblerSuite) TestMarkGapSplitsOpenInputAndFlagsBothInputAndOutputStreams() {
	asm := NewTranscriptAssembler()
	p := Participant{ID: "alice"}

	before, ok := asm.ObserveInput(InputTranscript{Participant: p, Mode: stt.ModeDelta, Text: "before drop"})
	s.Require().True(ok)

	asm.MarkGap()

	afterIn, ok := asm.ObserveInput(InputTranscript{Participant: p, Mode: stt.ModeDelta, Text: "after resume"})
	s.Require().True(ok)
	s.NotEqual(before.SegmentID, afterIn.SegmentID)
	s.Equal("after resume", afterIn.Snapshot)
	s.Equal(CaptureGapDetected, afterIn.CaptureStatus)

	afterOut, ok := asm.ObserveOutput(OutputTranscript{ResponseID: "r2", Generation: 2, Mode: stt.ModeDelta, Text: "back"})
	s.Require().True(ok)
	s.Equal(CaptureGapDetected, afterOut.CaptureStatus, "output stream must also report gap_detected after MarkGap")
}

func (s *TranscriptAssemblerSuite) TestSpeechStoppedBeforeOpenAIRealtimeDeltasKeepsSegmentOpen() {
	asm := NewTranscriptAssembler()
	p := Participant{ID: "alice"}

	asm.ObserveSpeechStarted(SpeechStarted{Participant: p, ItemID: "item-1"})
	asm.ObserveSpeechStopped(SpeechStopped{Participant: p, ItemID: "item-1"})

	delta, ok := asm.ObserveInput(InputTranscript{
		Participant: p, SegmentID: "item-1", Mode: stt.ModeDelta, Text: "Hi",
		ProviderFinality: FinalityProvisional,
	})
	s.Require().True(ok)
	s.False(delta.GroupClosed, "provisional delta arriving after speech_stopped must not emit group_closed=true")

	final, ok := asm.ObserveInput(InputTranscript{
		Participant: p, SegmentID: "item-1", Mode: stt.ModeFinal, Text: "Hi there.",
		ProviderFinality: FinalityFinal, GroupClosed: true,
	})
	s.Require().True(ok)
	s.True(final.GroupClosed)
	s.Equal("Hi there.", final.Snapshot)
}

func (s *TranscriptAssemblerSuite) TestProvisionalEmptyFinalClearsSnapshotInsteadOfPromotingInterimText() {
	asm := NewTranscriptAssembler()
	p := Participant{ID: "alice"}

	interim, ok := asm.ObserveInput(InputTranscript{
		Participant: p, Mode: stt.ModeReplacement, Text: "uh", ProviderFinality: FinalityProvisional,
	})
	s.Require().True(ok)
	s.Equal("uh", interim.Snapshot)

	closed, ok := asm.ObserveInput(InputTranscript{
		Participant: p, Mode: stt.ModeFinal, Text: "", ProviderFinality: FinalityProvisional, GroupClosed: true,
	})
	s.Require().True(ok)
	s.Equal(interim.SegmentID, closed.SegmentID)
	s.Equal("", closed.Snapshot)
	s.True(closed.GroupClosed)

	next, ok := asm.ObserveInput(InputTranscript{Participant: p, Mode: stt.ModeDelta, Text: "hello"})
	s.Require().True(ok)
	s.NotEqual(interim.SegmentID, next.SegmentID)
	s.Equal("hello", next.Snapshot)
}

