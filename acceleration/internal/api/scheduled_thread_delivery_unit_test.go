package api

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/channelbridge"
	"github.com/GetStream/Vision-Agents/acceleration/internal/dlc"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// ReplyFailureKindSuite covers the word the log gets when a scheduled task's template went out
// and its reply did not.
type ReplyFailureKindSuite struct {
	suite.Suite
}

func TestReplyFailureKindSuite(t *testing.T) {
	suite.Run(t, new(ReplyFailureKindSuite))
}

// TestASpentKeyLimitIsLoggedAsUnpaidWithoutTheKey catches the error's text back in the log: a
// limit's refusal names the API key whose limit is spent.
func (s *ReplyFailureKindSuite) TestASpentKeyLimitIsLoggedAsUnpaidWithoutTheKey() {
	err := stack.Wrap(fmt.Errorf("%w: the day limit of $1.00 on every key of app 1 is spent for key made-up-key",
		dlc.ErrUnpaid))

	s.Equal("unpaid", replyFailureKind(err))
}

// TestAGoneThreadOrLineIsLoggedUnderTheReasonTheRunRecords catches a missing case, which would
// log every failure as delivery_failed.
func (s *ReplyFailureKindSuite) TestAGoneThreadOrLineIsLoggedUnderTheReasonTheRunRecords() {
	s.Equal("thread_gone", replyFailureKind(stack.Wrap(store.ErrNoChannelThread)))
	s.Equal("connection_removed", replyFailureKind(stack.Wrap(store.ErrNoConnectorConnection)))
}

// TestAPersonTheLineMayNotReachIsLoggedAsUnreachable catches the opt-out or the sandbox's hold
// logged as a failure of the router.
func (s *ReplyFailureKindSuite) TestAPersonTheLineMayNotReachIsLoggedAsUnreachable() {
	s.Equal("channel_unreachable", replyFailureKind(stack.Wrap(channelbridge.ErrOptedOut)))
	s.Equal("channel_unreachable", replyFailureKind(stack.Wrap(channelbridge.ErrHeldBack)))
}

// TestATierLimitIsLoggedAsOneThoughTheBridgeHeldTheReplyBack catches the held-back case read
// first: the bridge wraps a tier limit's refusal in ErrHeldBack, as gateRefusal does.
func (s *ReplyFailureKindSuite) TestATierLimitIsLoggedAsOneThoughTheBridgeHeldTheReplyBack() {
	err := fmt.Errorf("%w: %w", channelbridge.ErrHeldBack, dlc.NewRefusal("per_day"))

	s.Equal("tier_limit_reached", replyFailureKind(err))
}

// TestAnyOtherFailureIsLoggedAsDeliveryFailed catches an unknown error logged as one of the
// refusals above.
func (s *ReplyFailureKindSuite) TestAnyOtherFailureIsLoggedAsDeliveryFailed() {
	s.Equal("delivery_failed", replyFailureKind(stack.Wrap(errors.New("whatsapp answered 500"))))
}
