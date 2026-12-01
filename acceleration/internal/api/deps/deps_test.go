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

type LayersSuite struct {
	suite.Suite
}

func TestLayersSuite(t *testing.T) {
	suite.Run(t, new(LayersSuite))
}

// A nil session manager that got through would fail far from here, with no word on which layer is missing.
func (s *LayersSuite) TestAMissingSessionManagerPanicsAndIsNamed() {
	s.PanicsWithValue("deps: the session manager is not wired: set Layers.SessionManager", func() { Layers{}.Sessions() })
}

// A nil logger that got through would panic only on the rare path that logs.
func (s *LayersSuite) TestAMissingLoggerPanicsAndIsNamed() {
	s.PanicsWithValue("deps: the logger is not wired: set Layers.Log", func() { Layers{}.Logger() })
}

// A deployment without a database, Stream or a chorus-asr server still opens sessions. A panic would break it.
func (s *LayersSuite) TestALayerADeploymentMayLackIsNil() {
	s.Nil(Layers{}.Store())
	s.Nil(Layers{}.Stream())
	s.Nil(Layers{}.AudioFloor())
}

// A getter that answered nothing would turn a feature off on a deployment that has it.
func (s *LayersSuite) TestALayerIsTheOneThatWasWired() {
	layers := Layers{
		SessionManager: new(session.Manager), Database: new(store.Store), StreamClients: new(streamapp.Clients),
		AudioFloorClient: new(audiofloor.Client), Log: slog.New(slog.DiscardHandler),
	}

	s.Same(layers.SessionManager, layers.Sessions())
	s.Same(layers.Database, layers.Store())
	s.Same(layers.StreamClients, layers.Stream())
	s.Same(layers.AudioFloorClient, layers.AudioFloor())
	s.Same(layers.Log, layers.Logger())
}

// A lost caller or kind would open a session nobody owns, and a lost app one that nobody pays for.
func (s *LayersSuite) TestIdentityIsTheAppTheCallerTheirKindAndWhetherTheyAreABackend() {
	caller := routing.Caller{UserID: "anya", IP: "203.0.113.7"}
	ctx := reqctx.WithCustomer(routing.WithCaller(s.T().Context(), caller), "app-1")
	ctx = reqctx.WithServerSide(reqctx.WithKind(ctx, auth.KindServer), true)

	identity, err := Layers{}.Identity(ctx)

	s.Require().NoError(err)
	s.Equal(reqctx.Identity{AppID: "app-1", Caller: caller, Kind: auth.KindServer, ServerSide: true}, identity)
}

// A request with no customer would act for an app named "".
func (s *LayersSuite) TestARequestWithNoCustomerHasNoIdentity() {
	identity, err := Layers{}.Identity(reqctx.WithServerSide(s.T().Context(), true))

	s.Equal(apierr.ErrMissingCustomer, err)
	s.Zero(identity)
}

// A deployment with no database would panic on the config a request names.
func (s *LayersSuite) TestAnAgentWithoutADatabaseIsNotConfigured() {
	id := "cfg_1"

	_, err := Layers{}.ConfigFor(s.T().Context(), "app-1", &id, nil)

	s.Equal(apierr.ErrNoConfigs, err)
}

// A database that was not passed on would answer not_configured for every config. The teams are read before the
// database is, so an end user whose teams cannot be read shows that the database is there.
func (s *LayersSuite) TestAnAgentIsLookedUpInTheWiredDatabase() {
	id := "cfg_1"
	device := routing.WithCaller(s.T().Context(), routing.Caller{UserID: "anya", Verified: true})

	_, err := Layers{Database: new(store.Store), UserTeams: new(userteams.Resolver)}.ConfigFor(device, "app-1", &id, nil)

	s.Equal(apierr.ErrTeamsUnreadable, err)
}
