package api

import (
	"context"
	"errors"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/userteams"
	"github.com/GetStream/Vision-Agents/acceleration/internal/auth"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/session"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

var errTeamsUnreadable = apierr.ErrTeamsUnreadable

// teamsGateFor reads the settings and the caller's teams before any config is looked up, so
// that a failed read answers alike for a config that exists and one that does not.
func (s *Server) teamsGateFor(ctx context.Context, customerID string) (userteams.Scope, error) {
	return teamsAnswer(s.userTeams.For(ctx, customerID, CallerFrom(ctx), ServerSideFrom(ctx)))
}

// userTeamsGate is the gate of an end user, named outright where no request of theirs says
// who is asking.
func (s *Server) userTeamsGate(ctx context.Context, customerID string, user routing.Caller) (userteams.Scope, error) {
	return teamsAnswer(s.userTeams.ForUser(ctx, customerID, user))
}

// teamsAnswer gives teams that could not be read the answer the API has for them, since any other
// error would reach the caller as a 500.
func teamsAnswer(teams userteams.Scope, err error) (userteams.Scope, error) {
	if errors.Is(err, userteams.ErrUnreadable) {
		return userteams.Scope{}, errTeamsUnreadable
	}
	return teams, err
}

// configOpenedWith is the config a session was opened with, as it is now, for a fork or a
// reopen that names none: nil when it was deleted since. To an end user the gate checks, a
// config of another team is unknown, as configFor answers, and so is a deleted one, which
// leaves no team to check.
func (s *Server) configOpenedWith(ctx context.Context, customerID, id string, teams userteams.Scope) (*store.AgentConfig, error) {
	read, err := s.store.AgentConfigs.Get(ctx, customerID, id)
	switch {
	case errors.Is(err, store.ErrNoAgentConfig) && !teams.Checked():
		return nil, nil
	case errors.Is(err, store.ErrNoAgentConfig):
		return nil, errUnknownConfig
	case err != nil:
		return nil, err
	case teams.Refuses(ctx, read):
		return nil, errUnknownConfig
	}
	return &read, nil
}

// refuseOutsideTeam refuses a session opened with a config to an end user the gate checks
// and who is not in that config's team now. The config is not read for a session opened with
// no config, which has no team to check, nor for a caller the gate does not check.
func (s *Server) refuseOutsideTeam(ctx context.Context, customerID, configID string) error {
	if configID == "" || s.store == nil {
		return nil
	}
	teams, err := s.teamsGateFor(ctx, customerID)
	if err != nil || !teams.Checked() {
		return err
	}
	_, err = s.configOpenedWith(ctx, customerID, configID, teams)
	return err
}

// refuseOwnerOutsideTeam is refuseOutsideTeam for owner, asked where no request of theirs is:
// a watcher relayed from another node, or an occurrence of their scheduled task. Their backend
// is not checked, as it is not on a request.
func (s *Server) refuseOwnerOutsideTeam(ctx context.Context, owner session.Owner, configID string) error {
	if configID == "" || s.store == nil || owner.Kind == auth.KindServer {
		return nil
	}
	teams, err := s.userTeamsGate(ctx, owner.CustomerID, routing.Caller{
		UserID: owner.UserID, Verified: owner.UserID != "" && owner.Kind.Verified(),
	})
	if err != nil || !teams.Checked() {
		return err
	}
	_, err = s.configOpenedWith(ctx, owner.CustomerID, configID, teams)
	return err
}
