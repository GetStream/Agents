package agent

import (
	"errors"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/harness"
)

// tooSlow is longer than the agent waits for a line.
const tooSlow = composeTimeout + time.Second

// waitsForTheParcel has alice ask for a parcel that takes work to find. The agent answers with said, and the
// model then takes each of takes in turn to write a line.
func (s *AgentSuite) waitsForTheParcel(said []string, work time.Duration, takes ...time.Duration) {
	s.ownsTools("")
	s.tools.Tools = append(s.tools.Tools, harness.Tool{Name: slowParcel.Name, Description: "track a parcel"})
	s.join(true)
	s.agent.options.ToolRunner = quickAndSlow("", parcelInUtrecht, work)
	s.model.reply, s.model.then = said, []string{"It is in Utrecht."}
	s.model.composes = []string{"Still looking.", "Looking further.", "Nearly there.", "One more depot.", "Last depot."}
	s.model.composeTakes = takes
	s.asksFor(slowParcel.Name, slowParcel.Arguments)
	s.speak(alice)
	s.says(alice, "where is my parcel")
}

// askedAfter returns how long after start the model was asked for each line, to the second.
func (s *AgentSuite) askedAfter(start time.Time) []int {
	s.model.mu.Lock()
	defer s.model.mu.Unlock()
	var seconds []int
	for _, at := range s.model.composedAt {
		seconds = append(seconds, int(at.Sub(start)/time.Second))
	}
	return seconds
}

func (s *AgentSuite) TestACallerHearsAnUpdateOnceTheModelStopsBeingTooSlow() {
	s.onFakeClock(func() {
		start := time.Now()
		s.waitsForTheParcel([]string{"One second."}, time.Minute, tooSlow, tooSlow, 0)

		time.Sleep(59 * time.Second)

		s.Equal([]string{"One second.", "Nearly there.", "One more depot."}, s.heard())
		s.Equal([]int{10, 15, 20, 35}, s.askedAfter(start))
	})
}

func (s *AgentSuite) TestAnUpdateTheModelIsTooSlowForLeavesTheCallerBothUpdates() {
	s.onFakeClock(func() {
		start := time.Now()
		s.waitsForTheParcel([]string{"One second."}, time.Minute, tooSlow, 0)

		time.Sleep(59 * time.Second)

		s.Equal([]string{"One second.", "Looking further.", "Nearly there."}, s.heard())
		s.Equal([]int{10, 15, 30}, s.askedAfter(start))
	})
}

func (s *AgentSuite) TestAModelThatIsAlwaysTooSlowIsAskedForAnUpdateEveryFiveSeconds() {
	s.onFakeClock(func() {
		start := time.Now()
		s.waitsForTheParcel([]string{"One second."}, arrivalTimeout, tooSlow)

		time.Sleep(arrivalTimeout)

		s.Equal([]int{10, 15, 20, 25, 30, 35, 40}, s.askedAfter(start))
	})
}

func (s *AgentSuite) TestAModelThatFailsAtOnceIsNotAskedAgainAtOnce() {
	s.onFakeClock(func() {
		start := time.Now()
		s.waitsForTheParcel([]string{"One second."}, time.Minute)
		s.model.mu.Lock()
		s.model.composeFails = errors.New("down")
		s.model.mu.Unlock()

		time.Sleep(29 * time.Second)

		s.Equal([]int{10, 15, 20, 25}, s.askedAfter(start))
	})
}

func (s *AgentSuite) TestAnUpdateTheModelLeavesEmptyIsAskedForAgain() {
	s.onFakeClock(func() {
		s.waitsForTheParcel([]string{"One second."}, time.Minute)
		s.model.mu.Lock()
		s.model.composes = []string{"", "", "Still looking."}
		s.model.mu.Unlock()

		time.Sleep(29 * time.Second)

		s.Equal([]string{"One second.", "Still looking."}, s.heard())
	})
}

func (s *AgentSuite) TestAModelThatWritesInTimeIsAskedForTwoUpdatesOnly() {
	s.onFakeClock(func() {
		start := time.Now()
		s.waitsForTheParcel([]string{"One second."}, 2*time.Minute, time.Second)

		time.Sleep(119 * time.Second)

		s.Equal([]string{"One second.", "Still looking.", "Looking further."}, s.heard())
		s.Equal([]int{10, 26}, s.askedAfter(start))
	})
}

func (s *AgentSuite) TestAHoldLineTheModelIsTooSlowForDoesNotDelayTheFirstUpdate() {
	s.onFakeClock(func() {
		start := time.Now()
		s.waitsForTheParcel([]string{}, time.Minute, tooSlow, 0)

		time.Sleep(20 * time.Second)

		s.Equal([]int{0, 10}, s.askedAfter(start))
		s.Equal([]string{"Looking further."}, s.heard())
	})
}

func (s *AgentSuite) TestAnUpdateWrittenAfterTheAgentSpokeCountsAsOneOfTheTwo() {
	s.onFakeClock(func() {
		start := time.Now()
		s.waitsForTheParcel([]string{"One second."}, 2*time.Minute, 2*time.Second, 0)
		time.Sleep(11 * time.Second)
		s.Require().Equal([]int{10}, s.askedAfter(start))

		s.Require().NoError(s.agent.Say(s.ctx, "The depot is open."))
		time.Sleep(100 * time.Second)

		s.Equal([]string{"One second.", "The depot is open.", "Looking further."}, s.heard())
		s.Equal([]int{10, 26}, s.askedAfter(start))
	})
}

func (s *AgentSuite) TestAnAgentThatClosesWhileAnUpdateIsWrittenAsksForNoOther() {
	s.onFakeClock(func() {
		start := time.Now()
		s.waitsForTheParcel([]string{"One second."}, time.Minute, tooSlow)
		time.Sleep(11 * time.Second)
		s.Require().Equal([]int{10}, s.askedAfter(start))

		s.Require().NoError(s.agent.Close())
		time.Sleep(time.Minute)

		s.Equal([]int{10}, s.askedAfter(start))
	})
}
