package deps

import (
	"log/slog"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reqctx"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/userteams"
	"github.com/GetStream/Vision-Agents/acceleration/internal/audiofloor"
	"github.com/GetStream/Vision-Agents/acceleration/internal/auth"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
	"github.com/GetStream/Vision-Agents/acceleration/internal/streamapp"
)

type ContainerSuite struct {
	suite.Suite
}

func TestContainerSuite(t *testing.T) {
	suite.Run(t, new(ContainerSuite))
}

// A nil session manager that got through would fail far from here, with no word on which layer is missing.
func (s *ContainerSuite) TestAMissingSessionManagerPanicsAndIsNamed() {
	s.PanicsWithValue("deps: the session manager is not wired: set Container.SessionManager", func() { Container{}.Sessions() })
}

// A nil logger that got through would panic only on the rare path that logs.
func (s *ContainerSuite) TestAMissingLoggerPanicsAndIsNamed() {
	s.PanicsWithValue("deps: the logger is not wired: set Container.Log", func() { Container{}.Logger() })
}

// A deployment without a database, Stream or a chorus-asr server still opens sessions. A panic would break it.
func (s *ContainerSuite) TestALayerADeploymentMayLackIsNil() {
	s.Nil(Container{}.Store())
	s.Nil(Container{}.Stream())
	s.Nil(Container{}.AudioFloor())
}

// A getter that answered nothing would turn a feature off on a deployment that has it.
func (s *ContainerSuite) TestALayerIsTheOneThatWasWired() {
	c := Container{
		SessionManager: new(session.Manager), Database: new(store.Store), StreamClients: new(streamapp.Clients),
		AudioFloorClient: new(audiofloor.Client), Log: slog.New(slog.DiscardHandler),
	}

	s.Same(c.SessionManager, c.Sessions())
	s.Same(c.Database, c.Store())
	s.Same(c.StreamClients, c.Stream())
	s.Same(c.AudioFloorClient, c.AudioFloor())
	s.Same(c.Log, c.Logger())
}

// A lost caller or kind would open a session nobody owns, and a lost app one that nobody pays for.
func (s *ContainerSuite) TestIdentityIsTheAppTheCallerTheirKindAndWhetherTheyAreABackend() {
	expected := reqctx.Identity{
		AppID:      "app-1",
		Caller:     routing.Caller{UserID: "anya", IP: "203.0.113.7"},
		Kind:       auth.KindServer,
		ServerSide: true,
	}

	identity, err := Container{}.Identity(reqctx.WithIdentity(s.T().Context(), expected))

	s.Require().NoError(err)
	s.Equal(expected, identity)
}

// A request with no customer would act for an app named "".
func (s *ContainerSuite) TestARequestWithNoCustomerHasNoIdentity() {
	identity, err := Container{}.Identity(reqctx.WithServerSide(s.T().Context(), true))

	s.Equal(apierr.ErrMissingCustomer, err)
	s.Zero(identity)
}

// A deployment with no database would panic on the config a request names.
func (s *ContainerSuite) TestAnAgentWithoutADatabaseIsNotConfigured() {
	id := "cfg_1"

	_, err := Container{}.ConfigFor(s.T().Context(), "app-1", &id, nil)

	s.Equal(apierr.ErrNoConfigs, err)
}

// A database that was not passed on would answer not_configured for every config. The teams are read before the
// database is, so an end user whose teams cannot be read shows that the database is there.
func (s *ContainerSuite) TestAnAgentIsLookedUpInTheWiredDatabase() {
	id := "cfg_1"
	device := routing.WithCaller(s.T().Context(), routing.Caller{UserID: "anya", Verified: true})

	_, err := Container{Database: new(store.Store), UserTeams: new(userteams.Resolver)}.ConfigFor(device, "app-1", &id, nil)

	s.Equal(apierr.ErrTeamsUnreadable, err)
}
