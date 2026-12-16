package agent

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/llm"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
)

func TestKeypadSuite(t *testing.T) {
	suite.Run(t, new(KeypadSuite))
}

// KeypadSuite checks how the keys a person presses are collected into entries. Each test
// runs on a fake clock, so a wait of seconds takes no time.
type KeypadSuite struct {
	suite.Suite
	alice, bob stt.Participant
}

func (s *KeypadSuite) SetupTest() {
	s.alice = stt.Participant{ID: "session-alice", UserID: "alice"}
	s.bob = stt.Participant{ID: "session-bob", UserID: "bob"}
}

// entry is one entry the collector sent, and when.
type entry struct {
	participant stt.Participant
	digits      string
	at          time.Time
}

// keypad is a running collector, with what it sent.
type keypad struct {
	keys    chan KeyPress
	entries chan entry
	firsts  chan stt.Participant
	done    chan struct{}
	// busy has the collector's receiver refuse each entry, as an agent does while it writes
	// the person's last key reply.
	busy atomic.Bool
}

// collecting starts a collector with endKey and a wait of 2 s. Call it inside the bubble.
func (s *KeypadSuite) collecting(endKey string) *keypad {
	k := &keypad{
		keys:    make(chan KeyPress),
		entries: make(chan entry, 8),
		firsts:  make(chan stt.Participant, 8),
		done:    make(chan struct{}),
	}
	collector := keyEntries{
		endKey:  endKey,
		wait:    2 * time.Second,
		pressed: func(participant stt.Participant) { k.firsts <- participant },
		entered: func(participant stt.Participant, digits string) bool {
			if k.busy.Load() {
				return false
			}
			k.entries <- entry{participant: participant, digits: digits, at: time.Now()}
			return true
		},
	}
	go func() {
		defer close(k.done)
		collector.collect(k.keys)
	}()
	return k
}

func (k *keypad) press(participant stt.Participant, digits string) {
	for _, digit := range digits {
		k.keys <- KeyPress{Participant: participant, Digit: string(digit)}
	}
}

// sent returns the entries sent so far, once every goroutine of the bubble waits.
func (k *keypad) sent() []entry {
	synctest.Wait()
	var sent []entry
	for {
		select {
		case e := <-k.entries:
			sent = append(sent, e)
		default:
			return sent
		}
	}
}

func (k *keypad) stop() {
	close(k.keys)
	<-k.done
}

func (s *KeypadSuite) TestTheEndKeySendsTheEntryAtOnce() {
	synctest.Test(s.T(), func(*testing.T) {
		k := s.collecting("#")
		defer k.stop()
		started := time.Now()

		k.press(s.alice, "123#")

		sent := k.sent()
		s.Require().Len(sent, 1)
		s.Equal("123", sent[0].digits, "the end key is not one of the digits")
		s.Equal(s.alice, sent[0].participant)
		s.Equal(started, sent[0].at, "the end key does not wait")
	})
}

// An entry the agent cannot take yet stays open: the keys pressed meanwhile join it, and the
// whole of it is sent once, when the agent takes it.
func (s *KeypadSuite) TestAnEntryNotTakenYetGathersTheKeysPressedMeanwhile() {
	synctest.Test(s.T(), func(*testing.T) {
		k := s.collecting("#")
		defer k.stop()
		k.busy.Store(true)

		k.press(s.alice, "12#")
		k.press(s.alice, "3#")
		time.Sleep(5 * time.Second)
		s.Empty(k.sent(), "the agent took nothing")

		k.busy.Store(false)
		time.Sleep(keysRetry)

		sent := k.sent()
		s.Require().Len(sent, 1, "one entry for all the keys")
		s.Equal("123", sent[0].digits)
	})
}

// An entry started by a key from before the person was reported takes the person from a later
// key, which names their session.
func (s *KeypadSuite) TestAnEntryTakesThePersonFromAKeyThatNamesTheirSession() {
	synctest.Test(s.T(), func(*testing.T) {
		k := s.collecting("#")
		defer k.stop()

		k.press(stt.Participant{UserID: "alice"}, "1")
		k.press(s.alice, "2#")

		sent := k.sent()
		s.Require().Len(sent, 1, "one entry for one person")
		s.Equal("12", sent[0].digits)
		s.Equal(s.alice, sent[0].participant)
	})
}

func (s *KeypadSuite) TestAnEntryWithoutTheEndKeyIsSentAfterTheWait() {
	synctest.Test(s.T(), func(*testing.T) {
		k := s.collecting("#")
		defer k.stop()
		started := time.Now()

		k.press(s.alice, "12")
		time.Sleep(1999 * time.Millisecond)
		s.Empty(k.sent(), "the wait is not over")
		time.Sleep(time.Millisecond)

		sent := k.sent()
		s.Require().Len(sent, 1)
		s.Equal("12", sent[0].digits)
		s.Equal(started.Add(2*time.Second), sent[0].at)
	})
}

