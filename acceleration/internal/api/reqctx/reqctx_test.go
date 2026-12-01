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

	s.Equal(&Identity{AppID: "acme", Caller: caller, Kind: auth.KindGuest, ServerSide: true}, IdentityFrom(ctx))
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
