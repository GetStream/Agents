package agent

import (
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/harness"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
)

func (s *AgentSuite) TestPreEOTSpeculationStartsEarlyAndIsAdoptedOnFinalWithSameText() {
	s.speculates = true
	s.join(true)
	s.model.reply = []string{"Your order ships tomorrow."}

	participant := stt.Participant{ID: "caller", Name: "Caller"}
	s.speak(participant)

	// Soft p_eot arrives before the official end-of-turn bar: reply LLM starts early,
	// while playback stays held.
	pauseAsker{s.agent}.PreSpeculate(participant, "where is my order")
	s.eventually(func() bool { return len(s.model.requests()) == 1 },
		"pre-EOT speculation should start the reply LLM before the final arrives")
	s.Empty(s.edge.heard(), "pre-EOT reply must stay held until the final confirms")
	s.Zero(countOf[Responding](s.reported()))

	// Official final lands with the same text: the held speculation is adopted with no
	// second LLM request, and Responding/Responded keep the settled candidate's turn ID.
	s.says(participant, "where is my order")
	s.eventually(func() bool { return countOf[Responded](s.reported()) == 1 },
		"the adopted pre-EOT reply never finished")
	s.Len(s.model.requests(), 1, "adopting a matching pre-EOT speculation must not start a second LLM request")
	// Responded is reported by the reply goroutine; the audio reaches the edge from the TTS goroutine,
	// so it may land a moment later.
	s.eventually(func() bool { return len(s.edge.heard()) > 0 }, "the adopted reply must be spoken")
	responding, ok := firstOf[Responding](s.reported())
	s.Require().True(ok)
	responded, ok := firstOf[Responded](s.reported())
	s.Require().True(ok)
	s.Equal(responding.TurnID, responded.TurnID, "adopted reply must keep the settled candidate turn ID end-to-end")
	s.Contains(responding.TurnID, "turn-", "adopted reply must use the candidate's turn ID rather than the pre-EOT UUID")
}

func (s *AgentSuite) TestPreEOTSpeculationIsCancelledWhenFinalSkipsSpeculate() {
	s.speculates = true
	s.join(true)

	participant := stt.Participant{ID: "caller", Name: "Caller"}
	s.speak(participant)

	pauseAsker{s.agent}.PreSpeculate(participant, "where is my order")
	s.eventually(func() bool { return len(s.model.requests()) == 1 },
		"pre-EOT speculation should start the reply LLM")

	// A final turn that returns early from speculate (e.g. unfinished) must cancel the
	// pending pre-EOT speculation rather than leaving it orphaned.
	s.agent.speculate(s.agent.harness, candidate{
		ID:          "turn-skip",
		Participant: participant,
		Text:        "where is my order",
		Unfinished:  true,
	}, false, false, noOpinion)

	s.agent.mu.Lock()
	remaining := len(s.agent.speculations)
	s.agent.mu.Unlock()
	s.Zero(remaining, "early return from speculate must cancel the participant's pre-EOT speculation")

	edge := s.edge
	s.Never(func() bool { return len(edge.heard()) > 0 }, 150*time.Millisecond, 10*time.Millisecond,
		"a cancelled pre-EOT speculation must never be spoken")
}

func (s *AgentSuite) TestPreEOTSpeculationCancelsWhenCallerResumes() {
	s.speculates = true
	s.join(true)

	participant := stt.Participant{ID: "caller", Name: "Caller"}
	s.speak(participant)

	pauseAsker{s.agent}.PreSpeculate(participant, "where is my")
	s.eventually(func() bool { return len(s.model.requests()) == 1 },
		"pre-EOT speculation should start the reply LLM")

	pauseAsker{s.agent}.CancelPreSpeculate(participant)
	s.agent.mu.Lock()
	remaining := len(s.agent.speculations)
	s.agent.mu.Unlock()
	s.Zero(remaining, "cancelling pre-EOT speculation must remove it from the pending map")

	edge := s.edge
	s.Never(func() bool { return len(edge.heard()) > 0 }, 150*time.Millisecond, 10*time.Millisecond,
		"a cancelled pre-EOT speculation must never be spoken")
	s.Empty(harness.WithoutNotes(s.agent.History()))
	s.Zero(countOf[Responding](s.reported()))
}

func (s *AgentSuite) TestPreEOTSpeculationIsDroppedWhenFinalTextDiffers() {
	s.speculates = true
	s.join(true)
	s.model.reply = []string{"Let me check Tuesday's order."}

	participant := stt.Participant{ID: "caller", Name: "Caller"}
	s.speak(participant)

	pauseAsker{s.agent}.PreSpeculate(participant, "where is my")
	s.eventually(func() bool { return len(s.model.requests()) == 1 },
		"pre-EOT speculation should start the reply LLM")

	// Caller's final transcript differs from the pre-EOT text: the stale speculation is
	// dropped and the final text is answered once.
	s.says(participant, "where is my order from Tuesday")
	s.eventually(func() bool { return countOf[Responded](s.reported()) == 1 },
		"the reply to the final text never finished")
	s.Len(s.model.requests(), 2, "a changed final text must drop the pre-EOT speculation and ask fresh")
	s.Equal(1, countOf[Responded](s.reported()), "must not double-reply")
}
