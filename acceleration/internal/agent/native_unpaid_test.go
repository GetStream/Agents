package agent

import (
	"errors"
	"fmt"
	"log/slog"

	"github.com/GetStream/Vision-Agents/acceleration/internal/policy"
	"github.com/GetStream/Vision-Agents/acceleration/internal/quota"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/sts"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stsrouter"
)

func (s *AgentSuite) TestLoseNativeWriteSkipsRetryOnNonTransientMoneyOrQuotaRefusal() {
	registry := stsrouter.NewRegistry()
	registry.Register("stub", func(routing.Spec) (sts.STS, error) { return newStubSTS(""), nil })
	router, err := stsrouter.New(stsrouter.Options{
		Config: routing.ModalityConfig{
			Providers: []routing.ProviderConfig{{
				Provider:  "stub",
				Model:     "stub-sts",
				Languages: []string{"en"},
			}},
		},
		Registry: registry,
		Logger:   slog.New(slog.DiscardHandler),
	})
	s.Require().NoError(err)
	s.T().Cleanup(router.Close)

	for _, tc := range []struct {
		name      string
		err       error
		wantRetry bool
	}{
		{"no credits", policy.ErrNoCredits, false},
		{"budget spent", policy.ErrBudgetSpent, false},
		{"suspended", policy.ErrSuspended, false},
		{"quota exhausted", fmt.Errorf("quota: %w", quota.ErrExhausted), false},
		{"transient spend check unavailable", policy.Refusal(policy.Code(policy.ErrSpendCheckUnavailable), true), true},
		{"transport write failure", errors.New("broken pipe"), true},
	} {
		session, err := router.Start(s.ctx, stsrouter.Request{CustomerID: "acme", Target: "stub/stub-sts"})
		s.Require().NoError(err, tc.name)
		s.T().Cleanup(func() { _ = session.Close() })

		pipe := &pipeline{}
		a := &Agent{
			logger: slog.New(slog.DiscardHandler),
			sts:    session,
			pipe:   pipe,
		}
		a.loseNativeWrite(session, tc.err)
		s.Equal(tc.wantRetry, pipe.writeFailed.Load(), tc.name)
	}
}
