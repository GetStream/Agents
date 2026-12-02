// Package payload defines the wire request and response shapes for guest operations.
package payload

import (
	"time"

	"github.com/danielgtaylor/huma/v2"
)

// CreateGuestInput is the createGuestUser request. The body may be left out: a new guest
// needs nothing.
type CreateGuestInput struct {
	Body *GuestUserRequest
}

// CreateGuestOutput is the createGuestUser response.
type CreateGuestOutput struct {
	Body GuestUser
}

// ClaimGuestInput is the claimGuestUser request.
type ClaimGuestInput struct {
	Body ClaimGuestRequest
}

// ClaimGuestOutput is the claimGuestUser response.
type ClaimGuestOutput struct {
	Body ClaimGuestResult
}

// ClaimGuestRequest is the ClaimGuestRequest schema.
type ClaimGuestRequest struct {
	GuestId string `json:"guest_id"`
	UserId  string `json:"user_id" doc:"The account the guest turned out to be."`
}

// ClaimGuestResult is the ClaimGuestResult schema.
type ClaimGuestResult struct {
	GuestId       string `json:"guest_id"`
	SessionsMoved int    `json:"sessions_moved" doc:"How many conversations moved onto the account."`
	UserId        string `json:"user_id"`
}

func (*ClaimGuestResult) TransformSchema(_ huma.Registry, schema *huma.Schema) *huma.Schema {
	schema.Properties["sessions_moved"].Format = ""
	return schema
}

// GuestUser is the GuestUser schema.
type GuestUser struct {
	Custom    *map[string]interface{} `json:"custom,omitempty"`
	ExpiresAt *time.Time              `json:"expires_at,omitempty" doc:"When the token stops working. A guest coming back after it asks for another."`
	Id        string                  `json:"id"`
	Name      *string                 `json:"name,omitempty"`
	// Sent only to whoever proved they are this guest; never readable afterwards.
	RefreshSecret *string `json:"refresh_secret,omitempty" doc:"What this guest sends back, with their id, to be given a fresh token once this one has expired. Keep it where the token is kept. It works once: every answer to it carries the next one, so store it each time. It stops working 30 days after it was handed out, and once an already spent one is presented again, which clears the guest's secrets. Absent where the deployment records no guests, and from a refresh made with the guest's own token while they already hold one, which keeps working."`
	Token         string  `json:"token" doc:"A Stream user token for this guest, which is what the chat and video SDKs connect with. It carries role guest, so an app that has turned guests off refuses it."`
}

// GuestUserRequest is the GuestUserRequest schema.
type GuestUserRequest struct {
	Custom        *map[string]interface{} `json:"custom,omitempty"`
	Id            *string                 `json:"id,omitempty" doc:"A guest coming back, to be given a fresh token as the same guest. Only honoured for a caller that proves it is that guest: the app's backend, the guest's own still-valid token, or the refresh_secret they were last handed. Any other caller is minted a new guest, as if no id had been sent, because a guest id is no secret: it is the author of their messages. Omitted mints a new guest."`
	Name          *string                 `json:"name,omitempty" doc:"What to call a new guest, for a transcript a person reads later. A guest coming back keeps their name unless the app's backend renames them."`
	RefreshSecret *string                 `json:"refresh_secret,omitempty" doc:"The refresh_secret this guest was last handed, sent with their id once their token has expired. Spent by being used. One that is wrong, already spent or handed out more than 30 days ago mints a new guest instead."`
}
