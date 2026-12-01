package api

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

type SessionRenderDelegatesSuite struct {
	suite.Suite
}

func TestSessionRenderDelegatesSuite(t *testing.T) {
	suite.Run(t, new(SessionRenderDelegatesSuite))
}

// A delegate that ignored the state would show every session as live, or every session as ended.
func (s *SessionRenderDelegatesSuite) TestARunningAndAnEndedSessionReadDifferentStates() {
	s.Equal(SessionState("live"), sessionStateOf(session.Live))
	s.Equal(SessionState("ended"), sessionStateOf(session.Ended))
}

// A delegate that wrote to another session, or that dropped the spec, would return a session without its labels.
func (s *SessionRenderDelegatesSuite) TestALiveSessionReadsBackItsLabels() {
	var rendered Session
	describe(&rendered, session.Spec{Title: "Refund", ModelOverwrites: store.ModelOverwrites{LLM: "noted/noted-model"}})

	s.Equal(new("Refund"), rendered.Title)
	s.Equal(&ModelOverwrites{Llm: new("noted/noted-model")}, rendered.ModelOverwrites)
}

// A delegate that dropped the overwrites would show an ended session as if it had run on its config's own models.
func (s *SessionRenderDelegatesSuite) TestAnEndedSessionReadsBackItsModelOverwrites() {
	var rendered Session
	mergeStored(&rendered, &store.AgentSession{ModelOverwrites: store.ModelOverwrites{
		LLM: "noted/noted-model", Thinking: "high", MaxOutputTokens: new(64),
	}})

	s.Equal(&ModelOverwrites{
		Llm: new("noted/noted-model"), Thinking: new(ModelOverwritesThinking("high")), MaxOutputTokens: new(64),
	}, rendered.ModelOverwrites)
}
