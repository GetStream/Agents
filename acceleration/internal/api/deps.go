package api

import "github.com/GetStream/Vision-Agents/acceleration/internal/api/deps"

// deps is what this server's controllers run on.
func (s *Server) deps() deps.Deps {
	return deps.Deps{
		SessionManager:   s.sessions,
		Database:         s.store,
		StreamClients:    s.stream,
		AudioFloorClient: s.audioFloor,
		UserTeams:        s.userTeams,
		Log:              s.logger,
	}
}
