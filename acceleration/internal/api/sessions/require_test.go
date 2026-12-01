package sessions

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
)

type RequireSessionsSuite struct {
	suite.Suite
}

func TestRequireSessionsSuite(t *testing.T) {
	suite.Run(t, new(RequireSessionsSuite))
}

// A router that only routes models would panic on the session manager it does not have.
func (s *RequireSessionsSuite) TestARouterThatRunsNoSessionsSaysSo() {
	err := RequireSessions(nil)(s.T().Context(), nil)

	s.Equal(apierr.ErrNoSessions, err)
}

// A router that runs sessions would refuse every one of them.
func (s *RequireSessionsSuite) TestARouterThatRunsSessionsIsNotRefused() {
	s.NoError(RequireSessions(new(session.Manager))(s.T().Context(), nil))
}
