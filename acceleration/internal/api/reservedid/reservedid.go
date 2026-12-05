// Package reservedid refuses the user ids Stream keeps for itself, such as anonymous users', where a request names
// one. Package api and the payload packages both call it, so the rule has one home.
package reservedid

import (
	"context"
	"strings"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reqctx"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/validation/field"
	"github.com/GetStream/Vision-Agents/acceleration/internal/auth"
	"github.com/GetStream/Vision-Agents/acceleration/internal/transitional"
)

// Prefix starts the user ids Stream keeps for itself, such as anonymous users'.
const Prefix = "!"

// Refuse refuses a user id that Stream keeps for itself. name is the field the id came in, and the error names it.
//
// Why: the router acts as the ids it is handed with the app's own credentials. Chat refuses
// storing a reserved id on its own writes, but not the token the router signs locally or the
// call it joins, so the router checks them where they come in.
func Refuse(name, userID string) (apierr.APIError, bool) {
	if Reserved(userID) {
		return apierr.InvalidRequest(name + " " + message), true
	}
	return apierr.APIError{}, false
}

const message = "may not start with " + Prefix + ": Stream keeps those user ids for itself"

// Reserved reports whether userID is one Stream keeps for itself.
func Reserved(userID string) bool {
	return strings.HasPrefix(strings.TrimSpace(userID), Prefix)
}

// Check is Refuse for a request's Validate: returns the field error when userID
// starts with Prefix, or nil.
func Check(name, userID string) *field.Error {
	if !Reserved(userID) {
		return nil
	}
	return field.Invalid(name, message, userID)
}

// RefuseActingFor refuses a backend's session, run, task or connection made for a user
// id Stream keeps for itself, named in X-Stream-User-Id or ?user_id=. The router stores what it
// writes under that id and acts as it in Chat.
//
// Why: the Chat proxy refuses such an id, but the router is reachable by other ways too. Reads
// and deletes are left open, so what is already kept under the id stays readable and erasable.
// A device's id comes from its verified token, which the proxy has already held to Chat's rules.
func RefuseActingFor(ctx context.Context, endpoint string) (apierr.APIError, bool) {
	if !reqctx.ServerSideFrom(ctx) {
		return apierr.APIError{}, false
	}
	return refuseNewly(ctx, endpoint, "the user acted for ("+auth.UserHeader+" or ?"+auth.UserParam+"=)",
		reqctx.CallerFrom(ctx).UserID)
}

// Switch turns on refusing a reserved user id in the places CHA-7277 added: the
// acting-for id, a guest's id and a call id that becomes the agent id. Off, such a request is
// let through as before and counted (transitional.Switch).
var Switch = transitional.Switch{
	Name: "security.cha7277.reserved_user_ids",
	Env:  "ROUTER_SECURITY_CHA7277_RESERVED_USER_IDS",
}

// refuseNewly is Refuse for the places Switch covers: a
// reserved id is counted, and refused only while the switch is on.
func refuseNewly(ctx context.Context, endpoint, name, userID string) (apierr.APIError, bool) {
	failure, refused := Refuse(name, userID)
	if !refused || !Applies(ctx, endpoint) {
		return apierr.APIError{}, false
	}
	return failure, true
}

// Applies is whether a reserved id is refused to the caller of endpoint, which
// Switch decides, and counts when it is not.
func Applies(ctx context.Context, endpoint string) bool {
	customer, _ := reqctx.CustomerFrom(ctx)
	return Switch.Applies(customer, endpoint)
}
