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
	// Wait is how long after the last key the keys pressed are sent.
	Wait time.Duration
}

// keyEntries collects the keys each person presses into one entry, which ends at endKey or
// wait after their last key.
type keyEntries struct {
	endKey string
	wait   time.Duration
	// pressed is told of the first key of each entry, as it is pressed.
	pressed func(participant stt.Participant)
	// entered is given each entry as it ends.
	entered func(participant stt.Participant, digits string)
}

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
					k.entered(entry.participant, entry.digits)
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
	if k.endKey != "" && key.Digit == k.endKey {
		delete(open, person)
		// A menu can ask for the end key alone ("press # to hear this again").
		if entry.digits == "" {
			entry.digits = key.Digit
		}
		k.entered(entry.participant, entry.digits)
		return
	}
	entry.digits += key.Digit
	entry.due = time.Now().Add(k.wait)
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

// keyPressed stops the reply being spoken the way the person's voice does, since a key
// pressed over a spoken menu answers it. A speech-to-speech model decides on its own turns.
func (a *Agent) keyPressed(participant stt.Participant) {
	if a.native() {
		return
	}
	if !a.floor().Talking {
		return
	}
	a.perform(Action{Kind: ActInterrupt, Participant: participant, Interruption: interruption{cause: causeKeys}})
}

// keysEntered answers an entry of keys as a turn of the person who pressed them, unless they
// left the call.
func (a *Agent) keysEntered(participant stt.Participant, digits string) {
	a.mu.Lock()
	_, left := a.departed[participant.ID]
	a.mu.Unlock()
	if left {
		return
	}
	text := keysText(digits)
	if a.native() {
		a.emitter.Send(KeysHeard{Participant: participant, Digits: digits})
		if err := a.respondNative(a.ctx, text, nil); err != nil && !errors.Is(err, errNotJoined) {
			a.fail(err, "sts")
		}
		return
	}
	turnID := replyPrefix + turnStamp()
	a.emitter.Send(KeysHeard{TurnID: turnID, Participant: participant, Digits: digits})
	sendHeard(a.emitter, a.options.OnHeard, Heard{Participant: participant, Text: text})
	err := a.respondTurn(turnID, participant, text, heard{at: time.Now()}, "", nil, options.LLM{}, routing.Caller{}, false, "")
	if err != nil && !errors.Is(err, errNotJoined) {
		a.fail(err, "llm")
	}
}

// keysText is an entry of keys as the model reads it. The brackets say that the person
// pressed the keys and did not say them.
func keysText(digits string) string {
	return "[pressed on the phone keypad: " + digits + "]"
}
