package agent

import (
	"fmt"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/llm"
)

// slowLine is how long the model needs for an update in these tests: longer than composeTimeout, and shorter than
// updateTimeout.
const slowLine = 8 * time.Second

// waitsForASlowUpdate has alice wait for a parcel for work, and returns when the model has worked on the first update
// for the given time. The model needs slowLine for that update and no time for the next lines.
func (s *AgentSuite) waitsForASlowUpdate(work, written time.Duration) time.Time {
	start := time.Now()
	s.waitsForTheParcel([]string{willLook}, work, slowLine, 0)
	s.waitsForAnUpdateRequest()
	time.Sleep(written)
	return start
}

func (s *AgentSuite) waitsForAnUpdateRequest() {
	s.Require().Eventually(func() bool { return len(s.model.composeRequests()) == 1 }, 20*time.Second, 10*time.Millisecond,
		"no update was asked for")
}

func (s *AgentSuite) TestACallerHearsBothUpdatesFromAModelThatNeedsFiveSecondsForEach() {
	s.onFakeClock(func() {
		start := time.Now()
		s.waitsForTheParcel([]string{willLook}, time.Minute, 5*time.Second)

		time.Sleep(14900 * time.Millisecond)
		s.Equal([]string{willLook}, s.heard())
		time.Sleep(700 * time.Millisecond)
		s.Equal([]string{willLook, "Still looking."}, s.heard())

		time.Sleep(43 * time.Second)
		s.Equal([]string{willLook, "Still looking.", "Looking further."}, s.heard())
		s.Len(s.askedAfter(start), 2)
	})
}

func (s *AgentSuite) TestOnlyAnUpdateMayTakeLongerThanThreeSeconds() {
	for name, purpose := range map[string]string{
		"a hold line": holdPurpose, "a check-in": idlePurpose, "a question again": answerPurpose,
		"a greeting": fmt.Sprintf(greetPurpose, "Welcome."), "a tool's status": fmt.Sprintf(statusPurpose, "at the depot"),
	} {
		s.Run(name, func() {
			s.onFakeClock(func() {
				s.join(true)
				s.model.composes, s.model.composeTakes = []string{"Too late."}, []time.Duration{composeTimeout + time.Second}

				s.agent.checkIn(alice, purpose)

				time.Sleep(composeTimeout - time.Millisecond)
				s.True(s.agent.Busy())
				time.Sleep(2 * time.Millisecond)
				s.False(s.agent.Busy())
				time.Sleep(2 * time.Second)
				s.Empty(s.heard())
			})
		})
	}
}

func (s *AgentSuite) TestACallerWhoSpeaksIsAnsweredAtOnceAndNeverHearsTheSlowUpdate() {
	s.onFakeClock(func() {
		s.waitsForASlowUpdate(time.Minute, 4*time.Second)
		s.model.mu.Lock()
		s.model.then = []string{"Yes, I am here."}
		s.model.mu.Unlock()
		spoke := time.Now()

		s.says(alice, "hello? are you there?")
		s.eventually(func() bool { return s.spokenText("Yes, I am here.") }, "the caller was not answered")

		s.Less(time.Since(spoke), time.Second)
		time.Sleep(slowLine)
		s.False(s.spokenText("Still looking."))
	})
}

// cutLines returns how many requests for a line ended before the model answered.
func (s *AgentSuite) cutLines() int {
	s.model.mu.Lock()
	defer s.model.mu.Unlock()
	return s.model.composeCut
}

// ringsForASlowModel has Sales ring while the model needs slowLine for an update.
func (s *AgentSuite) ringsForASlowModel() {
	s.ringsWarm(warmTransfer)
	s.model.mu.Lock()
	defer s.model.mu.Unlock()
	s.model.composes, s.model.composeTakes = []string{"Still calling them."}, []time.Duration{slowLine}
}

func (s *AgentSuite) TestAPersonWhoAnswersDuringASlowUpdateIsIntroducedAtOnce() {
	s.onFakeClock(func() {
		s.ringsForASlowModel()
		time.Sleep(14 * time.Second)
		s.Require().Len(s.model.composeRequests(), 1)
		joined := time.Now()

		s.finishesSaying(s.joinsAndIsIntroduced())
		s.eventually(s.left, "the agent stayed")

		s.Less(time.Since(joined), 4*time.Second)
		s.False(s.spokenText("Still calling them."))
	})
}

func (s *AgentSuite) TestALeavingAgentWaitsForAnUpdateForThreeSecondsOnly() {
	for written, wait := range map[time.Duration]time.Duration{time.Second: 2 * time.Second, 4 * time.Second: 0} {
		s.Run("asked for "+written.String()+" ago", func() {
			s.onFakeClock(func() {
				s.ringsForASlowModel()
				s.waitsForAnUpdateRequest()
				time.Sleep(written)
				finishing := time.Now()

				s.Require().NoError(s.agent.Finish(s.ctx))

				s.InDelta(wait.Seconds(), time.Since(finishing).Seconds(), 0.1)
				time.Sleep(slowLine - written)
				s.Equal([]string{"One moment."}, s.heard(), "a line was said after Finish returned")
			})
		})
	}
}

