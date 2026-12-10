//go:build integration

package policy

import (
	"sync"

	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/GetStream/Vision-Agents/acceleration/internal/config"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// limitHits keeps every hit Settings.LimitHits is told of.
type limitHits struct {
	mu   sync.Mutex
	hits []LimitHit
}

func (l *limitHits) Publish(hit LimitHit) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.hits = append(l.hits, hit)
}

func (l *limitHits) all() []LimitHit {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]LimitHit(nil), l.hits...)
}

func (s *PolicySuite) TestARefusalAtNoCreditIsAHit() {
	var hits limitHits
	enforcer := s.billed(func(settings *Settings) { settings.LimitHits = &hits })
	s.joinTier(enforcer, s.app, s.org, openTier)
	s.read(enforcer.Enforcer, s.org)

	s.ErrorIs(s.admit(enforcer.Enforcer, s.app).Spend, ErrNoCredits)

	got := hits.all()
	s.Require().NotEmpty(got)
	s.Equal(LimitHit{
		OrganizationID: s.org, AppID: s.app, Tier: got[0].Tier, Kind: store.LimitNoCredit, Enforced: true,
		Message: got[0].Message,
	}, got[0])
	s.Contains(got[0].Message, "no credit")
}

func (s *PolicySuite) TestAWouldRefuseInShadowIsAHitThatWasNotEnforced() {
	var hits limitHits
	enforcer := s.billed(func(settings *Settings) {
		settings.Mode = config.LimitsShadow
		settings.LimitHits = &hits
	})
	s.joinTier(enforcer, s.app, s.org, openTier)
	s.read(enforcer.Enforcer, s.org)

	s.NoError(s.admit(enforcer.Enforcer, s.app).Spend)

	got := hits.all()
	s.Require().NotEmpty(got)
	s.Equal(store.LimitNoCredit, got[0].Kind)
	s.False(got[0].Enforced, "shadow admitted it")
}

func (s *PolicySuite) TestASuspensionIsNoLimitHit() {
	var hits limitHits
	enforcer := s.billed(func(settings *Settings) { settings.LimitHits = &hits })
	s.usage().Credit(s.T(), s.org, 1_000_000)
	s.usage().Suspend(s.T(), s.org, "a test")
	s.joinTier(enforcer, s.app, s.org, openTier)
	s.read(enforcer.Enforcer, s.org)

	_, err := enforcer.Admit(s.ctx, ownerOf(s.app))
	s.ErrorIs(err, ErrSuspended)

	s.Empty(hits.all(), "a suspension is the operator's own doing")
}

func (s *PolicySuite) TestLimitKinds() {
	for reason, kind := range map[string]string{
		reasonNoCredit:           store.LimitNoCredit,
		"day_spend_hard_limit":   store.LimitSpendHardLimit,
		"month_spend_hard_limit": store.LimitSpendHardLimit,
		"spend_hard_limit":       store.LimitSpendHardLimit,
		reasonLimit:              store.LimitSpendLimit,
		reasonUserLimit:          "",
		reasonSuspended:          "",
		reasonUnreadable:         "",
		reasonLimitsRead:         "",
	} {
		s.Equal(kind, limitKind(reason), reason)
	}
}

// refusalsCounted is what router_limit_refusals_by_app_total holds for the suite's organization
// and app at a limit of kind. Each test's organization is its own, so suites running in
// parallel do not add to it.
func (s *PolicySuite) refusalsCounted(kind string) float64 {
	return testutil.ToFloat64(refusalsByApp.WithLabelValues(s.org, s.app, kind))
}

// Catches the counter dropping the app, or counting under another kind than the refusal's.
func (s *PolicySuite) TestARefusalOfACountedOrganizationIsCountedUnderItsApp() {
	enforcer := s.billed(func(settings *Settings) { settings.LimitHits = NewRefusalsByApp([]string{"another", s.org}) })
	s.joinTier(enforcer, s.app, s.org, openTier)
	s.read(enforcer.Enforcer, s.org)
	// read admits until the account is read, and each of those refusals counts too.
	before := s.refusalsCounted(store.LimitNoCredit)

	s.ErrorIs(s.admit(enforcer.Enforcer, s.app).Spend, ErrNoCredits)

	s.Equal(before+1, s.refusalsCounted(store.LimitNoCredit))
}

// Catches the counter taking every organization, which would grow a series for each customer.
func (s *PolicySuite) TestARefusalOfAnOrganizationNotListedIsNotCounted() {
	enforcer := s.billed(func(settings *Settings) { settings.LimitHits = NewRefusalsByApp([]string{"another"}) })
	s.joinTier(enforcer, s.app, s.org, openTier)
	s.read(enforcer.Enforcer, s.org)

	s.ErrorIs(s.admit(enforcer.Enforcer, s.app).Spend, ErrNoCredits)

	s.Zero(s.refusalsCounted(store.LimitNoCredit))
}

// Catches shadow counted as a refusal: it admitted the work, so the app was not down.
func (s *PolicySuite) TestAWouldRefuseInShadowIsNotCounted() {
	enforcer := s.billed(func(settings *Settings) {
		settings.Mode = config.LimitsShadow
		settings.LimitHits = NewRefusalsByApp([]string{s.org})
	})
	s.joinTier(enforcer, s.app, s.org, openTier)
	s.read(enforcer.Enforcer, s.org)

	s.NoError(s.admit(enforcer.Enforcer, s.app).Spend)

	s.Zero(s.refusalsCounted(store.LimitNoCredit))
}
