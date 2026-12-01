// Package userteams says which agent configs an end user's teams let them open.
package userteams

import (
	"context"
	"slices"
	"strings"

	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// Scope is what keeps an app's configs of one team to its users: the teams of the end
// user asking, when the app has AgentTeams on and the caller is not its backend, which Chat
// does not limit by teams either. The zero Scope refuses nothing.
type Scope struct {
	checked bool
	teams   []string
	// again asks Stream for the teams once more when they are the ones held rather than read for
	// this request, so that what they refuse is asked again before it stands (api's heldTeams.again).
	// nil when they were read for it.
	again func(context.Context) ([]string, bool)
}

// NewScope is the Scope of an end user in teams, who is checked. again is nil when teams were
// read for this request.
func NewScope(teams []string, again func(context.Context) ([]string, bool)) Scope {
	return Scope{checked: true, teams: teams, again: again}
}

// Checked reports whether the caller's teams limit the configs they open.
func (s Scope) Checked() bool { return s.checked }

// Refuses reports whether config is of a team the end user asking is not in, which the caller
// is told as it is of a config that does not exist. Held teams that refuse are asked of Stream
// again first, so a user added to the team since is let in.
func (s Scope) Refuses(ctx context.Context, config store.AgentConfig) bool {
	team := strings.TrimSpace(config.Tags[session.TeamTag])
	if !s.checked || hasCommonTeam(s.teams, team) {
		return false
	}
	if s.again == nil {
		return true
	}
	teams, held := s.again(ctx)
	return !held || !hasCommonTeam(teams, team)
}

// hasCommonTeam is Chat's shared-team rule for a config, which is in one team or none: a
// config of no team is open to a user in no team, and one of a team to the users in it.
func hasCommonTeam(teams []string, team string) bool {
	if team == "" {
		return len(teams) == 0
	}
	return slices.Contains(teams, team)
}
