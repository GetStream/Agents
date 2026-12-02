package controller

import (
	"context"
	"net/http"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/endpoint"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/guests/payload"
)

// ClaimGuest moves a guest's conversations onto the account they turned out to be.
type ClaimGuest struct {
	Deps Deps
}

var _ endpoint.Controller[*payload.ClaimGuestInput, *payload.ClaimGuestOutput] = ClaimGuest{}

func (ClaimGuest) Spec() endpoint.Spec {
	return endpoint.Spec{
		Name:    "claimGuestUser",
		Summary: "Move a guest's conversations onto the account they turned out to be",
		Description: "For somebody who talked to an agent and then signed up. Their sessions are rewritten to " +
			"the real user and the guest is marked claimed, in one transaction: a guest marked " +
			"claimed whose sessions still say the guest owns them is a person who signed up and lost " +
			"their history, and sessions moved without the guest being marked is a guest that can be " +
			"claimed again, by somebody else.\n" +
			"Server-side only, and the one operation here that most needs to be. Only the customer's " +
			"own backend knows that a given guest is a given account -- it is the thing that just " +
			"authenticated them. A page allowed to ask this could claim anybody's conversations by " +
			"guessing a guest id, which is the whole attack.\n" +
			"A guest another account already claimed is refused. The same claim sent again finishes " +
			"whatever the first left undone, and moves nothing twice.",
		StatusDescription: "The conversations were moved",
		Access:            endpoint.AccessServerOnly,
		Errors: map[int]string{
			http.StatusBadRequest:   "",
			http.StatusUnauthorized: "",
			http.StatusForbidden:    "",
			http.StatusNotFound:     "",
			http.StatusConflict:     "That guest was already claimed",
		},
	}
}

func (c ClaimGuest) Handle(ctx context.Context, in *payload.ClaimGuestInput) (*payload.ClaimGuestOutput, error) {
	claimed, err := c.Deps.ClaimGuest(ctx, in.Body)
	if err != nil {
		return nil, err
	}
	return &payload.ClaimGuestOutput{Body: claimed}, nil
}
