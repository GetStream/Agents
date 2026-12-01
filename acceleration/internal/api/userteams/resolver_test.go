package userteams

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	getstream "github.com/GetStream/getstream-go/v5"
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
	s.logged = &bytes.Buffer{}
	chat := chattest.NewServer(s.T())
	stream := streamapp.NewClients(streamapp.NewDeployment(streamapp.DeploymentOptions{
		APIKey: streamKey, Secret: "secret", BaseURL: chat.URL, App: deploymentApp,
	}), streamapp.ClientsOptions{})
	resolver := NewResolver(&store.Store{}, stream, slog.New(slog.NewTextHandler(s.logged, nil)), opts...)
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
	logged := &bytes.Buffer{}
	resolver := NewResolver(&store.Store{}, nil, slog.New(slog.NewTextHandler(logged, nil)))

	_, err := resolver.callerTeams(s.T().Context(), deploymentsOwn, routing.Caller{UserID: "anya", Verified: true})

	s.ErrorIs(err, ErrUnreadable)
	s.Contains(logged.String(), errNoStream.Error())
}

// A customer that borrows the deployment's app must not read teams there, since whoever holds that
// app writes them.
func (s *UserTeamsSuite) TestACustomerThatBorrowsTheDeploymentsAppReadsNoTeamsThere() {
	resolver, chat, anya := s.inDeploymentApp()
	s.put(chat, anya, "red")

	_, err := resolver.callerTeams(s.T().Context(), streamapp.CustomerOf(17), anya)

	s.ErrorIs(err, ErrUnreadable)
	s.Contains(s.logged.String(), errSharedStream.Error())
	s.Zero(s.teamReads(chat))
}

