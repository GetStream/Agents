package policy_test

import (
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/refusal"
	"github.com/GetStream/Vision-Agents/acceleration/internal/policy"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
	"github.com/GetStream/Vision-Agents/acceleration/internal/usage"
)

type RetryAfterSuite struct {
	suite.Suite
}

func TestRetryAfterSuite(t *testing.T) {
	suite.Run(t, new(RetryAfterSuite))
}

// A Retry-After rounded down has the client ask again before the window ends, and one of zero or less is no wait at all.
func (s *RetryAfterSuite) TestASpentUserLimitIsAskedAgainOnceItsWindowEnded() {
	for _, row := range []struct {
		resets time.Duration
		wait   string
	}{{-time.Hour, "1"}, {0, "1"}, {400 * time.Millisecond, "1"}, {90500 * time.Millisecond, "91"}} {
		err := policy.LimitRefusal(store.Limit{Interval: usage.Daily}, usage.SubjectRef{Subject: usage.SubjectUser, UserID: "u"}, time.Now().Add(row.resets))
		s.Equal(http.Header{"Retry-After": {row.wait}}, refusal.MoneyHeaders(fmt.Errorf("outer: %w", err)), row.resets)
	}
	app := policy.LimitRefusal(store.Limit{Interval: usage.Daily}, usage.SubjectRef{Subject: usage.SubjectApp}, time.Now().Add(time.Hour))
	s.Nil(refusal.MoneyHeaders(app), "only a user's spent limit is worth asking again on its own")
	both := errors.Join(policy.LimitRefusal(store.Limit{Interval: usage.Daily}, usage.SubjectRef{Subject: usage.SubjectUser}, time.Now().Add(time.Hour)), policy.ErrSpendCheckUnavailable)
	s.Equal(http.Header{"Retry-After": {"5"}}, refusal.MoneyHeaders(both))
}
