package api

import (
	"context"
)

// deleteSession deletes one of the caller's sessions and what it remembered, as deleteSession
// answers it.
func (s *Server) deleteSession(ctx context.Context, id string) error {
	if _, failure := s.storedOrLiveSession(ctx, id); failure != nil {
		return failure
	}
	if err := s.sessions.Delete(ctx, id, OwnerFrom(ctx)); err != nil {
		return memoryFailure(ctx, err, errSessionKept)
	}
	return nil
}