// A read that failed and was held as no teams would let the user in to the configs of no team.
func (s *UserTeamsSuite) TestAReadThatFailedIsUnreadableAndIsNotHeld() {
	resolver, chat, anya := s.inDeploymentApp()
	s.put(chat, anya, "red")
	chat.Fail(http.MethodGet, "/users")
	_, err := resolver.callerTeams(s.T().Context(), deploymentsOwn, anya)
	s.Require().ErrorIs(err, ErrUnreadable)
	s.Contains(s.logged.String(), `level=ERROR msg="could not read a user's teams from Stream" user=anya`)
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

	now = now.Add(30*time.Second - 1)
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

// A refusal that stands because Stream could not be asked again would look like any other without
// the line that says so.
func (s *UserTeamsSuite) TestARefusalThatStandsWhileStreamCannotBeAskedIsLogged() {
	resolver, chat, anya := s.inDeploymentApp()
	s.put(chat, anya, "blue")
	_, err := resolver.callerTeams(s.T().Context(), deploymentsOwn, anya)
	s.Require().NoError(err)
	chat.Fail(http.MethodGet, "/users")

	scope, err := resolver.callerTeams(s.T().Context(), deploymentsOwn, anya)

	s.Require().NoError(err)
	s.True(scope.Refuses(s.T().Context(), s.configOf("red")))
	s.Contains(s.logged.String(), `level=WARN msg="could not read a user's teams from Stream again, the held ones stand" user=anya`)
}

// A resolver left with no clock would panic on the first user it holds.
func (s *UserTeamsSuite) TestANilClockLeavesTheWallClock() {
	resolver, chat, anya := s.inDeploymentApp(WithClock(nil))
	s.put(chat, anya, "red")

	scope, err := resolver.callerTeams(s.T().Context(), deploymentsOwn, anya)

	s.Require().NoError(err)
	s.False(scope.Refuses(s.T().Context(), s.configOf("red")))
}

// Teams held under a key that leaves one of these out would be lent to a user of the same id of
// another customer or app, or to another user.
func (s *UserTeamsSuite) TestTeamsAreHeldApartForEachCustomerAppAndUser() {
	client := func(key, url string) *getstream.Stream {
		client, err := getstream.NewClient(key, "secret", getstream.WithBaseUrl(url))
		s.Require().NoError(err)
		return client
	}
	one := client("one", "https://one.example")

	keys := []string{
		heldTeamsKey("17", one, "anya"),
		heldTeamsKey("18", one, "anya"),
		heldTeamsKey("17", client("two", "https://one.example"), "anya"),
		heldTeamsKey("17", client("one", "https://two.example"), "anya"),
		heldTeamsKey("17", one, "bob"),
	}

	slices.Sort(keys)
	s.Len(slices.Compact(keys), 5)
}

// However many users ask, a router holds the teams of at most maxHeld of them.
func (s *UserTeamsSuite) TestARouterHoldsTheTeamsOfAtMostMaxHeldTeamsUsers() {
	held := newHeldTeams()

	for user := range maxHeld + 1 {
		held.keep(strconv.Itoa(user), []string{"red"})
	}

	s.LessOrEqual(len(held.read), maxHeld)
	_, ok := held.of(strconv.Itoa(maxHeld))
	s.True(ok, "a full cache takes no one")
}

// A failed ask that renewed the teams it leaves standing would keep a user in a team they were
// taken out of for as long as Stream fails.
func (s *UserTeamsSuite) TestAFailedAskDoesNotHoldTeamsForLonger() {
	now := time.Now()
	held := newHeldTeams()
	held.now = func() time.Time { return now }
	held.keep("anya", []string{"red"})
	now = now.Add(29 * time.Second)

	_, _, err := held.again(s.T().Context(), "anya", func(context.Context) ([]string, error) {
		return nil, errors.New("stream is down")
	})

	s.Require().Error(err)
	now = now.Add(time.Second)
	_, ok := held.of("anya")
	s.False(ok)
}

// Teams Stream just told again are as fresh as a first read, so they are held for TTL from then.
func (s *UserTeamsSuite) TestTeamsToldAgainAreHeldForTTLFromThen() {
	now := time.Now()
	held := newHeldTeams()
	held.now = func() time.Time { return now }
	held.keep("anya", []string{"blue"})
	now = now.Add(29 * time.Second)

	_, _, err := held.again(s.T().Context(), "anya", func(context.Context) ([]string, error) {
		return []string{"red"}, nil
	})

	s.Require().NoError(err)
	now = now.Add(29 * time.Second)
	teams, ok := held.of("anya")
	s.True(ok)
	s.Equal([]string{"red"}, teams)
}

// Teams that lapsed while Stream failed, taken as held, are no teams, which open the configs of no
// team to a user who is in one.
func (s *UserTeamsSuite) TestTeamsThatLapseWhileStreamFailsAreNotHeld() {
	now := time.Now()
	held := newHeldTeams()
	held.now = func() time.Time { return now }
	held.keep("anya", []string{"blue"})

	_, ok, err := held.again(s.T().Context(), "anya", func(context.Context) ([]string, error) {
		now = now.Add(30 * time.Second)
		return nil, errors.New("stream is down")
	})

	s.Require().Error(err)
	s.False(ok)
}

// Two customers whose Stream apps share a URL and key but are different customers must not share
// held teams: what one customer's backend set for a user would otherwise decide what another's
// user may open.
func (s *UserTeamsSuite) TestTeamsHeldForOneCustomerAreNotLentToAnother() {
	chat := chattest.NewServer(s.T())
	app := streamapp.Identity{StreamApp: 1, APIKey: streamKey, Secret: streamapp.NewSecret("secret"), BaseURL: chat.URL, Registered: true}
	stream := streamapp.NewClients(streamapp.NewStatic(map[string]streamapp.Identity{"17": app, "18": app}, nil), streamapp.ClientsOptions{})
	r := NewResolver(&store.Store{}, stream, slog.Default())
	anya := routing.Caller{UserID: "anya", Verified: true}
	s.put(chat, anya, "red")
	_, err := r.callerTeams(s.T().Context(), "17", anya)
	s.Require().NoError(err)
	s.put(chat, anya, "blue")

	scope, err := r.callerTeams(s.T().Context(), "18", anya)

	s.Require().NoError(err)
	s.True(scope.Refuses(s.T().Context(), s.configOf("red")), "customer 18 was lent the teams held for customer 17")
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

// A user refused over and over who asked Stream each time would spend the app's rate limit, and one
// asked again less often would keep a user out of a team they were added to.
func (s *UserTeamsSuite) TestStreamIsAskedAgainForAUserOnceASecond() {
	synctest.Test(s.T(), func(t *testing.T) {
		held := newHeldTeams()
		held.keep("anya", nil)
		reads := 0
		refused := func() {
			_, _, err := held.again(t.Context(), "anya", func(context.Context) ([]string, error) {
				reads++
				return nil, nil
			})
			require.NoError(t, err)
		}

		refused()
		time.Sleep(time.Second - 1)
		refused()
		require.Equal(t, 1, reads)
		time.Sleep(1)
		refused()
		require.Equal(t, 2, reads)
	})
}

// A slow answer that let a second read start would ask Stream once a second for one user for as
// long as it took.
func (s *UserTeamsSuite) TestStreamIsNotAskedAgainWhileItsAnswerIsStillAwaited() {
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
		for range 2 {
			go func() { _, _, _ = held.again(t.Context(), "anya", read) }()
			time.Sleep(Recheck)
		}

		asked := reads.Load()
		close(told)
		synctest.Wait()
		require.Equal(t, int32(1), asked)
	})
}

// A refusal that waits for Stream after its request ended would hold the request's goroutine.
func (s *UserTeamsSuite) TestARefusalDoesNotWaitForStreamOnceItsRequestEnded() {
	synctest.Test(s.T(), func(t *testing.T) {
		held := newHeldTeams()
		held.keep("anya", []string{"blue"})
		told := make(chan struct{})
		go func() {
			_, _, _ = held.again(t.Context(), "anya", func(context.Context) ([]string, error) {
				<-told
				return []string{"red"}, nil
			})
		}()
		synctest.Wait()
		ended, end := context.WithCancel(t.Context())
		end()
		answered := make(chan []string, 1)
		go func() {
			teams, _, _ := held.again(ended, "anya", nil)
			answered <- teams
		}()

		synctest.Wait()
		waited := len(answered) == 0
		close(told)
		require.False(t, waited)
		require.Equal(t, []string{"blue"}, <-answered)
	})
}

// Teams read anew while Stream was asked again are the later ones, so an older answer that took
// their place would undo them.
func (s *UserTeamsSuite) TestAnAnswerForTeamsReplacedSinceIsNotHeld() {
	held := newHeldTeams()
	held.keep("anya", nil)

	_, _, err := held.again(s.T().Context(), "anya", func(context.Context) ([]string, error) {
		held.keep("anya", []string{"blue"})
		return []string{"red"}, nil
	})

	s.Require().NoError(err)
	teams, _ := held.of("anya")
	s.Equal([]string{"blue"}, teams)
}
