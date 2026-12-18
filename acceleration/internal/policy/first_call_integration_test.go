//go:build integration

package policy

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/usage"
)

// unjoined writes an organization's tier without telling the enforcer, so the first admission
// is the first the enforcer hears of the organization, as for an API call with no session.
type unjoined struct{}

func (unjoined) Join(context.Context, string, string) {}

// patient is a billed enforcer whose first admission waits as long as a loaded machine needs for
// the first standing to land. The standing lands well after the limits, so only a wait for the
// standing itself finds it.
func (s *PolicySuite) patient() *reading {
	enforcer := s.billed(func(settings *Settings) { settings.FirstRead = readTimeout })
	enforcer.front.standingsAfter.Store(int64(300 * time.Millisecond))
	return enforcer
}

func (s *PolicySuite) TestAnUnfundedAccountsFirstCallCannotReservePastItsBalance() {
	s.usage().Trial(s.T(), s.org, 5_000_000)
	enforcer := s.patient()
	s.joinTier(unjoined{}, s.app, s.org, openTier)

	s.Require().NoError(s.admit(enforcer.Enforcer, s.app).Spend)
	err := enforcer.Reserve(s.owner(), newID(), 6_000_000, time.Minute)

	s.Require().ErrorIs(err, ErrNoCredits, "the first estimate larger than the trial balance is refused")
	s.Equal(errNoBalance.Error(), err.Error())
	s.Zero(pending(enforcer.Enforcer, s.org), "a refusal holds nothing")
	s.NoError(enforcer.Reserve(s.owner(), newID(), 5_000_000, time.Minute), "an estimate equal to the balance is admitted")
}

func (s *PolicySuite) TestTheFirstCallIsHeldToTheTiersPerRequestCap() {
	tierName := "tier-" + s.org
	s.usage().SetTier(s.T(), usage.Tier{
		Name: tierName, FailMode: usage.FailOpen, Limits: usage.Limits{MaxRequestCostMicros: new(int64(500_000))},
	})
	s.usage().Credit(s.T(), s.org, 10_000_000)
	enforcer := s.patient()
	s.joinTier(unjoined{}, s.app, s.org, tierName)

	s.Require().NoError(s.admit(enforcer.Enforcer, s.app).Spend)
	err := enforcer.Reserve(s.owner(), newID(), 500_001, time.Minute)

	s.Require().ErrorIs(err, ErrSystemLimit)
	s.Contains(err.Error(), "exceeds the tier's per-request limit of $0.50")
}

func (s *PolicySuite) TestTheTiersModelListAppliesToTheFirstCall() {
	tierName := "tier-" + s.org
	s.usage().SetTier(s.T(), usage.Tier{
		Name: tierName, FailMode: usage.FailOpen, Limits: usage.Limits{AllowedModels: []string{"openai/gpt-5-mini"}},
	})
	s.usage().Credit(s.T(), s.org, 10_000_000)
	enforcer := s.patient()
	s.joinTier(unjoined{}, s.app, s.org, tierName)

	admitted := s.admit(enforcer.Enforcer, s.app)

	s.Equal([]string{"openai/gpt-5-mini"}, admitted.Models)
	_, err := admitted.Allowed([]routing.ProviderConfig{{Provider: "anthropic", Model: "claude-opus-5"}})
	s.ErrorIs(err, routing.ErrModelNotAllowed)
}

// A funded organization's first call is admitted as it was before the first read was waited for.
func (s *PolicySuite) TestAFundedAccountsFirstCallIsAdmittedOnTheStandingItWaitedFor() {
	s.usage().Credit(s.T(), s.org, 10_000_000)
	enforcer := s.patient()
	s.joinTier(unjoined{}, s.app, s.org, closedTier)

	s.NoError(s.admit(enforcer.Enforcer, s.app).Spend)
	s.NoError(enforcer.Reserve(s.owner(), newID(), 2_000_000, time.Minute))
	s.EqualValues(8_000_000, available(enforcer.Enforcer, s.org), "the standing landed before the admission answered")
}