func (s *KeypadSuite) TestEachKeyStartsTheWaitAgain() {
	synctest.Test(s.T(), func(*testing.T) {
		k := s.collecting("#")
		defer k.stop()

		k.press(s.alice, "1")
		time.Sleep(1500 * time.Millisecond)
		k.press(s.alice, "2")
		time.Sleep(1500 * time.Millisecond)
		s.Empty(k.sent(), "the second key started the wait again")
		time.Sleep(500 * time.Millisecond)

		sent := k.sent()
		s.Require().Len(sent, 1)
		s.Equal("12", sent[0].digits)
	})
}

func (s *KeypadSuite) TestTheEndKeyAloneIsSentAsItsDigit() {
	synctest.Test(s.T(), func(*testing.T) {
		k := s.collecting("#")
		defer k.stop()

		k.press(s.alice, "#")

		sent := k.sent()
		s.Require().Len(sent, 1)
		s.Equal("#", sent[0].digits, "a menu can ask for # alone")
	})
}

func (s *KeypadSuite) TestWithNoEndKeyTheHashIsADigit() {
	synctest.Test(s.T(), func(*testing.T) {
		k := s.collecting("")
		defer k.stop()

		k.press(s.alice, "1#2")
		s.Empty(k.sent(), "only the wait sends an entry")
		time.Sleep(2 * time.Second)

		sent := k.sent()
		s.Require().Len(sent, 1)
		s.Equal("1#2", sent[0].digits)
	})
}

func (s *KeypadSuite) TestTheStarCanBeTheEndKey() {
	synctest.Test(s.T(), func(*testing.T) {
		k := s.collecting("*")
		defer k.stop()

		k.press(s.alice, "5#*")

		sent := k.sent()
		s.Require().Len(sent, 1)
		s.Equal("5#", sent[0].digits)
	})
}

func (s *KeypadSuite) TestTwoPeopleGetAnEntryEach() {
	synctest.Test(s.T(), func(*testing.T) {
		k := s.collecting("#")
		defer k.stop()

		k.press(s.alice, "1")
		k.press(s.bob, "9")
		k.press(s.alice, "2#")

		sent := k.sent()
		s.Require().Len(sent, 1)
		s.Equal(entry{participant: s.alice, digits: "12", at: sent[0].at}, sent[0], "bob's key is not in alice's entry")
		time.Sleep(2 * time.Second)
		sent = k.sent()
		s.Require().Len(sent, 1)
		s.Equal(s.bob, sent[0].participant)
		s.Equal("9", sent[0].digits)
	})
}

func (s *KeypadSuite) TestOnlyTheFirstKeyOfAnEntryIsReportedAsPressed() {
	synctest.Test(s.T(), func(*testing.T) {
		k := s.collecting("#")
		defer k.stop()

		k.press(s.alice, "123#")
		k.press(s.alice, "4")
		synctest.Wait()

		s.Len(k.firsts, 2, "one for 123#, one for the entry that 4 starts")
		s.Equal(s.alice, <-k.firsts)
	})
}

func (s *KeypadSuite) TestAnOpenEntryIsDroppedWhenTheKeysEnd() {
	synctest.Test(s.T(), func(*testing.T) {
		k := s.collecting("#")

		k.press(s.alice, "12")
		k.stop()
		time.Sleep(2 * time.Second)

		s.Empty(k.sent(), "the call is over, so nobody hears an answer")
	})
}

// keypadEdge is a loopback edge that hears the keys a person presses.
type keypadEdge struct {
	*loopbackEdge
	keys  chan KeyPress
	close *sync.Once
}

func (e keypadEdge) Keys() <-chan KeyPress { return e.keys }

func (e keypadEdge) Leave() error {
	err := e.loopbackEdge.Leave()
	e.close.Do(func() { close(e.keys) })
	return err
}

// hearsKeys has the agent joined next on an edge with keys, with the keypad on unless off,
// and returns where the test presses them.
func (s *AgentSuite) hearsKeys(on bool) chan KeyPress {
	keys := make(chan KeyPress, 8)
	s.edgeFactory = func(edge *loopbackEdge) Edge {
		return keypadEdge{loopbackEdge: edge, keys: keys, close: &sync.Once{}}
	}
	if on {
		s.keypad = &KeypadOptions{EndKey: "#", Wait: 2 * time.Second}
	}
	return keys
}

