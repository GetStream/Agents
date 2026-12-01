package api

import (
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
)

type APIErrorDelegatesSuite struct {
	suite.Suite
}

func TestAPIErrorDelegatesSuite(t *testing.T) {
	suite.Run(t, new(APIErrorDelegatesSuite))
}

// A delegate that calls another constructor, or swaps its arguments, would answer with the wrong status or text.
func (s *APIErrorDelegatesSuite) TestEveryConstructorBuildsTheFailureOfItsApierrName() {
	s.Equal(apierr.New(ErrorTypeGone, "x"), newAPIError(ErrorTypeGone, "x"))
	s.Equal(apierr.InvalidRequest("x"), invalidRequest("x"))
	s.Equal(apierr.Unauthenticated("x"), unauthenticated("x"))
	s.Equal(apierr.Forbidden("x"), forbidden("x"))
	s.Equal(apierr.PaymentRequired("c", "x"), paymentRequired("c", "x"))
	s.Equal(apierr.NotFound("x"), notFound("x"))
	s.Equal(apierr.Conflict("x"), conflict("x"))
	s.Equal(apierr.Gone("x"), gone("x"))
	s.Equal(apierr.PayloadTooLarge("x"), payloadTooLarge("x"))
	s.Equal(apierr.RateLimited("x"), rateLimited("x"))
	s.Equal(apierr.Unavailable("x"), unavailable("x"))
	s.Equal(apierr.NotConfigured("x"), notConfigured("x"))
	s.Equal(apierr.ToolNotConfigured(errors.New("x")), toolNotConfigured(errors.New("x")))
	s.Equal(apierr.InvalidTimezone("x"), invalidTimezone("x"))
	s.Equal(apierr.Internal(), internalError())
	s.Equal(apierr.StatusError(http.StatusConflict, "x"), statusError(http.StatusConflict, "x"))
}

// Swapped arguments would answer every store failure as a missing resource, or a missing one as a 500.
func (s *APIErrorDelegatesSuite) TestUnknownOrAnswersOnlyTheMissingRowAsUnknown() {
	missing, other := errors.New("store: no such row"), errors.New("dial tcp 10.0.0.7")

	s.Equal(errUnknownConfig, unknownOr(missing, missing, errUnknownConfig))
	s.Equal(other, unknownOr(other, missing, errUnknownConfig))
}

// A value pointed at another apierr value would answer an operation with that failure's text.
func (s *APIErrorDelegatesSuite) TestEverySharedFailureIsTheApierrValueOfItsName() {
	s.Equal(apierr.ErrMissingCustomer, errMissingCustomer)
	s.Equal(apierr.ErrNoConfigs, errNoConfigs)
	s.Equal(apierr.ErrUnknownConfig, errUnknownConfig)
	s.Equal(apierr.ErrNoSessions, errNoSessions)
	s.Equal(apierr.ErrUnknownSession, errUnknownSession)
	s.Equal(apierr.ErrTeamsUnreadable, errTeamsUnreadable)
	s.Equal(apierr.ErrNoChorusASR, errNoChorusASR)
	s.Equal(apierr.ErrEndOfTurn, errEndOfTurn)
	s.Equal(apierr.ErrCallWithoutVoice, errCallWithoutVoice)
	s.Equal(apierr.ErrCallWithPhone, errCallWithPhone)
	s.Equal(apierr.ErrCallInAnotherApp, errCallInAnotherApp)
	s.Equal(apierr.ErrCallInSharedApp, errCallInSharedApp)
	s.Equal(apierr.ErrProviderKeyUnavailable, errProviderKeyUnavailable)
	s.Equal(apierr.ErrCallUnchecked, errCallUnchecked)
	s.Equal(apierr.ErrNoMemory, errNoMemory)
}

// A code pointed at another apierr code would be sent in its place.
func (s *APIErrorDelegatesSuite) TestEveryCodeIsTheApierrCodeOfItsName() {
	s.Equal(apierr.CodeNotConfigured, codeNotConfigured)
	s.Equal(apierr.CodeAgentConfigNotFound, codeAgentConfigNotFound)
	s.Equal(apierr.CodeSessionNotFound, codeSessionNotFound)
	s.Equal(apierr.CodeInvalidTimezone, codeInvalidTimezone)
	s.Equal(apierr.CodeCallUnanswered, codeCallUnanswered)
	s.Equal(apierr.CodeAccountSuspended, codeAccountSuspended)
	s.Equal(apierr.CodeInsufficientCredits, codeInsufficientCredits)
	s.Equal(apierr.CodeTopUpRequired, codeTopUpRequired)
	s.Equal(apierr.CodeSystemLimitReached, codeSystemLimitReached)
	s.Equal(apierr.CodeSpendLimitReached, codeSpendLimitReached)
	s.Equal(apierr.CodeUserLimitReached, codeUserLimitReached)
	s.Equal(apierr.CodeSpendCheckUnavailable, codeSpendCheckUnavailable)
}
