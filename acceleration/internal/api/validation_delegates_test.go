package api

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/returnurl"
)

type ValidationDelegatesSuite struct {
	suite.Suite
}

func TestValidationDelegatesSuite(t *testing.T) {
	suite.Run(t, new(ValidationDelegatesSuite))
}

// A delegate that checked another rule would take a return_url a consent cannot go back to.
func (s *ValidationDelegatesSuite) TestCheckReturnURLIsTheReturnurlCheck() {
	s.EqualError(checkReturnURL("http://example.com/done"), returnurl.Check("http://example.com/done").Error())
	s.NoError(checkReturnURL("https://example.com/done"))
}
