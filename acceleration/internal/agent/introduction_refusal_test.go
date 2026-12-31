package agent

import (
	"slices"
	"strings"
	"time"
)

// These tests state what a warm transfer must do with the words of the person it calls. They fail
// today: the agent drops what the person says over the introduction, so a person who refuses the call
// is still handed the caller, and a person who says why and hangs up is reported only as gone.

const answersThePerson = "I understand, I will tell the caller."

// answersWith has the model reply with the words to every request after the first.
func (s *AgentSuite) answersWith(words string) {
	s.model.mu.Lock()
	defer s.model.mu.Unlock()
	s.model.then = []string{words}
}

// modelGot reports whether a request to the model has the words.
func (s *AgentSuite) modelGot(words string) bool {
	for _, request := range s.model.requests() {
		for _, message := range request.Input {
			if strings.Contains(message.Content, words) {
				return true
			}
		}
	}
	return false
}

// answeredBeforeLeaving checks that the model answered after the words were heard, and that the agent
// had not left before that answer.
func (s *AgentSuite) answeredBeforeLeaving(words string) {
	events := s.reported()
	heard := slices.IndexFunc(events, func(event Event) bool {
		said, ok := event.(Heard)
		return ok && strings.Contains(said.Text, words)
	})
	s.Require().GreaterOrEqual(heard, 0, "the transcript lost: "+words)
	answered := slices.IndexFunc(events[heard:], func(event Event) bool {
		reply, ok := event.(Responded)
		return ok && strings.Contains(reply.Text, answersThePerson)
	})
	s.Require().GreaterOrEqual(answered, 0, "the model did not answer the person")
	left := slices.IndexFunc(events, func(event Event) bool { _, ok := event.(Left); return ok })
	if left >= 0 {
		s.Less(heard+answered, left, "the agent left before the model answered the person")
	}
}

func (s *AgentSuite) TestTheModelGetsARefusalSaidOverAnIntroductionBeforeTheAgentLeaves() {
	for _, refusal := range []string{
		"no, do not put him through, I am busy",
		"wrong person, there is no Anna here",
		"he is in a meeting, can you call back later",
		"I do not want to take this call",
	} {
		s.Run(refusal, func() {
			s.onFakeClock(func() {
				turnID := s.introduces()
				s.answersWith(answersThePerson)
				s.heardSomeOf(turnID)

				s.says(human, refusal)
				time.Sleep(3 * time.Second)
				s.finishesSaying(turnID)

				s.eventually(func() bool { return s.modelGot(refusal) }, "the model never got the refusal")
				time.Sleep(10 * time.Second)
				s.answeredBeforeLeaving(refusal)
			})
		})
	}
}

func (s *AgentSuite) TestTheModelIsToldWhatAPersonSaidBeforeTheyLeft() {
	s.onFakeClock(func() {
		turnID := s.introduces()
		s.silencesVoice(false)

		s.says(human, iAmBusy)
		time.Sleep(5 * time.Second)
		s.leavesTheOthersHeard(human)
		s.finishesSaying(turnID)

		result := s.awaitToolRan().Result
		s.True(strings.HasPrefix(result, leftText), "the model was not told that the person left: "+result)
		s.Contains(result, iAmBusy, "the model was told only that the person left")
		time.Sleep(time.Minute)
		s.False(s.left(), "the agent left the caller alone")
	})
}
