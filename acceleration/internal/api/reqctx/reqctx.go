// Package reqctx holds who a request is from, as internal/api put it on the context.
package reqctx

import (
	"context"

	"github.com/GetStream/Vision-Agents/acceleration/internal/auth"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
)

// customerKey holds the customer identifier extracted from the request.
type customerKey struct{}

// organizationKey holds the organization the customer belongs to, which is what a
// rate limit and a bill are counted against.
type organizationKey struct{}

// serverSideKey holds whether the caller is a process the customer runs.
type serverSideKey struct{}

// kindKey holds what sort of caller it is, which is what qualifies the end user's
// name when one person's sessions are kept from another's.
type kindKey struct{}

// requestIDKey holds the request's id, which the response header and the log lines name the request by.
type requestIDKey struct{}

// Identity is who made a request: the organization, the app, the end user and the sort of caller.
type Identity struct {
	OrganizationID string
	AppID          string
	Caller         routing.Caller
	Kind           auth.Kind
	ServerSide     bool
}

// IsEndUser reports whether the request came from a verified end-user device (not server-side
// and not anonymous).
func (id Identity) IsEndUser() bool {
	return !id.ServerSide && id.Kind.IsEndUser()
}

// VerifiedUser returns the verified user id and users-table kind ("guest" or "authenticated")
// when the caller is verified and names a user; otherwise ok is false.
func (id Identity) VerifiedUser() (userID, userKind string, ok bool) {
	if id.Caller.UserID == "" {
		return "", "", false
	}
	userKind, ok = id.Kind.UserRecordKind()
	if !ok {
		return "", "", false
	}
	return id.Caller.UserID, userKind, true
}

// WithCustomer sets the customer CustomerFrom reads.
func WithCustomer(ctx context.Context, customerID string) context.Context {
	return context.WithValue(ctx, customerKey{}, customerID)
}

// WithOrganization sets the organization OrganizationFrom reads.
func WithOrganization(ctx context.Context, organizationID string) context.Context {
	return context.WithValue(ctx, organizationKey{}, organizationID)
}

// WithServerSide sets what ServerSideFrom reads.
func WithServerSide(ctx context.Context, serverSide bool) context.Context {
	return context.WithValue(ctx, serverSideKey{}, serverSide)
}

// WithKind sets the kind of caller KindFrom reads.
func WithKind(ctx context.Context, kind auth.Kind) context.Context {
	return context.WithValue(ctx, kindKey{}, kind)
}

// WithRequestID sets the identifier RequestIDFrom reads.
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDKey{}, id)
}

// WithIdentity sets who made the request, which IdentityFrom and the individual
// ...From functions read back.
func WithIdentity(ctx context.Context, identity Identity) context.Context {
	ctx = WithOrganization(ctx, identity.OrganizationID)
	ctx = WithCustomer(ctx, identity.AppID)
	ctx = routing.WithCaller(ctx, identity.Caller)
	ctx = WithKind(ctx, identity.Kind)
	return WithServerSide(ctx, identity.ServerSide)
}

// CustomerFrom returns the customer identifier carried by the request.
func CustomerFrom(ctx context.Context) (string, bool) {
	customerID, ok := ctx.Value(customerKey{}).(string)
	return customerID, ok && customerID != ""
}

// OrganizationFrom returns the organization the request's customer belongs to. It is empty
// in a deployment that names a customer without naming an organization.
func OrganizationFrom(ctx context.Context) string {
	organizationID, _ := ctx.Value(organizationKey{}).(string)
	return organizationID
}

// ServerSideFrom reports whether the request came from a process the customer runs rather
// than from an end user's device.
func ServerSideFrom(ctx context.Context) bool {
	serverSide, _ := ctx.Value(serverSideKey{}).(bool)
	return serverSide
}

// CallerFrom returns the end user the request is for and where they made it from, which is
// what a daily limit is counted against. It is empty for a request nobody authenticated,
// and empty means nothing is counted. A backend acting for a named user has one and is
// still counted nothing, which withQuota decides by asking whether the caller is
// server-side rather than by asking whether there is one.
func CallerFrom(ctx context.Context) routing.Caller {
	caller, _ := routing.CallerFrom(ctx)
	return caller
}

// ActingUserFrom returns the user a server-side caller acts for, and empty for anyone else.
func ActingUserFrom(ctx context.Context) string {
	if !ServerSideFrom(ctx) {
		return ""
	}
	return CallerFrom(ctx).UserID
}

// KindFrom returns what sort of caller made the request.
func KindFrom(ctx context.Context) auth.Kind {
	kind, _ := ctx.Value(kindKey{}).(auth.Kind)
	return kind
}

// RequestIDFrom returns the identifier withRequestID gave the request.
func RequestIDFrom(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}

// IdentityFrom returns who made the request, or nil when the request has no customer.
func IdentityFrom(ctx context.Context) *Identity {
	appID, ok := CustomerFrom(ctx)
	if !ok {
		return nil
	}
	return &Identity{
		OrganizationID: OrganizationFrom(ctx),
		AppID:          appID,
		Caller:         CallerFrom(ctx),
		Kind:           KindFrom(ctx),
		ServerSide:     ServerSideFrom(ctx),
	}
}
