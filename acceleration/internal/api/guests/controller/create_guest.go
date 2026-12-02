package controller

import (
	"context"
	"net/http"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/endpoint"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/guests/payload"
)

// CreateGuest mints a guest so somebody can talk to an agent before signing up.
type CreateGuest struct {
	Deps Deps
}

var _ endpoint.Controller[*payload.CreateGuestInput, *payload.CreateGuestOutput] = CreateGuest{}

func (CreateGuest) Spec() endpoint.Spec {
	return endpoint.Spec{
		Name:    "createGuestUser",
		Summary: "Mint a guest so somebody can talk to an agent before signing up",
		Description: "Returns a user id and a Stream token with role guest, which is what the chat and video " +
			"SDKs connect with, and a refresh_secret to come back with once it has expired. From the " +
			"router's point of view a guest is an ordinary end user whose name is worth less: their " +
			"sessions are their own and nobody else's, but a guest id is not evidence of who anybody " +
			"is, so a guest cannot be handed another guest's conversations by naming their id. A token " +
			"for an existing guest goes only to the app's backend, to the guest's own still-valid " +
			"token, or to the refresh_secret the guest was last handed; any other caller naming an id " +
			"is minted a new guest.\n" +
			"Open to a page on purpose. A guest that a backend had to mint is a guest every " +
			"anonymous visitor costs a round trip through the customer's own servers, which is " +
			"exactly the integration this is meant to remove. An app that has turned guests off " +
			"refuses it, and so does a suspended organization. One address may mint 60 new guests " +
			"of an app an hour, an IPv6 address counted by its /64; the app's backend is not counted.",
		Status:            http.StatusCreated,
		StatusDescription: "The guest and a token for them",
		Access:            endpoint.AccessClientAccessible,
		Errors: map[int]string{
			http.StatusBadRequest:      "",
			http.StatusUnauthorized:    "",
			http.StatusForbidden:       "This app does not admit guests, or its organization is suspended",
			http.StatusTooManyRequests: "This address, or its IPv6 /64, has minted as many guests of this app as it may this hour: retry after Retry-After",
		},
	}
}

func (c CreateGuest) Handle(ctx context.Context, in *payload.CreateGuestInput) (*payload.CreateGuestOutput, error) {
	guest, err := c.Deps.CreateGuest(ctx, in.Body)
	if err != nil {
		return nil, err
	}
	return &payload.CreateGuestOutput{Body: guest}, nil
}
