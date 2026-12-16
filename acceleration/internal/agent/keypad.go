package agent

import (
	"errors"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/options"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
)

// KeypadOptions is how the agent collects the keys a person presses into one entry.
type KeypadOptions struct {
	// EndKey sends the keys pressed before it at once. Empty means only Wait sends them.
	EndKey string
	// Wait is how long to wait after the last key before the keys pressed are sent.
	Wait time.Duration
}

// keyEntries collects the keys each person presses into one entry. An entry ends at endKey,
// or wait after the person's last key.
type keyEntries struct {
	endKey string
	wait   time.Duration
	// pressed is called with the person when they press the first key of an entry.
	pressed func(participant stt.Participant)
	// entered is given each entry as it ends. It returns false to keep the entry open: the
	// keys pressed meanwhile join it, and it is offered again after keysRetry.
	entered func(participant stt.Participant, digits string) bool
}

// keysRetry is how soon an entry the agent did not take yet is offered again.
const keysRetry = 250 * time.Millisecond

// keyEntry is the keys one person has pressed so far.
type keyEntry struct {
	participant stt.Participant
	digits      string
	due         time.Time
}

// collect runs until keys closes. An entry still open then is dropped, since the call is
// over and nobody hears an answer to it.
func (k keyEntries) collect(keys <-chan KeyPress) {
	open := map[string]*keyEntry{}
	timer := time.NewTimer(k.wait)
	timer.Stop()
	defer timer.Stop()
	for {
		select {
		case key, ok := <-keys:
			if !ok {
				return
			}
			k.press(open, key)
		case <-timer.C:
			now := time.Now()
			for person, entry := range open {
				if !now.Before(entry.due) {
					delete(open, person)
					k.enter(open, entry)
				}
			}
		}
		var next time.Time
		for _, entry := range open {
			if next.IsZero() || entry.due.Before(next) {
				next = entry.due
			}
		}
		if !next.IsZero() {
			timer.Reset(time.Until(next))
		}
	}
}

func (k keyEntries) press(open map[string]*keyEntry, key KeyPress) {
	person := key.Participant.UserID
	entry := open[person]
	if entry == nil {
		entry = &keyEntry{participant: key.Participant}
		open[person] = entry
		k.pressed(key.Participant)
	}
	// A key pressed before the person was reported names them by user only.
	if key.Participant.ID != "" {
		entry.participant = key.Participant
	}
	if k.endKey != "" && key.Digit == k.endKey {
		delete(open, person)
		// A menu can ask for the end key alone ("press # to hear this again").
		if entry.digits == "" {
			entry.digits = key.Digit
		}
		k.enter(open, entry)
		return
	}
	entry.digits += key.Digit
	entry.due = time.Now().Add(k.wait)
}

// enter gives an ended entry to entered, or opens it again if entered does not take it yet.
func (k keyEntries) enter(open map[string]*keyEntry, entry *keyEntry) {
	if k.entered(entry.participant, entry.digits) {
		return
	}
	entry.due = time.Now().Add(keysRetry)
	open[entry.participant.UserID] = entry
}

// consumeKeys answers each entry of keys a person presses as a turn of theirs.
func (a *Agent) consumeKeys(keypad Keypad) {
	defer a.running.Done()
	keyEntries{
		endKey:  a.options.Keypad.EndKey,
		wait:    a.options.Keypad.Wait,
		pressed: a.keyPressed,
		entered: a.keysEntered,
	}.collect(keypad.Keys())
}

// keyPressed stops the reply that is being spoken, as the person's voice would, because a key
// pressed over a spoken menu answers the menu. A speech-to-speech model decides on its own turns.
// A key does not stop the person's own key reply while the model writes it: the key goes into
// the next entry.
func (a *Agent) keyPressed(participant stt.Participant) {
	if a.native() {
		return
	}
	if !a.floor().Talking || a.writingKeyReply(participant) {
		return
	}
	a.perform(Action{Kind: ActInterrupt, Participant: participant, Interruption: interruption{cause: causeKeys}})
}

// keysEntered answers an entry of keys as a turn of the person who pressed them, unless they
// left the call. It does not take the entry while the model writes that person's last key
// reply, so a person who keeps pressing keys starts one request at a time.
func (a *Agent) keysEntered(participant stt.Participant, digits string) bool {
	if a.writingKeyReply(participant) {
		return false
	}
	a.mu.Lock()
	_, left := a.departed[participant.ID]
	if participant.ID == "" {
		// The edge names by user only a person it has not reported yet, or one who left.
		sessions, joined := a.sessionsOf[participant.UserID]
		left = joined && len(sessions) == 0
	}
	a.mu.Unlock()
	if left {
		return true
	}
	text := keysText(digits)
	if a.native() {
		a.emitter.Send(KeysHeard{Participant: participant, Digits: digits})
		if err := a.respondNative(a.ctx, text, nil); err != nil && !errors.Is(err, errNotJoined) {
			a.fail(err, "sts")
		}
		return true
	}
	turnID := replyPrefix + turnStamp()
	a.mu.Lock()
	a.keyTurns[participant.UserID] = turnID
	a.mu.Unlock()
	a.emitter.Send(KeysHeard{TurnID: turnID, Participant: participant, Digits: digits})
	sendHeard(a.emitter, a.options.OnHeard, Heard{Participant: participant, Text: text})
	err := a.respondTurn(turnID, participant, text, heard{at: time.Now()}, "", nil, options.LLM{}, routing.Caller{}, false, "")
	if err != nil && !errors.Is(err, errNotJoined) {
		a.fail(err, "llm")
	}
	return true
}

// writingKeyReply reports whether the model is writing the reply to the person's last keys.
func (a *Agent) writingKeyReply(participant stt.Participant) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	turnID, ok := a.keyTurns[participant.UserID]
	return ok && a.generating && a.speakingTurn == turnID
}

// keysText is an entry of keys as the model reads it. The brackets say that the person
// pressed the keys and did not say them.
func keysText(digits string) string {
	return "[pressed on the phone keypad: " + digits + "]"
}
