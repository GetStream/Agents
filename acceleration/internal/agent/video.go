package agent

import (
	"errors"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/sts"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stsrouter"
)

// consumeVideo hands what the participants show to a speech-to-speech model, or keeps it for a
// cascade's turns. Each frame goes to whichever pipeline runs as it arrives, since a session can
// move between the two mid-call.
//
// Once the model hears a participant, it sees only them, so the frames of anybody else are
// dropped, as their audio is. While a participant shares their screen their camera is dropped,
// since the model has one picture to look at, and the screen is what they mean to show. A model
// that takes no images is sent none after its first refusal, which leaves the call as it was:
// the agent still hears and speaks, it only does not see.
func (a *Agent) consumeVideo(video VideoEdge) {
	defer a.running.Done()

	// refused is the session that refused a frame, so a session opened after it is offered
	// frames again, and failed the last session a frame could not be sent to, so the failure is
	// logged once a session.
	var refused, failed *stsrouter.Session
	// screens is when the latest screen frame of each participant expires.
	screens := map[string]time.Time{}
	for frame := range video.Video() {
		if !a.native() {
			a.keepFrame(frame)
			continue
		}
		if frame.ScreenShare {
			screens[frame.Participant.ID] = frame.Expires
		} else if expires, ok := screens[frame.Participant.ID]; ok && !expired(expires, time.Now()) {
			continue
		}
		if a.switching.Load() {
			continue
		}
		a.mu.Lock()
		bound, session := a.bound.ID, a.sts
		a.mu.Unlock()
		if session == nil || session == refused || (bound != "" && frame.Participant.ID != bound) {
			continue
		}
		err := session.SendFrame(frame.Image)
		switch {
		case err == nil:
		case errors.Is(err, sts.ErrNoImages):
			refused = session
			a.logger.Info("the speech-to-speech model takes no images, so it is sent no frames")
		case session != failed:
			failed = session
			a.logger.Warn("could not send a frame to the speech-to-speech session", "error", err)
		}
	}
}
