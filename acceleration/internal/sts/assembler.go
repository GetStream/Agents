package sts

import (
	"cmp"
	"crypto/rand"
	"slices"
	"strings"
	"sync"

	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
)

const (
	// maxSeenEvents bounds event-ID deduplication memory while covering multi-second
	// replay windows (such as GPT-Live's 3-second sideband replay) with margin.
	maxSeenEvents = 1024
	// maxTrackedSegments bounds retained input and output segments kept so late async
	// transcripts can revise their segment by ID without unbounded memory growth.
	maxTrackedSegments = 64
)

type segmentState struct {
	id               string
	revision         int
	buf              strings.Builder
	snapshot         string
	closed           bool
	providerFinality Finality
	captureStatus    CaptureStatus
}

func (s *segmentState) apply(mode stt.Mode, text string, finality Finality, groupClosed bool, status CaptureStatus) (stt.Mode, string) {
	mode = cmp.Or(mode, stt.ModeDelta)
	switch mode {
	case stt.ModeReplacement:
		s.buf.Reset()
		s.snapshot = text
	case stt.ModeFinal:
		if text != "" {
			s.buf.Reset()
			s.snapshot = text
		} else if finality == FinalityProvisional || s.providerFinality == FinalityProvisional {
			// An interim-only turn that closed without any committed text must clear its
			// provisional hypothesis instead of promoting it to a final Heard line.
			s.buf.Reset()
			s.snapshot = ""
		}
		s.closed = true
	default:
		if s.buf.Len() == 0 && s.snapshot != "" {
			s.buf.WriteString(s.snapshot)
		}
		s.buf.WriteString(text)
		s.snapshot = s.buf.String()
	}

	if groupClosed {
		s.closed = true
	}
	s.providerFinality = cmp.Or(finality, s.providerFinality, FinalityUnspecified)
	s.captureStatus = cmp.Or(status, s.captureStatus, CaptureCompleteSoFar)
	s.revision++
	return mode, s.snapshot
}

// TranscriptAssembler turns raw provider transcript mutations into a uniform,
// deduplicated, monotonically revisioned transcript stream across every STS model.
//
// It keeps four concepts independent: the native text mutation (Mode), provider
// recognition finality (ProviderFinality), application display-group closure
// (GroupClosed), and capture completeness (CaptureStatus).
type TranscriptAssembler struct {
	mu sync.Mutex

	seenOrder []string
	seen      map[string]struct{}

	activeInput    map[string]*segmentState
	lastInputID    map[string]string
	inputByID      map[string]*segmentState
	inputIDOrder   []string
	outputByID     map[string]*segmentState
	outputIDOrder  []string

	inputGapPending  bool
	outputGapPending bool
}

// NewTranscriptAssembler returns an assembler scoped to one provider session.
func NewTranscriptAssembler() *TranscriptAssembler {
	return &TranscriptAssembler{
		seen:        make(map[string]struct{}),
		activeInput: make(map[string]*segmentState),
		lastInputID: make(map[string]string),
		inputByID:   make(map[string]*segmentState),
		outputByID:  make(map[string]*segmentState),
	}
}

// MarkGap records a transport break or session resumption so subsequent updates on both
// input and output streams surface capture_status="gap_detected" and in-flight segments
// do not silently merge pre-drop and post-resume speech.
func (a *TranscriptAssembler) MarkGap() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.inputGapPending = true
	a.outputGapPending = true
	for key, seg := range a.activeInput {
		seg.captureStatus = CaptureGapDetected
		seg.closed = true
		a.lastInputID[key] = seg.id
		delete(a.activeInput, key)
	}
	for _, seg := range a.outputByID {
		seg.captureStatus = CaptureGapDetected
	}
}

