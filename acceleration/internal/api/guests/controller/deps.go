// Package controller implements the guest operations.
package controller

import (
	"context"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/endpoint"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/guests/payload"
)

// Deps is what the guest controllers need from the router. When a method returns an error,
// the controller answers the request with it.
//
// Like the session controllers' Deps, it is a migration adapter that detaches the controllers
// from api.Server while the guest logic still lives there; it is not the pattern for new
// controllers.
type Deps interface {
	// Identity returns an error when the request names no customer.
	Identity(ctx context.Context) (endpoint.Identity, error)
	// CreateGuest mints a new guest, or a fresh token for a returning one the caller proves it
	// is, as createGuestUser answers it.
	CreateGuest(ctx context.Context, request *payload.GuestUserRequest) (payload.GuestUser, error)
	// ClaimGuest moves a guest's conversations onto the account it turned out to be.
	ClaimGuest(ctx context.Context, request payload.ClaimGuestRequest) (payload.ClaimGuestResult, error)
}
