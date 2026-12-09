//go:build integration

package gnani

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/llm"
	"github.com/GetStream/Vision-Agents/acceleration/internal/llm/llmsuite"
)

type GnaniIntegrationSuite struct {
	llmsuite.Suite
}

func TestGnaniIntegrationSuite(t *testing.T) {
	suite.Run(t, &GnaniIntegrationSuite{Suite: llmsuite.Suite{
		New: func() llm.LLM {
			provider, err := New(Options{})
			require.NoError(t, err)
			return provider
		},
		Requires: []string{apiKeyEnvVar},
	}})
}

func (s *GnaniIntegrationSuite) TestThinkingStreamsBeforeTheAnswerOnlyWhenRequested() {
	params := llm.ResponseParams{
		Input:           []llm.Message{{Role: llm.User, Content: "What is 12 times 7? Reply with only the number."}},
		MaxOutputTokens: 1024,
	}
	fast, events := s.Ask(params)
	s.Equal("84", strings.TrimSpace(fast.OutputText))
	for _, event := range events {
		_, thinking := event.(llm.ReasoningTextDelta)
		s.False(thinking)
	}
	params.Reasoning.Effort = "high"
	reasoned, events := s.Ask(params)
	s.Equal("84", strings.TrimSpace(reasoned.OutputText))
	s.Greater(reasoned.Usage.OutputTokens, fast.Usage.OutputTokens, "Evon bills thinking as output")
	var thought, answered bool
	for _, event := range events {
		switch delta := event.(type) {
		case llm.ReasoningTextDelta:
			s.False(answered)
			thought = thought || delta.Delta != ""
		case llm.OutputTextDelta:
			answered = true
		}
	}
	s.True(thought)
}