func pressing(keys chan KeyPress, participant stt.Participant, digits string) {
	for _, digit := range digits {
		keys <- KeyPress{Participant: participant, Digit: string(digit)}
	}
}

func (s *AgentSuite) TestTheKeysAPersonPressesAreATurnOfTheirs() {
	s.onFakeClock(func() {
		keys := s.hearsKeys(true)
		s.join(true)
		caller := stt.Participant{ID: "session-1", UserID: "sip-+15550100"}

		pressing(keys, caller, "42#")

		s.eventually(func() bool { return len(s.model.requests()) == 1 }, "the keys were never answered")
		var said []string
		for _, message := range s.model.requests()[0].Input {
			if message.Role == llm.User && !strings.HasPrefix(message.Content, "[Note from the system") {
				said = append(said, message.Content)
			}
		}
		s.Require().Len(said, 1, "one turn for the whole entry")
		s.Contains(said[0], "42")
		s.NotContains(said[0], "#", "the end key is not one of the digits")
		pressed, ok := firstOf[KeysHeard](s.reported())
		s.Require().True(ok, "nobody was told of the keys")
		s.Equal(caller, pressed.Participant)
		s.Equal("42", pressed.Digits)
		responding, ok := firstOf[Responding](s.reported())
		s.Require().True(ok)
		s.Equal(caller, responding.Participant, "the turn is the caller's, not a typed one")
		heard, ok := firstOf[Heard](s.reported())
		s.Require().True(ok, "the transcript takes a caller's line from Heard")
		s.Equal(caller, heard.Participant)
	})
}

func (s *AgentSuite) TestKeysAreNotHeardWithTheKeypadOff() {
	s.onFakeClock(func() {
		keys := s.hearsKeys(false)
		s.join(true)

		pressing(keys, stt.Participant{ID: "session-1", UserID: "sip-+15550100"}, "1#")
		time.Sleep(3 * time.Second)
		synctest.Wait()

		s.Empty(s.model.requests(), "a config that did not turn on the keypad")
		s.Zero(countOf[KeysHeard](s.reported()))
	})
}

// With the keypad off nothing reads the keys: a reader started without keypad options would
// fail and take the call down with it.
func (s *AgentSuite) TestNothingReadsTheKeysWithTheKeypadOff() {
	s.onFakeClock(func() {
		keys := s.hearsKeys(false)
		s.join(true)

		pressing(keys, stt.Participant{ID: "session-1", UserID: "sip-+15550100"}, "1#")
		time.Sleep(3 * time.Second)
		synctest.Wait()

		s.Len(keys, 2, "the keys were read")
		s.Zero(countOf[Left](s.reported()), "the agent left the call")
	})
}

func (s *AgentSuite) TestAKeyStopsTheReplyThatIsPlaying() {
	s.onFakeClock(func() {
		keys := s.hearsKeys(true)
		s.join(true)
		// A silent voice keeps the reply open until the test says some of it.
		s.voice.mu.Lock()
		s.voice.silent = true
		s.voice.mu.Unlock()
		caller := stt.Participant{ID: "session-1", UserID: "sip-+15550100"}
		s.speak(caller)
		s.says(caller, "read me the menu")
		s.eventually(func() bool { return len(s.model.requests()) == 1 }, "the caller was never answered")
		turnID := s.model.requests()[0].ID
		s.heardSomeOf(turnID)

		pressing(keys, caller, "1")
		synctest.Wait()

		s.True(s.agent.abandonedTurn(turnID), "the first key stops the reply, as the caller's voice does")
		s.Len(s.model.requests(), 1, "the entry waits for more keys")
		time.Sleep(2 * time.Second)
		s.eventually(func() bool { return len(s.model.requests()) == 2 }, "the key was never answered")
	})
}

func (s *AgentSuite) TestTheKeysOfSomebodyWhoLeftAreNotAnswered() {
	s.onFakeClock(func() {
		keys := s.hearsKeys(true)
		s.join(true)
		caller := stt.Participant{ID: "session-1", UserID: "sip-+15550100"}
		s.edge.attending <- Attendance{Participant: caller, Joined: true}

		pressing(keys, caller, "12")
		synctest.Wait()
		s.edge.attending <- Attendance{Participant: caller, Joined: false}
		synctest.Wait()
		time.Sleep(3 * time.Second)
		synctest.Wait()

		s.Empty(s.model.requests(), "nobody is there to hear the answer")
		s.Zero(countOf[KeysHeard](s.reported()))
	})
}

