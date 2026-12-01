package session

import (
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/agent"
)

// leaves closes created and counts each Left its watcher was sent: before the close, and from
// it. Closing waits for every agent's events to reach the watchers before it lets them go, so
// a Left still on its way when the close began is counted too.
func (s *SessionSuite) leaves(created *Session, events <-chan Event) (before, closing int) {
	closed := time.Now()
	s.Require().NoError(created.Close())
	for event := range events {
		left, ok := event.(agent.Left)
		switch {
		case !ok:
		case left.At.Before(closed):
			before++
		default:
			closing++
		}
	}
	return before, closing
}

// toldLeft waits for a watcher to be sent a Left from an agent that left at or after since.
func (s *SessionSuite) toldLeft(events <-chan Event, since time.Time) {
	deadline := time.After(settleFor)
	for {
		select {
		case event, open := <-events:
			s.Require().True(open, "the watcher was let go before it was told the agent left")
			if left, ok := event.(agent.Left); ok && !left.At.Before(since) {
				return
			}
		case <-deadline:
			s.FailNow("the watcher was never told the agent left")
		}
	}
}

func (s *SessionSuite) TestStartingVoiceDoesNotTellAWatcherTheAgentLeft() {
	// Catches the agent that held the conversation in writing, closed once voice started,
	// reaching a watcher as the agent leaving: every client reads that as the conversation
	// over, though it carries on on the call.
	s.manages()
	created := s.writes(Spec{})
	events := s.watches(created)

	s.Require().NoError(created.StartVoice(s.ctx, Call{}))

	before, _ := s.leaves(created, events)
	s.Zero(before, "a watcher was told the agent left when voice started")
}

func (s *SessionSuite) TestStoppingVoiceDoesNotTellAWatcherTheAgentLeft() {
	// Catches the agent that was on the call, closed once voice stopped, reaching a watcher as
	// the agent leaving, though the conversation carries on in writing.
	s.manages()
	created := s.joins(Spec{})
	events := s.watches(created)

	s.Require().NoError(created.StopVoice(s.ctx))

	before, _ := s.leaves(created, events)
	s.Zero(before, "a watcher was told the agent left when voice stopped")
}

func (s *SessionSuite) TestAVoiceStartTheCallRefusesDoesNotTellAWatcherTheAgentLeft() {
	// Catches the agent built for a call that would not have it, closed again, reaching a
	// watcher as the agent leaving, though the conversation carries on in writing as before.
	s.manages()
	created := s.writes(Spec{})
	events := s.watches(created)
	s.opens = refusedEdge{newQuietEdge()}

	s.Require().Error(created.StartVoice(s.ctx, Call{}))

	s.Equal(Live, created.State())
	before, _ := s.leaves(created, events)
	s.Zero(before, "a watcher was told the agent left when the call refused it")
}

func (s *SessionSuite) TestAWatcherIsToldTheAgentLeftWhenTheSessionClosesAfterVoiceStarted() {
	// Catches a session that ends on the agent voice started on with no Left sent: every Left
	// dropped, or the one of an agent taken for one voice moved off.
	s.manages()
	created := s.writes(Spec{})
	events := s.watches(created)
	s.Require().NoError(created.StartVoice(s.ctx, Call{}))

	_, closing := s.leaves(created, events)
	s.Equal(1, closing, "a watcher was not told the agent left when the session closed")
}

func (s *SessionSuite) TestAWatcherIsToldTheAgentLeftWhenItLeavesTheCallByItselfAfterVoiceStartedAgain() {
	// Catches the agent the session is on leaving by itself with no Left sent, once voice
	// stopped and started again: every Left dropped, or every one after the session moved.
	speech := s.dropsOut()
	s.manages()
	created := s.joins(Spec{STSTarget: "en-low-latency"})
	events := s.watches(created)
	s.Require().NoError(created.StopVoice(s.ctx))
	s.Require().NoError(created.StartVoice(s.ctx, Call{}))

	failed := time.Now()
	speech.fail()

	s.toldLeft(events, failed)
}
