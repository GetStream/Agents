package agent

import (
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/llm"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
)

// frameSource is what one participant shows: their camera, or their shared screen.
type frameSource struct {
	participant string
	screen      bool
}

// frameCaptions tell the model what a frame without a caption of its own is, as it goes
// with the words its participant said.
var frameCaptions = map[bool]string{
	false: "[their camera as they said this]",
	true:  "[their shared screen as they said this]",
}

// keepFrame keeps the latest frame of each camera and screen in the call, so a turn shows the
// model what its participant shows as they speak, and nothing older.
func (a *Agent) keepFrame(frame InboundFrame) {
	a.mu.Lock()
	a.frames[frameSource{participant: frame.Participant.ID, screen: frame.ScreenShare}] = frame
	a.mu.Unlock()
}

// framesLocked are the frames a turn of participant's shows the model: the latest of their
// camera, then of their screen, unless it expired. A model that takes no images is shown none.
// Agent.mu must be held.
func (a *Agent) framesLocked(participant stt.Participant) []llm.ImagePart {
	if a.llm == nil || !a.llm.Capabilities().Accepts(llm.ModalityImage) {
		return nil
	}
	var shown []llm.ImagePart
	for _, screen := range []bool{false, true} {
		kept, ok := a.frames[frameSource{participant: participant.ID, screen: screen}]
		if !ok || expired(kept.Expires, time.Now()) {
			continue
		}
		frame := kept.Image
		if frame.Caption == "" {
			frame.Caption = frameCaptions[screen]
		}
		shown = append(shown, frame)
	}
	return shown
}

// expired reports whether a frame that expires at expires no longer shows what its participant
// shows.
func expired(expires, now time.Time) bool {
	return !expires.IsZero() && !now.Before(expires)
}

// takeFramesLocked is framesLocked for the turn being answered, which they go with alone, as a
// photo does (keepTurnLocked). They are taken, so a later turn shows only frames that came
// after, and a camera turned off is not shown as it last was. Agent.mu must be held.
func (a *Agent) takeFramesLocked(participant stt.Participant) []llm.ImagePart {
	shown := a.framesLocked(participant)
	a.dropFramesLocked(participant.ID)
	return shown
}

// dropFramesLocked forgets what a participant showed. Agent.mu must be held.
func (a *Agent) dropFramesLocked(participantID string) {
	delete(a.frames, frameSource{participant: participantID})
	delete(a.frames, frameSource{participant: participantID, screen: true})
}