// ObserveSpeechStarted anchors a stable segment ID when a participant begins speaking,
// allowing clients to place the user turn before any overlapping assistant response.
func (a *TranscriptAssembler) ObserveSpeechStarted(started SpeechStarted) SpeechStarted {
	a.mu.Lock()
	defer a.mu.Unlock()

	key := participantKey(started.Participant)
	if started.ItemID != "" {
		if existing, ok := a.inputByID[started.ItemID]; ok {
			a.activeInput[key] = existing
			return started
		}
	}
	if cur, ok := a.activeInput[key]; ok && !cur.closed {
		if started.ItemID == "" {
			started.ItemID = cur.id
			return started
		}
		if cur.id == started.ItemID {
			return started
		}
	}
	id := started.ItemID
	if id == "" {
		id = newSegmentID()
		started.ItemID = id
	}
	seg := a.newInputSegmentLocked(id)
	a.activeInput[key] = seg
	return started
}

// ObserveSpeechStopped attaches the active or just-closed segment ID when the provider
// omitted one, and closes silent turns that produced no transcript so the next turn gets
// a fresh segment ID.
func (a *TranscriptAssembler) ObserveSpeechStopped(stopped SpeechStopped) SpeechStopped {
	a.mu.Lock()
	defer a.mu.Unlock()

	key := participantKey(stopped.Participant)
	if cur, ok := a.activeInput[key]; ok {
		if stopped.ItemID == "" {
			stopped.ItemID = cur.id
		}
		if cur.revision == 0 {
			// Detach from activeInput so a subsequent silent turn gets a fresh segment ID,
			// while keeping cur.closed false so late async deltas (OpenAI Realtime) stay open.
			a.lastInputID[key] = cur.id
			delete(a.activeInput, key)
		}
		return stopped
	}
	if stopped.ItemID == "" {
		stopped.ItemID = a.lastInputID[key]
	}
	return stopped
}

// ObserveInput applies one native input transcript mutation and returns the enriched
// event. Returns false only when EventID proves the event is a duplicate replay.
func (a *TranscriptAssembler) ObserveInput(in InputTranscript) (InputTranscript, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if in.EventID != "" && !a.rememberEventLocked(in.EventID) {
		return InputTranscript{}, false
	}

	key := participantKey(in.Participant)
	seg := a.inputSegmentLocked(key, in.SegmentID)
	mode, snapshot := seg.apply(in.Mode, in.Text, in.ProviderFinality, in.GroupClosed, in.CaptureStatus)

	out := in
	out.Mode = mode
	out.SegmentID = seg.id
	out.Revision = seg.revision
	out.Snapshot = snapshot
	out.ProviderFinality = seg.providerFinality
	out.GroupClosed = seg.closed
	out.CaptureStatus = seg.captureStatus

	if seg.closed {
		a.lastInputID[key] = seg.id
		if cur, ok := a.activeInput[key]; ok && cur == seg {
			delete(a.activeInput, key)
		}
	}
	return out, true
}

// ObserveOutput applies one native output transcript mutation and returns the enriched
// event. Returns false only when EventID proves the event is a duplicate replay.
func (a *TranscriptAssembler) ObserveOutput(in OutputTranscript) (OutputTranscript, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if in.EventID != "" && !a.rememberEventLocked(in.EventID) {
		return OutputTranscript{}, false
	}

	respKey := cmp.Or(in.ResponseID, in.SegmentID)
	seg := a.outputSegmentLocked(respKey, in.SegmentID)
	mode, snapshot := seg.apply(in.Mode, in.Text, in.ProviderFinality, in.GroupClosed, in.CaptureStatus)

	out := in
	out.Mode = mode
	out.SegmentID = seg.id
	out.Revision = seg.revision
	out.Snapshot = snapshot
	out.ProviderFinality = seg.providerFinality
	out.GroupClosed = seg.closed
	out.CaptureStatus = seg.captureStatus
	return out, true
}

