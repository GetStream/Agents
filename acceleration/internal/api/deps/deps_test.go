package deps

import (
	"go/parser"
	"go/token"
	"log/slog"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reqctx"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/userteams"
	"github.com/GetStream/Vision-Agents/acceleration/internal/auth"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
	"github.com/GetStream/Vision-Agents/acceleration/internal/streamapp"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks/taskstest"
)

type ContainerSuite struct {
	suite.Suite
}

func TestContainerSuite(t *testing.T) {
	suite.Run(t, new(ContainerSuite))
}

// A controller on a Container built without a logger must still log, not panic on the rare path that logs.
func (s *ContainerSuite) TestAMissingLoggerFallsBackToTheDefault() {
	s.Same(slog.Default(), Container{}.Logger())
}

// A deployment may run without sessions, a database, Stream or a task queue. A panic here would break operations that
// handle nil (such as querySessions on a models-only node).
func (s *ContainerSuite) TestALayerADeploymentMayLackIsNil() {
	s.Nil(Container{}.Sessions())
	s.Nil(Container{}.Store())
	s.Nil(Container{}.Stream())
	s.Nil(Container{}.Tasks())
}

// A getter that answered nothing would turn a feature off on a deployment that has it.
func (s *ContainerSuite) TestALayerIsTheOneThatWasWired() {
	sessions := new(session.Manager)
	db := new(store.Store)
	stream := new(streamapp.Clients)
	tm := tasks.NewManager(taskstest.New(s.T()))
	logger := slog.New(slog.DiscardHandler)
	c := New(Options{
		Sessions: sessions, Store: db, Stream: stream, Tasks: tm, Logger: logger,
	})

	s.Same(sessions, c.Sessions())
	s.Same(db, c.Store())
	s.Same(stream, c.Stream())
	s.Equal(tm, c.Tasks())
	s.Same(logger, c.Logger())
}

// A feature-specific package imported here would grow Container into a god struct and pull every subsystem into
// every resource's build. Pass feature layers through a resource's own Deps struct embedding Container instead.
func (s *ContainerSuite) TestContainerImportsOnlyCorePackages() {
	const repoPrefix = "github.com/GetStream/Vision-Agents/"
	allowed := map[string]bool{
		repoPrefix + "acceleration/internal/api/agentconfig": true,
		repoPrefix + "acceleration/internal/api/apierr":      true,
		repoPrefix + "acceleration/internal/api/reqctx":      true,
		repoPrefix + "acceleration/internal/api/userteams":   true,
		repoPrefix + "acceleration/internal/auth":            true,
		repoPrefix + "acceleration/internal/session":         true,
		repoPrefix + "acceleration/internal/store":           true,
		repoPrefix + "acceleration/internal/streamapp":       true,
		repoPrefix + "acceleration/internal/tasks":           true,
	}

	names, err := filepath.Glob("*.go")
	s.Require().NoError(err)

	fset := token.NewFileSet()
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
		s.Require().NoError(err)
		for _, spec := range file.Imports {
			imported, err := strconv.Unquote(spec.Path.Value)
			s.Require().NoError(err)
			if !strings.HasPrefix(imported, repoPrefix) {
				continue
			}
			s.True(allowed[imported], "%s imports %s, which is not a core Container dependency: embed deps.Container in the feature's Deps instead", name, imported)
		}
	}
}

// A lost caller or kind would open a session nobody owns, and a lost app one that nobody pays for.
func (s *ContainerSuite) TestIdentityIsTheAppTheCallerTheirKindAndWhetherTheyAreABackend() {
	expected := reqctx.Identity{
		OrganizationID: "org-1",
		AppID:          "app-1",
		Caller:         routing.Caller{UserID: "anya", IP: "203.0.113.7"},
		Kind:           auth.KindServer,
		ServerSide:     true,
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

	_, err := New(Options{Store: new(store.Store), UserTeams: new(userteams.Resolver)}).ConfigFor(device, "app-1", &id, nil)

	s.Equal(apierr.ErrTeamsUnreadable, err)
}
