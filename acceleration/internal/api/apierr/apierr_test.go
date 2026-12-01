package apierr

import (
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/suite"
)

type APIErrSuite struct {
	suite.Suite
}

func TestAPIErrSuite(t *testing.T) {
	suite.Run(t, new(APIErrSuite))
}

func (s *APIErrSuite) TestEveryErrorTypeIsAnsweredWithItsOwnStatus() {
	statuses := map[int]ErrorType{}
	for _, known := range errorTypes {
		failure := APIError{Type: known.errorType, Message: "x"}
		s.Require().Equal(known.status, failure.Status(), known.errorType)
		s.Require().NotContains(statuses, failure.Status(), "two types answer %d", failure.Status())
		statuses[failure.Status()] = known.errorType
	}
	s.Require().Equal(http.StatusInternalServerError, APIError{Type: "made_up"}.Status())
}

// A type that is answered with another type's code would send a client down the wrong branch.
func (s *APIErrSuite) TestATypeHasItsOwnCode() {
	s.Equal("unauthenticated", New(ErrorTypeAuthentication, "x").Code)
	s.Equal("timeout", New(ErrorTypeTimeout, "x").Code)
	s.Empty(New("made_up", "x").Code)
}

// A status that gets another status's type would be answered with that other status.
func (s *APIErrSuite) TestAStatusHasTheTypeAnsweredWithIt() {
	s.Equal(ErrorTypeNotAcceptable, StatusError(http.StatusNotAcceptable, "x").Type)
	s.Equal(ErrorTypeInvalidRequest, StatusError(http.StatusTeapot, "x").Type, "no type is answered with a 418")
}

type failureWithHeaders struct {
	APIError
	headers http.Header
}

// A match on the APIError type alone would miss a type that embeds it.
func (s *APIErrSuite) TestOfReturnsTheFailureATypeEmbeds() {
	failure := APIError{Type: ErrorTypeRateLimited, Code: "user_limit_reached", Message: "spent"}

	plain, ok := Of(failure)
	s.True(ok)
	s.Equal(failure, plain)

	embedded, ok := Of(failureWithHeaders{APIError: failure, headers: http.Header{"Retry-After": {"5"}}})
	s.True(ok)
	s.Equal(failure, embedded)
}

// A match on any error would send a caller the text of a failure that is not its own.
func (s *APIErrSuite) TestOfReturnsFalseForAnythingElse() {
	for _, other := range []any{nil, errors.New("dial tcp 10.0.0.7"), struct{ Code string }{"x"}} {
		failure, ok := Of(other)
		s.False(ok, "%v", other)
		s.Empty(failure)
	}
}
