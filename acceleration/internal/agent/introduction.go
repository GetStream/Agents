package agent

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/tts"
)

// greetingDue is how long an introduction waits for the first words of the person who joined. People
// greet when they pick up, and the transcriber needs a moment to write the greeting down.
const greetingDue = time.Second

// greetingLimit is the longest an introduction waits for people to stop talking. A greeting takes two
// or three seconds, and a recording or a loud room may never be quiet.
const greetingLimit = 5 * time.Second

// introduction is the summary of a warm transfer, from the moment the person joins. Agent.mu guards it.
type introduction struct {
	// asked is set once the voice or the native model has been given the summary.
	asked bool
	// turn is the turn that says it. A native model names it only when its reply starts.
	turn string
	// played is set once the voice has sent the whole introduction.
	played bool
}

// started reports whether the introduction has begun, so nothing people say may stop the agent.
func (i *introduction) started() bool { return i != nil && i.asked }

// awaited reports whether a native model was asked for the introduction and has not begun it.
func (i *introduction) awaited() bool { return i.started() && i.turn == "" }

// sent notes that the voice has finished a turn. whole is false when it stopped before the end.
func (i *introduction) sent(turnID string, whole bool) {
	if i.started() && i.turn == turnID && whole {
		i.played = true
	}
}

// spokenWhole reports whether a voice made all the sound of an utterance.
func spokenWhole(done tts.SynthesisComplete) bool {
	return !done.Interrupted && done.AudioDurationMs > 0
}

// awaitGreeting waits until the person who joined has finished their greeting, so the agent does not
// talk over it.
func (a *Agent) awaitGreeting(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, greetingLimit)
	defer cancel()
	ticker := time.NewTicker(arrivalPoll)
	defer ticker.Stop()
	for joined := time.Now(); ; {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		a.mu.Lock()
		talking := a.callerHasFloorLocked()
		a.mu.Unlock()
		if !talking && !a.converse.Listening() && time.Since(joined) >= greetingDue {
			return
		}
	}
}

// introducedLocked reports whether the introduction played to its end. The caller holds the lock.
func (a *Agent) introducedLocked() bool {
	if a.introduction == nil || !a.introduction.played {
		return false
	}
	_, cut := a.abandoned[a.introduction.turn]
	return !cut
}

// keepOverIntroduction adds a turn said during a warm transfer's introduction to the history, and
// reports whether it did. It starts no reply, since the agent is about to leave and would cut it.
func (a *Agent) keepOverIntroduction(answer Action) bool {
	ready := answer.Candidate
	a.mu.Lock()
	if a.introduction == nil {
		a.mu.Unlock()
		return false
	}
	a.heardLocked(false)
	a.keepTurnLocked(ready.Participant, strings.TrimSpace(answer.Unanswered+" "+ready.Said()), 0, nil, false)
	a.lastParticipant = ready.Participant
	a.toolRounds = 0
	a.mu.Unlock()
	a.dropSpeculation(ready.ID)
	if answer.Aside != "" {
		a.converse.restoreAside(ready.Participant.ID, answer.Aside)
	}
	return true
}

// introductionCut is the error of an introduction that did not play to its end. A closed agent speaks
// to nobody, so it gets the reason it closed.
func (a *Agent) introductionCut() error {
	if err := a.ctx.Err(); err != nil {
		return fmt.Errorf("agent: finish the handover summary: %w", err)
	}
	return errIntroductionCut
}
