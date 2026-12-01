package controller

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/sessions/payload"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
)

type RenderSuite struct {
	suite.Suite
}

func TestRenderSuite(t *testing.T) {
	suite.Run(t, new(RenderSuite))
}

// A state mapped to the wrong side would tell a caller that a session still running has ended, or the other way round.
func (s *RenderSuite) TestSessionStateOfMapsLifecycleStatesToWireEnum() {
	s.Equal(payload.SessionState("live"), SessionStateOf(session.Starting))
	s.Equal(payload.SessionState("live"), SessionStateOf(session.Live))
	s.Equal(payload.SessionState("live"), SessionStateOf(session.Retiring))
	s.Equal(payload.SessionState("live"), SessionStateOf(session.Closing))
	s.Equal(payload.SessionState("ended"), SessionStateOf(session.Ended))
}

// Reading the team from the spec's own field would report a team that the session's usage is not counted under.
func (s *RenderSuite) TestASessionReportsTheTeamItsUsageIsCountedUnder() {
	var rendered payload.Session
	Describe(&rendered, session.Spec{Team: "sales", Attribution: routing.Attribution{UsageCategories: []string{"team:finance"}}})
	s.Equal(new("finance"), rendered.Team, "the token's team, which the session is counted under")

	none := payload.Session{}
	Describe(&none, session.Spec{})
	s.Nil(none.Team, "a session counted under no team reports none")
}
