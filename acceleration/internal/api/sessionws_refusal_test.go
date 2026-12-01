package api

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/policy"
)

// RefusalTextSuite covers what a frame of the session socket says of a refusal (refusalText).
type RefusalTextSuite struct {
	suite.Suite
}

func TestRefusalTextSuite(t *testing.T) {
	suite.Run(t, new(RefusalTextSuite))
}

// A refusal with headers is a moneyAnswer, which embeds the APIError rather than being one. A match
// that misses it tells the caller only that something went wrong.
func (s *RefusalTextSuite) TestRefusalTextReturnsTheMessageOfARefusalWithHeaders() {
	s.Require().IsType(moneyAnswer{}, refusedRequest(policy.ErrSpendCheckUnavailable))

	s.Equal("could not share spend with the other routers; retry shortly", refusalText(policy.ErrSpendCheckUnavailable))
}

// A match that finds only a type embedding an APIError would tell the caller only that something went wrong.
func (s *RefusalTextSuite) TestRefusalTextReturnsTheMessageOfAPlainRefusal() {
	s.Require().IsType(APIError{}, refusedRequest(policy.ErrNoCredits))

	s.Equal("no credit left", refusalText(policy.ErrNoCredits))
}