// A usage service that takes connections and never answers costs the first call FirstRead, once:
// the next call answers at once, and once the service answers again, the standing admits.
// FirstRead bounds the wait for the limits and the standing together. It is shorter here than
// the 1 s a live read may take, so a wait for the whole read fails the test.
func (s *PolicySuite) TestAFirstCallWaitsAtMostFirstReadForAStandingThatDoesNotLand() {
	const firstRead = 500 * time.Millisecond
	s.usage().Credit(s.T(), s.org, 10_000_000)
	enforcer := s.billed(func(settings *Settings) { settings.MaxStale, settings.FirstRead = time.Minute, firstRead })
	enforcer.front.stalled.Store(true)
	defer enforcer.front.stalled.Store(false)
	s.joinTier(unjoined{}, s.app, s.org, closedTier)

	started := time.Now()
	spend := s.admit(enforcer.Enforcer, s.app).Spend
	waited := time.Since(started)

	s.GreaterOrEqual(waited, firstRead, "it waited for the first read")
	s.Less(waited, firstRead+300*time.Millisecond, "for FirstRead in all, not for the read")
	s.Require().ErrorIs(spend, ErrNoCredits)
	s.Equal(errUnreadable.Error(), spend.Error(), "a closed tier refuses at once, not after MaxStale")
	s.True(Transient(spend), "it passes once the standing can be read")

	started = time.Now()
	s.ErrorIs(s.admit(enforcer.Enforcer, s.app).Spend, ErrNoCredits)
	s.Less(time.Since(started), firstRead, "the next does not wait on the read under way")

	enforcer.front.stalled.Store(false)
	s.eventually(func() bool { return s.admit(enforcer.Enforcer, s.app).Spend == nil }, 5*time.Second, 10*time.Millisecond,
		"admitted once the standing lands")
}

// Work reserved with no admission before it, as a booking's is after its own read, keeps to
// MaxStale. Once an admission waited for the first standing in vain, a reservation follows the
// tier at once too.
func (s *PolicySuite) TestAReservationOnAnAccountNeverReadFollowsTheTierOnceAnAdmissionMissedIt() {
	enforcer := s.billed(func(settings *Settings) { settings.MaxStale = time.Minute })
	enforcer.front.stalled.Store(true)
	// The front cannot close while a call is stalled, so the test releases it.
	defer enforcer.front.stalled.Store(false)
	s.joinTier(unjoined{}, s.app, s.org, closedTier)

	s.NoError(enforcer.Reserve(s.owner(), newID(), 1_000_000, time.Minute), "unread for less than MaxStale")
	s.ErrorIs(s.admit(enforcer.Enforcer, s.app).Spend, ErrNoCredits)
	err := enforcer.Reserve(s.owner(), newID(), 1_000_000, time.Minute)

	s.Require().ErrorIs(err, ErrNoCredits)
	s.Equal(errUnreadable.Error(), err.Error())
}

func (s *PolicySuite) TestAReservationOnAnAccountUnreadForMaxStaleFollowsTheTier() {
	enforcer := s.billed(func(settings *Settings) { settings.MaxStale = 500 * time.Millisecond })
	enforcer.front.stalled.Store(true)
	defer enforcer.front.stalled.Store(false)
	s.joinTier(unjoined{}, s.app, s.org, closedTier)

	s.NoError(enforcer.Reserve(s.owner(), newID(), 1_000_000, time.Minute), "unread for less than MaxStale")
	var err error
	s.eventually(func() bool {
		err = enforcer.Reserve(s.owner(), newID(), 1_000_000, time.Minute)
		return err != nil
	}, 5*time.Second, 20*time.Millisecond, "refused once unread for MaxStale")

	s.Require().ErrorIs(err, ErrNoCredits)
	s.Equal(errUnreadable.Error(), err.Error())
}

// First calls that arrive together share one wait: none of them waits past FirstRead.
func (s *PolicySuite) TestFirstCallsThatArriveTogetherShareOneWait() {
	enforcer := s.billed(func(settings *Settings) { settings.MaxStale = time.Minute })
	enforcer.front.stalled.Store(true)
	defer enforcer.front.stalled.Store(false)
	s.joinTier(unjoined{}, s.app, s.org, closedTier)

	const calls = 8
	spends := make(chan error, calls)
	started := time.Now()
	var wg sync.WaitGroup
	for range calls {
		wg.Go(func() {
			admitted, err := enforcer.Admit(s.ctx, ownerOf(s.app))
			spends <- errors.Join(err, admitted.Spend)
		})
	}
	wg.Wait()
	close(spends)

	s.Less(time.Since(started), defaultFirstRead+300*time.Millisecond)
	for spend := range spends {
		s.Require().ErrorIs(spend, ErrNoCredits)
		s.Equal(errUnreadable.Error(), spend.Error())
	}
	s.LessOrEqual(enforcer.front.standings.Load(), int64(2), "the money loop's read and one live read, not one each")
}
