package harness

import (
	"context"
	"log/slog"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/llm"
	"github.com/GetStream/Vision-Agents/acceleration/internal/llmrouter"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
)

const (
	refusalID = "refusal-1"
	noThanks  = "Nein, danke"
)

// A judge rules on the floor only, so no controller model is open and the conversation's model has to answer.
func (s *HarnessSuite) TestARefusalIsAskedOfTheConversationsModelWhenAJudgeRules() {
	model := newStubLLM()
	model.automatic = "```json\n{\"decision\":\"stay\"}\n```"
	h, err := New(Options{Model: s.session(model), Judge: &recordingJudge{}})
	s.Require().NoError(err)
	s.T().Cleanup(func() { _ = h.Close() })

	refuses, err := h.Refuses(s.T().Context(), refusalID, noThanks)

	s.Require().NoError(err)
	s.True(refuses)
	s.Equal([]llm.Message{{Role: llm.User, Content: noThanks}}, model.requests()[0].Input)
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
		_, err := h.Refuses(ctx, refusalID, noThanks)
		ended <- err
	}()

	select {
	case err := <-ended:
		s.Error(err)
	case <-time.After(settleFor):
		s.Fail("the question goes on after its context has ended")
	}
}

// The first model says nothing, and the caller must not be left with a person who refused because of it.
func (s *HarnessSuite) TestAStalledModelDoesNotHideARefusal() {
	synctest.Test(s.T(), func(t *testing.T) {
		stalled, second := newStubLLM(), newStubLLM()
		second.automatic = `{"decision":"stay"}`
		config := stubConfig()
		backup := config.Providers[0]
		backup.Provider = "backup"
		config.Providers = append(config.Providers, backup)
		config.Aliases["llm-flow"] = routing.Alias{Prefer: "stub/stub-model", Only: []string{"stub/stub-model", "backup/stub-model"}}
		registry := llmrouter.NewRegistry()
		registry.Register("stub", func(routing.Spec) (llmrouter.Provider, error) { return stalled, nil })
		registry.Register("backup", func(routing.Spec) (llmrouter.Provider, error) { return second, nil })
		router, err := llmrouter.New(llmrouter.Options{
			Config: config, Registry: registry, Logger: slog.New(slog.DiscardHandler), FlowHedge: 400 * time.Millisecond,
		})
		require.NoError(t, err)
		defer router.Close()
		controller, err := router.Start(t.Context(), llmrouter.Request{CustomerID: "acme", Target: "llm-flow"})
		require.NoError(t, err)
		h, err := New(Options{Model: controller, Controller: controller})
		require.NoError(t, err)
		defer func() { require.NoError(t, h.Close()) }()
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		asked := time.Now()

		refuses, err := h.Refuses(ctx, refusalID, noThanks)

		require.NoError(t, err)
		require.True(t, refuses)
		require.Equal(t, 400*time.Millisecond, time.Since(asked))
		synctest.Wait()
		require.True(t, stalled.scripts[refusalID].Abandoned(), "the stalled model still works on the question")
	})
}