// A key the edge could not tie to a session in the call, as one pressed after the caller left
// is, is not answered.
func (s *AgentSuite) TestAKeyNamedOnlyByUserAfterTheCallerLeftIsNotAnswered() {
	s.onFakeClock(func() {
		keys := s.hearsKeys(true)
		s.join(true)
		caller := stt.Participant{ID: "session-1", UserID: "sip-+15550100"}
		s.edge.attending <- Attendance{Participant: caller, Joined: true}
		synctest.Wait()
		s.edge.attending <- Attendance{Participant: caller, Joined: false}
		synctest.Wait()

		pressing(keys, stt.Participant{UserID: caller.UserID}, "7#")
		time.Sleep(3 * time.Second)
		synctest.Wait()

		s.Empty(s.model.requests(), "nobody is there to hear the answer")
	})
}

// A key can come before the event that reports the person who pressed it, so a key that
// names only a user who has not joined yet is answered.
func (s *AgentSuite) TestAKeyOfSomebodyNotReportedYetIsAnswered() {
	s.onFakeClock(func() {
		keys := s.hearsKeys(true)
		s.join(true)

		pressing(keys, stt.Participant{UserID: "sip-+15550100"}, "7#")

		s.eventually(func() bool { return len(s.model.requests()) == 1 }, "the key was never answered")
	})
}

func (s *AgentSuite) TestAKeyWhileTheAgentIsQuietStopsNothing() {
	s.onFakeClock(func() {
		keys := s.hearsKeys(true)
		s.join(true)
		prefetch, cancel := context.WithCancel(s.ctx)
		defer cancel()
		s.agent.mu.Lock()
		s.agent.speculations["prefetch"] = &speculation{id: "spec-prefetch", ctx: prefetch, cancel: cancel, release: make(chan bool, 1)}
		s.agent.mu.Unlock()

		pressing(keys, stt.Participant{ID: "session-1", UserID: "sip-+15550100"}, "1")
		synctest.Wait()

		s.NoError(prefetch.Err(), "a key with no reply playing is no barge-in, so the work for the caller's next turn goes on")
	})
}

// A caller who keeps pressing the end key must not start a model request on every press:
// keys pressed while the model writes their key reply go into the next entry.
func (s *AgentSuite) TestAnEndKeyPressedAgainAndAgainStartsAHandfulOfRequests() {
	s.onFakeClock(func() {
		keys := s.hearsKeys(true)
		s.join(true)
		s.slowModel()
		caller := stt.Participant{ID: "session-1", UserID: "sip-+15550100"}

		for range 40 {
			pressing(keys, caller, "#")
			time.Sleep(100 * time.Millisecond)
		}
		time.Sleep(5 * time.Second)
		synctest.Wait()

		s.NotEmpty(s.model.requests(), "the keys were never answered")
		s.LessOrEqual(len(s.model.requests()), 5, "one request per press")
	})
}

// slowModel has each model request take a second, as a real model's does. Call it after join.
func (s *AgentSuite) slowModel() {
	s.model.mu.Lock()
	s.model.takes = time.Second
	s.model.mu.Unlock()
}

func (s *AgentSuite) TestKeysPressedWhileTheModelWritesTheirReplyAreAnsweredAfterIt() {
	s.onFakeClock(func() {
		keys := s.hearsKeys(true)
		s.join(true)
		s.slowModel()
		caller := stt.Participant{ID: "session-1", UserID: "sip-+15550100"}

		pressing(keys, caller, "1#")
		synctest.Wait()
		time.Sleep(500 * time.Millisecond)
		pressing(keys, caller, "2#")
		synctest.Wait()
		s.Len(s.model.requests(), 1, "the second entry waits for the first reply")

		time.Sleep(time.Second)
		s.eventually(func() bool { return len(s.model.requests()) == 2 }, "the second entry was never answered")
		var last string
		for _, message := range s.model.requests()[1].Input {
			if message.Role == llm.User && strings.HasPrefix(message.Content, "[pressed") {
				last = message.Content
			}
		}
		s.Equal(keysText("2"), last, "the second request answers the second entry")
	})
}

// Only the person's own key reply holds their keys: a reply to their speech does not.
func (s *AgentSuite) TestKeysWhileTheModelWritesASpokenReplyAreAnsweredAtOnce() {
	s.onFakeClock(func() {
		keys := s.hearsKeys(true)
		s.join(true)
		s.slowModel()
		caller := stt.Participant{ID: "session-1", UserID: "sip-+15550100"}
		pressing(keys, caller, "1#")
		time.Sleep(2 * time.Second)
		synctest.Wait()
		s.speak(caller)
		s.says(caller, "and the opening hours")
		s.eventually(func() bool { return len(s.model.requests()) == 2 }, "the caller was never answered")

		pressing(keys, caller, "2#")
		synctest.Wait()

		s.Len(s.model.requests(), 3, "the keys waited for the reply to the caller's speech")
	})
}
