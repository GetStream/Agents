package userteams

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/conversation/chattest"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
	"github.com/GetStream/Vision-Agents/acceleration/internal/streamapp"
)

const (
	deploymentApp = 4242
	streamKey     = "deployment-key"
)

// deploymentsOwn is the customer that the deployment's Stream app is its own app of.
var deploymentsOwn = streamapp.CustomerOf(deploymentApp)

// inDeploymentApp is a resolver whose customers all act in the deployment's Stream app, which chat
// answers for, and anya as her token says she is.
func (s *UserTeamsSuite) inDeploymentApp(opts ...Option) (*Resolver, *chattest.Server, routing.Caller) {
	chat := chattest.NewServer(s.T())
	stream := streamapp.NewClients(streamapp.NewDeployment(streamapp.DeploymentOptions{
		APIKey: streamKey, Secret: "secret", BaseURL: chat.URL, App: deploymentApp,
	}), streamapp.ClientsOptions{})
	resolver := NewResolver(&store.Store{}, stream, slog.New(slog.DiscardHandler), opts...)
	return resolver, chat, routing.Caller{UserID: "anya", Verified: true}
}

// put sets the teams of caller's user in chat.
func (s *UserTeamsSuite) put(chat *chattest.Server, caller routing.Caller, team string) {
	chat.PutUser(map[string]any{"id": caller.UserID, "teams": []any{team}})
}

// teamReads is how many times chat was asked for a user's teams.
func (s *UserTeamsSuite) teamReads(chat *chattest.Server) int {
	read := 0
	for _, request := range chat.Requests(streamKey) {
		if request.Method == http.MethodGet && strings.HasSuffix(request.Path, "/users") {
			read++
		}
	}
	return read
}

// A router wired without a resolver, or without a store, that let an end user through unchecked
// would open every team's agents to them.
func (s *UserTeamsSuite) TestNilResolverFailsClosedForEndUsers() {
	stream := streamapp.NewClients(streamapp.NewDeployment(streamapp.DeploymentOptions{}), streamapp.ClientsOptions{})
	for _, resolver := range []*Resolver{nil, {}, NewResolver(nil, stream, slog.Default())} {
		_, err := resolver.For(s.T().Context(), deploymentsOwn, routing.Caller{UserID: "anya", Verified: true}, false)
		s.ErrorIs(err, ErrUnreadable)

		_, err = resolver.ForUser(s.T().Context(), deploymentsOwn, routing.Caller{UserID: "anya", Verified: true})
		s.ErrorIs(err, ErrUnreadable)
	}
}

// A backend refused by a resolver that is not wired could open none of its own app's agents.
func (s *UserTeamsSuite) TestABackendIsNotLimitedWhateverTheResolver() {
	for _, resolver := range []*Resolver{nil, {}} {
		scope, err := resolver.For(s.T().Context(), deploymentsOwn, routing.Caller{}, true)

		s.Require().NoError(err)
		s.False(scope.Checked())
	}
}

// A caller with no token who was given the teams of the user they claim to be could open that
// user's agents.
func (s *UserTeamsSuite) TestACallerWithNoTokenIsCheckedAndInNoTeam() {
	resolver, chat, anya := s.inDeploymentApp()
	s.put(chat, anya, "red")
	anya.Verified = false

	scope, err := resolver.callerTeams(s.T().Context(), deploymentsOwn, anya)

	s.Require().NoError(err)
	s.True(scope.Refuses(s.T().Context(), s.configOf("red")))
	s.False(scope.Refuses(s.T().Context(), store.AgentConfig{}))
	s.Zero(s.teamReads(chat))
}

// A deployment with no Stream app that let an end user through would open every team's agents.
func (s *UserTeamsSuite) TestWithNoStreamAppTheTeamsOfAUserAreUnreadable() {
	resolver := NewResolver(&store.Store{}, nil, slog.New(slog.DiscardHandler))

	_, err := resolver.callerTeams(s.T().Context(), deploymentsOwn, routing.Caller{UserID: "anya", Verified: true})

	s.ErrorIs(err, ErrUnreadable)
}

// A customer that borrows the deployment's app must not read teams there, since whoever holds that
// app writes them.
func (s *UserTeamsSuite) TestACustomerThatBorrowsTheDeploymentsAppReadsNoTeamsThere() {
	resolver, chat, anya := s.inDeploymentApp()
	s.put(chat, anya, "red")

	_, err := resolver.callerTeams(s.T().Context(), streamapp.CustomerOf(17), anya)

	s.ErrorIs(err, ErrUnreadable)
	s.Zero(s.teamReads(chat))
}