// CompleteResponse populates complete.Text from the assembled output transcript when
// absent, and synthesizes a closing OutputTranscript if output text streamed without a
// closing ModeFinal/GroupClosed update (as on Gemini Live and OpenAI GPT-Live).
func (a *TranscriptAssembler) CompleteResponse(complete ResponseComplete) (*OutputTranscript, ResponseComplete) {
	a.mu.Lock()
	defer a.mu.Unlock()

	seg, ok := a.outputByID[complete.ResponseID]
	if !ok {
		return nil, complete
	}
	delete(a.outputByID, complete.ResponseID)

	snapshot := strings.TrimSpace(seg.snapshot)
	if complete.Text == "" && snapshot != "" {
		complete.Text = snapshot
	}
	if seg.closed || snapshot == "" {
		return nil, complete
	}

	seg.closed = true
	seg.revision++
	status := seg.captureStatus
	if complete.Interrupted && status == CaptureCompleteSoFar {
		status = CaptureIncomplete
	}
	closing := &OutputTranscript{
		ResponseID:       complete.ResponseID,
		Generation:       complete.Generation,
		Mode:             stt.ModeFinal,
		Text:             snapshot,
		SegmentID:        seg.id,
		Revision:         seg.revision,
		Snapshot:         snapshot,
		ProviderFinality: seg.providerFinality,
		GroupClosed:      true,
		CaptureStatus:    status,
	}
	return closing, complete
}

func (a *TranscriptAssembler) newInputSegmentLocked(id string) *segmentState {
	status := CaptureCompleteSoFar
	if a.inputGapPending {
		a.inputGapPending = false
		status = CaptureGapDetected
	}
	seg := &segmentState{
		id:               id,
		providerFinality: FinalityUnspecified,
		captureStatus:    status,
	}
	a.inputByID[id] = seg
	a.inputIDOrder = append(a.inputIDOrder, id)
	for len(a.inputIDOrder) > maxTrackedSegments {
		evict := a.inputIDOrder[0]
		a.inputIDOrder = slices.Delete(a.inputIDOrder, 0, 1)
		if candidate := a.inputByID[evict]; candidate != nil {
			delete(a.inputByID, evict)
			for key, active := range a.activeInput {
				if active == candidate {
					delete(a.activeInput, key)
				}
			}
		}
	}
	return seg
}

func (a *TranscriptAssembler) inputSegmentLocked(key, segmentID string) *segmentState {
	if segmentID != "" {
		if existing, ok := a.inputByID[segmentID]; ok {
			return existing
		}
		seg := a.newInputSegmentLocked(segmentID)
		a.activeInput[key] = seg
		return seg
	}
	if cur, ok := a.activeInput[key]; ok && !cur.closed {
		return cur
	}
	seg := a.newInputSegmentLocked(newSegmentID())
	a.activeInput[key] = seg
	return seg
}

func (a *TranscriptAssembler) outputSegmentLocked(respKey, segmentID string) *segmentState {
	if respKey != "" {
		if existing, ok := a.outputByID[respKey]; ok {
			return existing
		}
	}
	id := cmp.Or(segmentID, respKey)
	if id == "" {
		id = newSegmentID()
	}
	status := CaptureCompleteSoFar
	if a.outputGapPending {
		a.outputGapPending = false
		status = CaptureGapDetected
	}
	seg := &segmentState{
		id:               id,
		providerFinality: FinalityUnspecified,
		captureStatus:    status,
	}
	if respKey != "" {
		a.outputByID[respKey] = seg
		a.outputIDOrder = append(a.outputIDOrder, respKey)
		for len(a.outputIDOrder) > maxTrackedSegments {
			evict := a.outputIDOrder[0]
			a.outputIDOrder = slices.Delete(a.outputIDOrder, 0, 1)
			delete(a.outputByID, evict)
		}
	}
	return seg
}

func (a *TranscriptAssembler) rememberEventLocked(eventID string) bool {
	if _, dup := a.seen[eventID]; dup {
		return false
	}
	a.seen[eventID] = struct{}{}
	a.seenOrder = append(a.seenOrder, eventID)
	if len(a.seenOrder) > maxSeenEvents {
		delete(a.seen, a.seenOrder[0])
		a.seenOrder = slices.Delete(a.seenOrder, 0, 1)
	}
	return true
}

func participantKey(p Participant) string {
	return cmp.Or(p.ID, p.UserID, "caller")
}

func newSegmentID() string {
	return "seg-" + rand.Text()
}