// tracksTwoParcels has alice wait for a lookup that lasts first. The model takes reply to start a second lookup, and
// takes gives the time it needs for each line.
func (s *AgentSuite) tracksTwoParcels(first, reply time.Duration, takes ...time.Duration) time.Time {
	start := time.Now()
	s.tracksParcels([]string{willLook}, 0, takes...)
	s.model.calls = []llm.ToolCall{slowParcel}
	s.agent.options.ToolRunner = callsLast(map[string]time.Duration{slowParcel.ID: first, nextParcel: time.Minute})
	s.asksForTheParcel()
	time.Sleep(5 * time.Second)
	s.tracksAnotherParcel()
	s.model.mu.Lock()
	defer s.model.mu.Unlock()
	s.model.takes = reply
	return start
}

func (s *AgentSuite) TestAHoldLineForNewWorkReplacesASlowUpdate() {
	s.onFakeClock(func() {
		start := s.tracksTwoParcels(12*time.Second, 1500*time.Millisecond, slowLine, 2*time.Second, 0)

		time.Sleep(9 * time.Second)

		s.Equal([]int{10, 13}, s.askedAfter(start))
		s.Equal(1, s.cutLines(), "the agent asks for two lines at once")
		s.True(s.agent.floor().Composing, "the end of the update hides that the hold line is being written")
		time.Sleep(2 * time.Second)
		s.Equal([]string{willLook, "Looking further."}, s.heard())
		time.Sleep(20 * time.Second)
		s.askedAbout(start, 10, 13, 30)
	})
}

func (s *AgentSuite) TestAHoldLineThatAFreshUpdateKeepsOutLeavesTheNextWorkItsUpdates() {
	s.onFakeClock(func() {
		// No tick falls between the two lookups, so the agent sees one long piece of work.
		start := s.tracksTwoParcels(11200*time.Millisecond, 0, slowLine, 0)

		time.Sleep(12 * time.Second)

		s.Equal([]int{10, 15}, s.askedAfter(start))
		s.Equal([]string{willLook, "Looking further."}, s.heard())
	})
}

func (s *AgentSuite) TestAHoldLineDoesNotCutAnUpdateTheModelWritesInTime() {
	s.onFakeClock(func() {
		s.tracksTwoParcels(11200*time.Millisecond, 0, 2*time.Second)

		time.Sleep(8 * time.Second)

		s.Equal([]string{willLook, "Still looking."}, s.heard())
	})
}

func (s *AgentSuite) TestWhatAToolSaysDoesNotWaitForASlowUpdate() {
	for name, verbatim := range map[string]bool{"a status": false, "words to say as written": true} {
		s.Run(name, func() {
			s.onFakeClock(func() {
				start := s.waitsForASlowUpdate(time.Minute, 4*time.Second)
				// The model writes this for the status. The words of the tool are the same.
				const depot = "Looking further."

				s.agent.ToolUpdate("call-1", depot, verbatim, nil)

				time.Sleep(presenceTick + 50*time.Millisecond)
				s.Equal([]string{willLook, depot}, s.heard())
				s.Equal(1, s.cutLines(), "the model still writes the update")
				time.Sleep(9 * time.Second)
				s.Equal([]string{willLook, depot}, s.heard())
				time.Sleep(2 * time.Second)
				asked := s.askedAfter(start)
				s.InDelta(24, asked[len(asked)-1], 1, "the next update is not ten seconds after the tool's words")
			})
		})
	}
}

func (s *AgentSuite) TestASlowUpdateWrittenAfterTheAgentSpokeIsNotOneOfTheTwo() {
	s.onFakeClock(func() {
		start := s.waitsForASlowUpdate(2*time.Minute, time.Second)

		s.Require().NoError(s.agent.Say(s.ctx, "The depot is open."))
		time.Sleep(100 * time.Second)

		s.Equal([]string{willLook, "The depot is open.", "Looking further.", "Nearly there."}, s.heard())
		s.askedAbout(start, 10, 21, 36)
	})
}

func (s *AgentSuite) TestANewSettingDoesNotWaitForASlowUpdateAndGivesItBack() {
	s.onFakeClock(func() {
		s.join(true)
		s.model.composes, s.model.composeTakes = []string{"Still looking.", "Looking further."}, []time.Duration{slowLine, 0}
		s.agent.mu.Lock()
		s.agent.toolsRunning = map[string]string{"call-1": slowParcel.Name}
		s.agent.mu.Unlock()
		s.Require().NoError(s.agent.Say(s.ctx, willLook))
		s.waitsForAnUpdateRequest()
		time.Sleep(4 * time.Second)
		changing := time.Now()

		s.Require().NoError(s.agent.quiesce(s.ctx, false))

		s.Zero(time.Since(changing))
		time.Sleep(3 * time.Second)
		s.agent.endSwitching()
		time.Sleep(6 * time.Second)
		s.Equal([]string{willLook, "Looking further."}, s.heard())
	})
}
