package api

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/dlc"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
)

// TemplateReplyLogSuite covers the reason the log gets when a scheduled task's template went out
// and its reply did not.
type TemplateReplyLogSuite struct {
	suite.Suite
}

func TestTemplateReplyLogSuite(t *testing.T) {
	suite.Run(t, new(TemplateReplyLogSuite))
}

// TestASpentKeyLimitIsLoggedWithoutTheKey catches the error's text back in the log: a limit's
// refusal names the API key whose limit is spent.
func (s *TemplateReplyLogSuite) TestASpentKeyLimitIsLoggedWithoutTheKey() {
	err := stack.Wrap(fmt.Errorf("%w: the day limit of $1.00 on every key of app 1 is spent for key made-up-key",
		dlc.ErrUnpaid))

	s.Equal("delivery_failed", deliveryReason(threadUnreachable(err)))
}