// A read that failed and was held as no teams would let the user in to the configs of no team.
func (s *UserTeamsSuite) TestAReadThatFailedIsUnreadableAndIsNotHeld() {
	resolver, chat, anya := s.inDeploymentApp()
	s.put(chat, anya, "red")
	chat.Fail(http.MethodGet, "/users")
	_, err := resolver.callerTeams(s.T().Context(), deploymentsOwn, anya)
	s.Require().ErrorIs(err, ErrUnreadable)
	chat.Heal(http.MethodGet, "/users")

	scope, err := resolver.callerTeams(s.T().Context(), deploymentsOwn, anya)

	s.Require().NoError(err)
	s.False(scope.Refuses(s.T().Context(), s.configOf("red")))
}

// Held teams that never lapse would keep a user in a team they were taken out of, and a clock the
// option does not set would leave RouterSuite's tests waiting for the real one.
func (s *UserTeamsSuite) TestTeamsAreHeldForTTLByTheResolversClock() {
	now := time.Now()
	resolver, chat, anya := s.inDeploymentApp(WithClock(func() time.Time { return now }))
	s.put(chat, anya, "red")
	opensRed := func() bool {
		scope, err := resolver.callerTeams(s.T().Context(), deploymentsOwn, anya)
		s.Require().NoError(err)
		return !scope.Refuses(s.T().Context(), s.configOf("red"))
	}
	s.Require().True(opensRed())
	s.put(chat, anya, "blue")

	now = now.Add(TTL - 1)
	s.True(opensRed(), "still held")
	now = now.Add(1)
	s.False(opensRed(), "read again once TTL passed")
}

// Held teams that refuse are asked of Stream again, so a user added to a team is let in before TTL.
func (s *UserTeamsSuite) TestAUserAddedToATeamIsLetInWhileTheirTeamsAreHeld() {
	resolver, chat, anya := s.inDeploymentApp()
	s.put(chat, anya, "blue")
	_, err := resolver.callerTeams(s.T().Context(), deploymentsOwn, anya)
	s.Require().NoError(err)
	s.put(chat, anya, "red")

	scope, err := resolver.callerTeams(s.T().Context(), deploymentsOwn, anya)

	s.Require().NoError(err)
	s.False(scope.Refuses(s.T().Context(), s.configOf("red")))
}

// A resolver left with no clock would panic on the first user it holds.
func (s *UserTeamsSuite) TestANilClockLeavesTheWallClock() {
	resolver, chat, anya := s.inDeploymentApp(WithClock(nil))
	s.put(chat, anya, "red")

	scope, err := resolver.callerTeams(s.T().Context(), deploymentsOwn, anya)

	s.Require().NoError(err)
	s.False(scope.Refuses(s.T().Context(), s.configOf("red")))
}

// However many users ask, a router holds the teams of at most maxHeld of them.
func (s *UserTeamsSuite) TestARouterHoldsTheTeamsOfAtMostMaxHeldTeamsUsers() {
	held := newHeldTeams()

	for user := range maxHeld + 1 {
		held.keep(strconv.Itoa(user), []string{"red"})
	}

	s.LessOrEqual(len(held.read), maxHeld)
}

// Refusals of one user's held teams made while Stream is asked again wait for that one read and
// take what it told, rather than asking it each or standing on the teams held before.
func (s *UserTeamsSuite) TestRefusalsWhileStreamIsAskedAgainWaitForItsOneAnswer() {
	synctest.Test(s.T(), func(t *testing.T) {
		held := newHeldTeams()
		held.keep("anya", nil)
		var reads atomic.Int32
		told := make(chan struct{})
		read := func(context.Context) ([]string, error) {
			reads.Add(1)
			<-told
			return []string{"red"}, nil
		}
		answers := make(chan []string, 3)
		for range 3 {
			go func() {
				teams, _, _ := held.again(t.Context(), "anya", read)
				answers <- teams
			}()
		}

		synctest.Wait()
		asked := reads.Load()
		close(told)
		require.Equal(t, int32(1), asked, "each refusal asked Stream")
		for range 3 {
			require.Equal(t, []string{"red"}, <-answers, "a refusal took the teams held before the read")
		}
	})
}
