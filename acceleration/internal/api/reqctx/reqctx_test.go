package reqctx

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/auth"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
)

type ReqCtxSuite struct {
	suite.Suite
}

func TestReqCtxSuite(t *testing.T) {
	suite.Run(t, new(ReqCtxSuite))
}

// It catches an empty identity, instead of none, for a request with no customer. A controller would then
// read and write the rows of the app named "".
func (s *ReqCtxSuite) TestIdentityFromIsNilWhenCustomerIsMissingOrEmpty() {
	ctx := WithServerSide(WithKind(s.T().Context(), auth.KindServer), true)
	s.Nil(IdentityFrom(ctx))
	s.Nil(IdentityFrom(WithCustomer(ctx, "")))
}

// It catches a setter and a reader that use different keys, and a field that IdentityFrom does not fill.
func (s *ReqCtxSuite) TestIdentityFromReadsAllRequestIdentityFields() {
	caller := routing.Caller{UserID: "jane", IP: "192.0.2.1", Verified: true}
	ctx := WithOrganization(WithRequestID(s.T().Context(), "req-1"), "org-1")
	ctx = WithCustomer(ctx, "acme")
	ctx = WithServerSide(ctx, true)
	ctx = WithKind(ctx, auth.KindGuest)
	ctx = routing.WithCaller(ctx, caller)

	s.Equal(&Identity{
		OrganizationID: "org-1",
		AppID:          "acme",
		Caller:         caller,
		Kind:           auth.KindGuest,
		ServerSide:     true,
	}, IdentityFrom(ctx))
}

// It catches a field WithIdentity drops or writes under the wrong key, so callers reading either
// IdentityFrom or an individual ...From function would miss it.
func (s *ReqCtxSuite) TestWithIdentityRoundTripsThroughIdentityFromAndIndividualReaders() {
	expected := Identity{
		OrganizationID: "org-1",
		AppID:          "acme",
		Caller:         routing.Caller{UserID: "jane", IP: "192.0.2.1", ServerSide: true, Verified: true, Guest: true},
		Kind:           auth.KindGuest,
		ServerSide:     true,
	}

	ctx := WithIdentity(s.T().Context(), expected)

	s.Equal(&expected, IdentityFrom(ctx))
	s.Equal(expected.OrganizationID, OrganizationFrom(ctx))
	customer, ok := CustomerFrom(ctx)
	s.True(ok)
	s.Equal(expected.AppID, customer)
	s.Equal(expected.Caller, CallerFrom(ctx))
	caller, callerOK := routing.CallerFrom(ctx)
	s.True(callerOK)
	s.Equal(expected.Caller, caller)
	s.Equal(expected.Kind, KindFrom(ctx))
	s.True(ServerSideFrom(ctx))
}

// It catches a zero field in a replacement Identity leaking the parent context's value, and an
// empty AppID surviving as a non-nil identity.
func (s *ReqCtxSuite) TestWithIdentityOverwritesEveryFieldOfAParentIdentity() {
	parent := WithIdentity(s.T().Context(), Identity{
		OrganizationID: "old-org",
		AppID:          "old-app",
		Caller:         routing.Caller{UserID: "jane", IP: "192.0.2.1", Verified: true},
		Kind:           auth.KindGuest,
		ServerSide:     true,
	})

	replaced := WithIdentity(parent, Identity{AppID: "new-app"})
	s.Equal(&Identity{AppID: "new-app"}, IdentityFrom(replaced))

	cleared := WithIdentity(parent, Identity{})
	s.Nil(IdentityFrom(cleared))
	s.Empty(OrganizationFrom(cleared))
	s.Zero(CallerFrom(cleared))
	s.Empty(KindFrom(cleared))
	s.False(ServerSideFrom(cleared))
}

// It catches a setter that ignores its argument, so an end user's device would pass for the customer's backend.
func (s *ReqCtxSuite) TestServerSideFromReadsBackFalse() {
	ctx := WithServerSide(WithCustomer(s.T().Context(), "acme"), true)
	ctx = WithServerSide(ctx, false)

	s.False(ServerSideFrom(ctx))
	s.False(IdentityFrom(ctx).ServerSide)
}

// It catches a request id that is stored under one key and read under another.
func (s *ReqCtxSuite) TestRequestIDFromRoundTrips() {
	s.Empty(RequestIDFrom(s.T().Context()))
	ctx := WithOrganization(WithCustomer(WithRequestID(s.T().Context(), "req-1"), "acme"), "org-1")
	s.Equal("req-1", RequestIDFrom(ctx))
}

// It catches an organization that shares a key with the customer or the request id, so that one overwrites the other.
func (s *ReqCtxSuite) TestOrganizationFromRoundTripsIndependently() {
	s.Empty(OrganizationFrom(WithRequestID(WithCustomer(s.T().Context(), "acme"), "req-1")))
	ctx := WithRequestID(WithCustomer(WithOrganization(s.T().Context(), "org-1"), "acme"), "req-1")
	s.Equal("org-1", OrganizationFrom(ctx))
	customer, ok := CustomerFrom(ctx)
	s.True(ok)
	s.Equal("acme", customer)
}

func (s *ReqCtxSuite) TestIdentityAuthHelpers() {
	authed := Identity{AppID: "acme", Caller: routing.Caller{UserID: "u1"}, Kind: auth.KindAuthenticated}
	s.True(authed.IsEndUser())
	uid, ukind, ok := authed.VerifiedUser()
	s.True(ok)
	s.Equal("u1", uid)
	s.Equal("authenticated", ukind)

	guest := Identity{AppID: "acme", Caller: routing.Caller{UserID: "g1"}, Kind: auth.KindGuest}
	s.True(guest.IsEndUser())
	uid, ukind, ok = guest.VerifiedUser()
	s.True(ok)
	s.Equal("g1", uid)
	s.Equal("guest", ukind)

	server := Identity{AppID: "acme", Caller: routing.Caller{UserID: "u1"}, Kind: auth.KindServer, ServerSide: true}
	s.False(server.IsEndUser())
	uid, ukind, ok = server.VerifiedUser()
	s.True(ok)
	s.Equal("u1", uid)
	s.Equal("authenticated", ukind)

	anon := Identity{AppID: "acme", Caller: routing.Caller{UserID: "a1"}, Kind: auth.KindAnonymous}
	s.False(anon.IsEndUser())
	_, _, ok = anon.VerifiedUser()
	s.False(ok)

	emptyUser := Identity{AppID: "acme", Kind: auth.KindAuthenticated}
	_, _, ok = emptyUser.VerifiedUser()
	s.False(ok)
}

// It catches a device's user id taken as the user a backend acts for.
func (s *ReqCtxSuite) TestActingUserFromIsTheCallerOfAServerSideRequestOnly() {
	ctx := routing.WithCaller(s.T().Context(), routing.Caller{UserID: "jane"})

	s.Equal("jane", ActingUserFrom(WithServerSide(ctx, true)))
	s.Empty(ActingUserFrom(WithServerSide(ctx, false)))
}
