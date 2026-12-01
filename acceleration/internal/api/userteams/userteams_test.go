package userteams

import (
	"bytes"
	"context"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

type UserTeamsSuite struct {
	suite.Suite
	// logged is what the resolver of inDeploymentApp logged.
	logged *bytes.Buffer
}

func TestUserTeamsSuite(t *testing.T) {
	suite.Run(t, new(UserTeamsSuite))
}

func (s *UserTeamsSuite) configOf(team string) store.AgentConfig {
	return store.AgentConfig{Tags: map[string]string{session.TeamTag: team}}
}

// told is what Stream answers when it is asked again.
func (s *UserTeamsSuite) told(teams ...string) func(context.Context) ([]string, bool) {
	return func(context.Context) ([]string, bool) { return teams, true }
}

// A backend, or an app with AgentTeams off, has the zero Scope: one that refused would close every
// team's agents to them.
func (s *UserTeamsSuite) TestTheZeroScopeRefusesNothing() {
	var scope Scope

	s.False(scope.Checked())
	s.False(scope.Refuses(s.T().Context(), s.configOf("red")))
}

// A checked user in no team read as unchecked would open every team's agents.
func (s *UserTeamsSuite) TestAUserInNoTeamIsChecked() {
	scope := newScope(nil, nil)

	s.True(scope.Checked())
	s.True(scope.Refuses(s.T().Context(), s.configOf("red")))
}

// A user in no team refused a config of no team could open no agent at all.
func (s *UserTeamsSuite) TestAUserInNoTeamOpensAConfigOfNoTeam() {
	s.False(newScope(nil, nil).Refuses(s.T().Context(), store.AgentConfig{}))
}

// Chat's shared-team rule keeps what has no team from a user who is in one.
func (s *UserTeamsSuite) TestAUserInATeamIsRefusedAConfigOfNoTeam() {
	s.True(newScope([]string{"red"}, nil).Refuses(s.T().Context(), store.AgentConfig{}))
}

// A check of only the first team would refuse a user the configs of their other teams.
func (s *UserTeamsSuite) TestAUserOpensAConfigOfAnyOfTheirTeamsAndNoOther() {
	scope := newScope([]string{"red", "blue"}, nil)

	s.False(scope.Refuses(s.T().Context(), s.configOf("red")))
	s.False(scope.Refuses(s.T().Context(), s.configOf("blue")))
	s.True(scope.Refuses(s.T().Context(), s.configOf("green")))
}

// A team compared with its spaces would refuse the team's own users, and one of spaces only would
// be a team nobody is in.
func (s *UserTeamsSuite) TestTheSpacesAroundAConfigsTeamAreNotPartOfIt() {
	s.False(newScope([]string{"red"}, nil).Refuses(s.T().Context(), s.configOf(" red ")))
	s.False(newScope(nil, nil).Refuses(s.T().Context(), s.configOf("  ")))
}

// A refusal by held teams that is not asked again would keep a user out of a team they were added
// to until the held teams lapse.
func (s *UserTeamsSuite) TestHeldTeamsThatRefuseLetInAUserAddedToTheTeamSince() {
	s.False(newScope([]string{"blue"}, s.told("blue", "red")).Refuses(s.T().Context(), s.configOf("red")))
}

// Asking again must not be enough to be let in: the new teams decide.
func (s *UserTeamsSuite) TestHeldTeamsThatStillRefuseOnceAskedAgainStand() {
	s.True(newScope([]string{"blue"}, s.told("blue")).Refuses(s.T().Context(), s.configOf("red")))
}

// Held teams that let a user in are taken on trust, so they are not asked again.
func (s *UserTeamsSuite) TestHeldTeamsThatLetAUserInStand() {
	s.False(newScope([]string{"red"}, s.told("blue")).Refuses(s.T().Context(), s.configOf("red")))
}

// A question to Stream that does not end with the request it is asked for would outlive its caller.
func (s *UserTeamsSuite) TestStreamIsAskedAgainWithTheContextOfTheRequest() {
	ended, end := context.WithCancel(s.T().Context())
	end()
	scope := newScope([]string{"blue"}, func(ctx context.Context) ([]string, bool) {
		return []string{"red"}, ctx.Err() == nil
	})

	s.True(scope.Refuses(ended, s.configOf("red")))
	s.False(scope.Refuses(s.T().Context(), s.configOf("red")))
}

// A gate whose held teams are gone by the time Stream would be asked again keeps its refusal: no
// teams to go by is not a user in no team, whom a config of no team would let in.
func (s *UserTeamsSuite) TestARefusalWhoseHeldTeamsAreGoneStands() {
	gate := Scope{checked: true, teams: []string{"blue"}, again: func(context.Context) ([]string, bool) {
		return nil, false
	}}

	s.True(gate.Refuses(s.T().Context(), store.AgentConfig{}))
}
