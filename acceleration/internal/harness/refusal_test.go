package harness

import (
	"context"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/llm"
)

// A judge rules on the floor only, so no controller model is open and the conversation's model has to answer.
func (s *HarnessSuite) TestARefusalIsAskedOfTheConversationsModelWhenAJudgeRules() {
	model := newStubLLM()
	model.automatic = "```json\n{\"decision\":\"stay\"}\n```"
	h, err := New(Options{Model: s.session(model), Judge: &recordingJudge{}})
	s.Require().NoError(err)
	s.T().Cleanup(func() { _ = h.Close() })

	refuses, err := h.Refuses(s.T().Context(), "refusal-1", "Nein, danke")

	s.Require().NoError(err)
	s.True(refuses)
	s.Equal([]llm.Message{{Role: llm.User, Content: "Nein, danke"}}, model.requests()[0].Input)
}

func (s *HarnessSuite) TestARefusalCannotBeAskedWithoutAFlowController() {
	h, err := New(Options{Model: s.session(newStubLLM()), Text: true})
	s.Require().NoError(err)
	s.T().Cleanup(func() { _ = h.Close() })

	_, err = h.Refuses(s.T().Context(), "refusal-1", "Nein, danke")

	s.ErrorIs(err, errNoController)
}

// The model has sent the start of its response, and then nothing more.
func (s *HarnessSuite) TestAQuestionAboutARefusalEndsWithItsContext() {
	h, err := New(Options{Model: s.session(newStubLLM()), Judge: &recordingJudge{}})
	s.Require().NoError(err)
	s.T().Cleanup(func() { _ = h.Close() })
	ctx, cancel := context.WithTimeout(s.T().Context(), 20*time.Millisecond)
	defer cancel()
	ended := make(chan error, 1)

	go func() {
		_, err := h.Refuses(ctx, "refusal-1", "Nein, danke")
		ended <- err
	}()

	select {
	case err := <-ended:
		s.Error(err)
	case <-time.After(settleFor):
		s.Fail("the question goes on after its context has ended")
	}
}
