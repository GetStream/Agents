//go:build integration

package api

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/auth"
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

// orphan is the id of a running row of the suite's app that no router holds, opened and last
// written at opened by
// userID, a signed-in user, or by the backend when userID is empty.
func (s *SessionStopSuite) orphan(userID string, opened time.Time) string {
	id := "session-" + s.utils.uuid()
	kind := auth.KindServer
	if userID != "" {
		kind = auth.KindAuthenticated
	}
	s.Require().NoError(s.store.Sessions.Upsert(context.Background(), &store.AgentSession{
		ID: id, CustomerID: s.customerID(), UserID: userID, CallerKind: string(kind),
		CreatedAt: opened, OpenedAt: opened,
	}))
	// Upsert stamps the write with now; the row is made as old as its opening.
	_, err := s.store.GlobalDB().ExecContext(context.Background(),
		"UPDATE agent_sessions SET updated_at = ? WHERE id = ?", opened.UTC(), id)
	s.Require().NoError(err)
	return id
}

// abandoned is a backend's running row no router holds, opened an hour ago.
func (s *SessionStopSuite) abandoned() string {
	return s.orphan("", time.Now().Add(-time.Hour))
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

func (s *SessionStopSuite) stop(as *testClient, id string) int {
	return as.do(http.MethodPost, "/v1/agents/sessions/"+id+"/stop", nil, nil)
}

func (s *SessionStopSuite) TestASessionNoRouterHoldsIsListedAndReadAsLiveUntilStopped() {
	orphan := s.abandoned()

	listed, ok := s.stateOf(orphan)
	s.Require().True(ok, "the session is listed")
	s.Equal(Live, listed)
	s.Equal(Live, s.serverClient.getSession(orphan).State)
}

func (s *SessionStopSuite) TestStoppingASessionNoRouterHoldsEndsIt() {
	orphan := s.abandoned()

	s.Require().Equal(http.StatusNoContent, s.stop(s.serverClient, orphan))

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
	orphan := s.abandoned()
	s.serverClient.stopSession(orphan)

	s.Equal(http.StatusNotFound, s.stop(s.serverClient, orphan),
		"a session that ended is over rather than stoppable twice")
}

func (s *SessionStopSuite) TestAStoppedSessionNoRouterHeldCanBeDeleted() {
	orphan := s.abandoned()
	s.serverClient.stopSession(orphan)

	s.serverClient.deleteSession(orphan)

	s.Equal(http.StatusNotFound, s.serverClient.do(http.MethodGet, "/v1/agents/sessions/"+orphan, nil, nil))
	_, listed := s.stateOf(orphan)
	s.False(listed)
}

func (s *SessionStopSuite) TestAUserStopsTheirOwnSessionNoRouterHolds() {
	owner := s.data.createUser()
	orphan := s.orphan(owner.userID, time.Now().Add(-time.Hour))

	s.Equal(http.StatusNotFound, s.stop(s.data.createUser(), orphan), "another user")
	s.Equal(http.StatusNotFound, s.stop(s.data.claiming(owner.userID), orphan), "an anonymous caller claiming the owner's name")
	s.assertHiddenFromOtherApps(func(as *testClient) int { return s.stop(as, orphan) })
	listed, ok := s.stateOf(orphan)
	s.Require().True(ok)
	s.Equal(Live, listed, "a refused stop leaves the session as it was")

	s.Equal(http.StatusNoContent, s.stop(owner, orphan), "its owner")
	listed, _ = s.stateOf(orphan)
	s.Equal(Ended, listed)
}

func (s *SessionStopSuite) TestARowWrittenAMomentAgoIsNotTakenForOneNobodyHolds() {
	// Another router may be opening it: it writes the row before it claims the session, and
	// stamps its opening before it joins the call, which can be long before the write.
	opening := s.orphan("", time.Now().Add(-time.Hour))
	_, err := s.store.GlobalDB().ExecContext(context.Background(),
		"UPDATE agent_sessions SET updated_at = ? WHERE id = ?", time.Now().UTC(), opening)
	s.Require().NoError(err)

	s.Equal(http.StatusNotFound, s.stop(s.serverClient, opening))

	listed, ok := s.stateOf(opening)
	s.Require().True(ok)
	s.Equal(Live, listed)
}
