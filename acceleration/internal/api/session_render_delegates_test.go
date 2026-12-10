package api

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

type SessionRenderDelegatesSuite struct {
	suite.Suite
}

func TestSessionRenderDelegatesSuite(t *testing.T) {
	suite.Run(t, new(SessionRenderDelegatesSuite))
}

// A delegate that dropped the overwrites would show an ended session as if it had run on its config's own models.
func (s *SessionRenderDelegatesSuite) TestAnEndedSessionReadsBackItsModelOverwrites() {
	var rendered Session
	mergeStored(&rendered, &store.AgentSession{ModelOverwrites: store.ModelOverwrites{
		LLM: "noted/noted-model", Thinking: "high", Temperature: new(0.2), MaxOutputTokens: new(64),
	}})

	s.Equal(&ModelOverwrites{
		Llm: new("noted/noted-model"), Thinking: new(ModelOverwritesThinking("high")),
		Temperature: new(0.2), MaxOutputTokens: new(64),
	}, rendered.ModelOverwrites)
}
