package api

import (
	"context"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/endpoint"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/guests/controller"
)

// guestDeps gives the guest controllers what they need from the Server.
type guestDeps struct {
	server *Server
}

var _ controller.Deps = guestDeps{}

func (d guestDeps) Identity(ctx context.Context) (endpoint.Identity, error) {
	return sessionDeps(d).Identity(ctx)
}

func (d guestDeps) CreateGuest(ctx context.Context, request *GuestUserRequest) (GuestUser, error) {
	created, err := d.server.createGuestUser(ctx, &createGuestUserRequest{Body: request})
	if err != nil {
		return GuestUser{}, err
	}
	return created.Body, nil
}

func (d guestDeps) ClaimGuest(ctx context.Context, request ClaimGuestRequest) (ClaimGuestResult, error) {
	claimed, err := d.server.claimGuestUser(ctx, &claimGuestUserRequest{Body: request})
	if err != nil {
		return ClaimGuestResult{}, err
	}
	return claimed.Body, nil
}
