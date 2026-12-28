package callapp

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/streamapp"
)

// CallAppSuite covers a router with no database, where a call has no lines and no running session.
type CallAppSuite struct {
	suite.Suite
	stream *streamapp.Clients
}

func TestCallAppSuite(t *testing.T) {
	suite.Run(t, new(CallAppSuite))
}

func (s *CallAppSuite) SetupTest() {
	s.stream = streamapp.NewClients(streamapp.NewStatic(map[string]streamapp.Identity{
		"4242":   {StreamApp: 4242, APIKey: "own-key", Secret: streamapp.NewSecret("own-secret")},
		"tenant": {StreamApp: 7, APIKey: "shared-key", Secret: streamapp.NewSecret("shared-secret")},
	}, nil), streamapp.ClientsOptions{})
}

// The app of another customer would route the call's human into a call that is not there.
func (s *CallAppSuite) TestACallWithNoLinesIsInTheCustomersApp() {
	for _, resolve := range []func() (int64, error){
		func() (int64, error) { return App(s.T().Context(), nil, nil, s.stream, "tenant", "default", "c") },
		func() (int64, error) { return PinApp(s.T().Context(), nil, s.stream, "tenant", "default", "c") },
	} {
		app, err := resolve()

		s.NoError(err)
		s.Equal(int64(7), app)
	}
}

// A router with no Stream app has nil clients, and must answer no app and not panic.
func (s *CallAppSuite) TestARouterWithNoStreamAppHasNoAppForACall() {
	app, err := App(s.T().Context(), nil, nil, nil, "tenant", "default", "c")

	s.NoError(err)
	s.Zero(app)
	s.Equal(apierr.ErrCallInSharedApp, RefuseOutside(s.T().Context(), nil, nil, nil, "tenant", "default", "c", 0))
}

// A check that refuses every call would leave a customer in its own app with none to name.
func (s *CallAppSuite) TestACallInTheCustomersOwnAppMayBeNamed() {
	s.NoError(RefuseOutside(s.T().Context(), nil, nil, s.stream, "4242", "default", "c", 4242))
}

func (s *CallAppSuite) TestACallInAnotherAppThanTheSessionActsInIsRefused() {
	err := RefuseOutside(s.T().Context(), nil, nil, s.stream, "4242", "default", "c", 7)

	s.Equal(apierr.ErrCallInAnotherApp, err)
}

// A call in a shared app can be another customer's, so a customer that acts in one may name none.
func (s *CallAppSuite) TestACallInASharedAppIsRefused() {
	err := RefuseOutside(s.T().Context(), nil, nil, s.stream, "tenant", "default", "c", 7)

	s.Equal(apierr.ErrCallInSharedApp, err)
}
