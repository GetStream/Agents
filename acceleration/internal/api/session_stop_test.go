//go:build integration

package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// SessionStopSuite covers stopping a session whose row says it runs while no router holds it:
// the row of a session whose router went away before it could record the end.
type SessionStopSuite struct {
	RouterSuite
}

func TestSessionStopSuite(t *testing.T) {
	runSuite(t, new(SessionStopSuite))
}

func (s *SessionStopSuite) SetupTest() {
	s.useApp(s.data.createApp())
}

// stateOf is what the list says of the session id, and whether it lists it at all.
func (s *SessionStopSuite) stateOf(id string) (SessionState, bool) {
	for _, listed := range s.serverClient.querySessions(SessionQuery{}).Items {
		if listed.Id == id {
			return listed.State, true
		}
	}
	return "", false
}

func (s *SessionStopSuite) TestASessionNoRouterHoldsIsListedAndReadAsLiveUntilStopped() {
	orphan := s.data.storedSession()

	listed, ok := s.stateOf(orphan)
	s.Require().True(ok, "the session is listed")
	s.Equal(Live, listed)
	s.Equal(Live, s.serverClient.getSession(orphan).State)
}

func (s *SessionStopSuite) TestStoppingASessionNoRouterHoldsEndsIt() {
	orphan := s.data.storedSession()

	s.Require().Equal(http.StatusNoContent,
		s.serverClient.do(http.MethodPost, "/v1/agents/sessions/"+orphan+"/stop", nil, nil))

	read := s.serverClient.getSession(orphan)
	s.Equal(Ended, read.State)
	s.Require().NotNil(read.EndReason)
	s.Equal(SessionEndReason("closed"), *read.EndReason)
	listed, ok := s.stateOf(orphan)
	s.Require().True(ok, "the session is still listed")
	s.Equal(Ended, listed)
	row, err := s.store.Sessions.Get(context.Background(), s.customerID(), orphan)
	s.Require().NoError(err)
	s.Equal(store.SessionClosed, row.State)
	s.NotNil(row.ClosedAt)
}

func (s *SessionStopSuite) TestASessionNoRouterHoldsIsNotStoppableTwice() {
	orphan := s.data.storedSession()
	s.serverClient.stopSession(orphan)

	s.Equal(http.StatusNotFound,
		s.serverClient.do(http.MethodPost, "/v1/agents/sessions/"+orphan+"/stop", nil, nil),
		"a session that ended is over rather than stoppable twice")
}

func (s *SessionStopSuite) TestAStoppedSessionNoRouterHeldCanBeDeleted() {
	orphan := s.data.storedSession()
	s.serverClient.stopSession(orphan)

	s.serverClient.deleteSession(orphan)

	s.Equal(http.StatusNotFound, s.serverClient.do(http.MethodGet, "/v1/agents/sessions/"+orphan, nil, nil))
	_, listed := s.stateOf(orphan)
	s.False(listed)
}

func (s *SessionStopSuite) TestOnlyItsOwnerStopsASessionNoRouterHolds() {
	orphan := s.data.storedSession()

	s.Equal(http.StatusNotFound,
		s.data.createUser().do(http.MethodPost, "/v1/agents/sessions/"+orphan+"/stop", nil, nil),
		"a user who did not open it")
	s.assertHiddenFromOtherApps(func(as *testClient) int {
		return as.do(http.MethodPost, "/v1/agents/sessions/"+orphan+"/stop", nil, nil)
	})

	listed, ok := s.stateOf(orphan)
	s.Require().True(ok)
	s.Equal(Live, listed, "a refused stop leaves the session as it was")
}
