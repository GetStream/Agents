package api

import (
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reqctx"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/sessions/controller"
	"github.com/GetStream/Vision-Agents/acceleration/internal/auth"
	"github.com/GetStream/Vision-Agents/acceleration/internal/harness"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

func testSessionSpec(request CreateSessionRequest, customerID string, config *store.AgentConfig) session.Spec {
	return controller.BuildSessionSpec(request, reqctx.Identity{AppID: customerID, Kind: auth.KindServer, ServerSide: true}, config)
}

type SessionSpecDelegatesSuite struct {
	suite.Suite
}

func TestSessionSpecDelegatesSuite(t *testing.T) {
	suite.Run(t, new(SessionSpecDelegatesSuite))
}

// A delegate that dropped the config would open the session under a fresh agent id, not the config's.
func (s *SessionSpecDelegatesSuite) TestANewSessionTakesTheAgentIDOfItsConfig() {
	spec := testSessionSpec(CreateSessionRequest{}, "acme", &store.AgentConfig{Identity: s.identity()})

	s.Equal("support", spec.AgentID)
	s.Equal("Support", spec.AgentIDName)
	s.Equal("support-bot", spec.UserID)
}

// A delegate that dropped the tool, or the overwrites, would run the session without what its caller declared.
func (s *SessionSpecDelegatesSuite) TestANewSessionTakesTheToolsAndModelsOfItsRequest() {
	spec := testSessionSpec(CreateSessionRequest{
		Tools:           &[]SessionTool{{Name: "lookup", TimeoutMs: new(5000)}},
		ModelOverwrites: &ModelOverwrites{Llm: new("noted/noted-model")},
	}, "acme", nil)

	s.Equal([]harness.Tool{{Name: "lookup", Timeout: 5 * time.Second}}, spec.Tools)
	s.Equal(store.ModelOverwrites{LLM: "noted/noted-model"}, spec.ModelOverwrites)
}

// A delegate that dropped the identity, or the overwrites, would run the fork as the default user on its config's models.
func (s *SessionSpecDelegatesSuite) TestAForkTakesTheUserOfItsConfigAndTheModelsOfItsRequest() {
	parent := session.Found{Stored: &store.AgentSession{ID: "parent"}}

	fork, err := forkSpec(parent, ForkSessionRequest{ModelOverwrites: &ModelOverwrites{Llm: new("noted/noted-model")}},
		nil, &store.AgentConfig{Identity: s.identity()}, false)

	s.Require().NoError(err)
	s.Equal("support-bot", fork.UserID)
	s.Equal("Support", fork.UserName)
	s.Equal(store.ModelOverwrites{LLM: "noted/noted-model"}, fork.ModelOverwrites)
}

// A delegate that called controller.SpecOf's identifyAs instead would give a carried on session the agent id of another conversation.
func (s *SessionSpecDelegatesSuite) TestActingAsTheConfigsUserGivesNoAgentID() {
	var spec session.Spec
	actAs(&spec, s.identity())

	s.Equal(session.Spec{UserID: "support-bot", UserName: "Support"}, spec)
}

func (s *SessionSpecDelegatesSuite) identity() store.AgentIdentity {
	return store.AgentIdentity{AgentID: "support", UserID: "support-bot", UserName: "Support"}
}
