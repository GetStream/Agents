package api

import (
	"context"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/fielderr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reqctx"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reservedid"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/returnurl"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
)

type ValidationDelegatesSuite struct {
	suite.Suite
	prefix huma.PathBuffer
}

func TestValidationDelegatesSuite(t *testing.T) {
	suite.Run(t, new(ValidationDelegatesSuite))
}

func (s *ValidationDelegatesSuite) SetupTest() {
	s.prefix = huma.PathBuffer{}
	s.prefix.Push("body")
}

// A delegate that swaps its arguments would locate the refusal at the wrong field or answer with the wrong text.
func (s *ValidationDelegatesSuite) TestEveryFieldRefusalIsTheFielderrOneOfItsName() {
	s.Equal(fielderr.Invalid(&s.prefix, "name", "is wrong", "sent"), invalid(&s.prefix, "name", "is wrong", "sent"))
	s.Equal(fielderr.Blank(&s.prefix, "name", "  ", "is blank"), blankProblem(&s.prefix, "name", "  ", "is blank"))
	s.Nil(blankProblem(&s.prefix, "name", "text", "is blank"))

	first, second := invalid(&s.prefix, "a", "is wrong", nil), invalid(&s.prefix, "b", "is wrong", nil)
	s.Equal(fielderr.List(first, nil, second), problems(first, nil, second))
}

// A delegate pointed at another rule would let a reserved user id through, or refuse an ordinary one.
func (s *ValidationDelegatesSuite) TestEveryReservedUserIDRuleIsTheReservedidOneOfItsName() {
	s.Equal(reservedid.Prefix, reservedUserIDPrefix)
	s.Equal(reservedid.Switch, reservedIDsSwitch)
	s.Equal(fielderr.Invalid(&s.prefix, "user_id", "may not start with !: Stream keeps those user ids for itself", "!anon"),
		reservedUserIDProblem(&s.prefix, "user_id", "!anon"))

	failure, refused := reservedid.Refuse("user_id", "!anon")
	s.Require().True(refused)
	s.Equal(failure, s.refusal(refuseReservedUserID("user_id", "!anon")))

	app := "delegates-" + s.T().Name()
	s.T().Cleanup(reservedid.Switch.EnableForApp(app))
	ctx := reqctx.WithCustomer(reqctx.WithServerSide(context.Background(), true), app)
	ctx = routing.WithCaller(ctx, routing.Caller{UserID: "!anon", ServerSide: true})

	s.True(reservedIDsApply(ctx, "CreateSession"))
	s.Equal(s.refusal(reservedid.RefuseNewly(ctx, "CreateSession", "user_id", "!anon")),
		s.refusal(refuseReservedNewly(ctx, "CreateSession", "user_id", "!anon")))
	s.Equal(s.refusal(reservedid.RefuseActingFor(ctx, "CreateSession")),
		s.refusal(refuseReservedActingFor(ctx, "CreateSession")))
}

// A delegate that checked another rule would take a return_url a consent cannot go back to.
func (s *ValidationDelegatesSuite) TestCheckReturnURLIsTheReturnurlCheck() {
	s.EqualError(checkReturnURL("http://example.com/done"), returnurl.Check("http://example.com/done").Error())
	s.NoError(checkReturnURL("https://example.com/done"))
}

// refusal is the failure of a rule that refused, and fails the test when the rule let the request through.
func (s *ValidationDelegatesSuite) refusal(failure APIError, refused bool) APIError {
	s.Require().True(refused)
	return failure
}
