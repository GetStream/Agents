//go:build integration

package policy

import (
	"context"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/GetStream/Vision-Agents/acceleration/internal/config"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// tierReads counts the reads of organizations.tier a store makes.
type tierReads struct{ reads atomic.Int64 }

func (*tierReads) BeforeQuery(ctx context.Context, _ *bun.QueryEvent) context.Context { return ctx }

func (r *tierReads) AfterQuery(_ context.Context, event *bun.QueryEvent) {
	if strings.HasPrefix(strings.TrimSpace(event.Query), "SELECT") && strings.Contains(event.Query, `"organizations"`) {
		r.reads.Add(1)
	}
}

// tiered is an Enforcer of its own, over a store of its own, on a clock the test moves.
type tiered struct {
	enforcer *Enforcer
	store    *store.Store
	reads    *tierReads
	clock    time.Time
}

func (s *PolicySuite) tiered() *tiered {
	db, err := store.Open(s.dsn)
	s.Require().NoError(err)
	reads := &tierReads{}
	db.GlobalDB().AddQueryHook(reads)
	configs := db
	enforcer := s.newEnforcer(configs, slog.New(slog.DiscardHandler))
	t := &tiered{enforcer: enforcer, store: db, reads: reads, clock: time.Now()}
	enforcer.now = func() time.Time { return t.clock }
	s.T().Cleanup(func() { _ = db.Close() })
	return t
}

func (s *PolicySuite) TestAnOrganizationWithNoTierIsReadOncePerTTL() {
	t := s.tiered()

	for range 200 {
		admitted, err := t.enforcer.Attribute(s.ctx, s.app)
		s.Require().NoError(err)
		s.Require().Empty(admitted.OrganizationTier)
	}

	s.EqualValues(1, t.reads.reads.Load(), "the miss is remembered")
}

func (s *PolicySuite) TestARecordedTierIsReadAgainOnceTheTTLHasPassed() {
	t := s.tiered()
	s.Require().NoError(s.store.Organizations.Upsert(s.ctx, &store.Organization{ID: s.org, Name: s.org, Tier: "tier-a"}))
	s.Require().Equal("tier-a", t.enforcer.tier(s.ctx, s.org))
	s.Require().NoError(s.store.Organizations.Upsert(s.ctx, &store.Organization{ID: s.org, Name: s.org, Tier: "tier-b"}))

	s.Equal("tier-a", t.enforcer.tier(s.ctx, s.org), "believed for the TTL")
	t.clock = t.clock.Add(tierTTL)
	s.Equal("tier-b", t.enforcer.tier(s.ctx, s.org), "the updated tier, once the TTL has passed")
}

func (s *PolicySuite) TestDropOrganizationInvalidatesCachedTierImmediately() {
	t := s.tiered()
	s.Require().NoError(s.store.Organizations.Upsert(s.ctx, &store.Organization{ID: s.org, Name: s.org, Tier: "tier-a"}))
	s.Require().Equal("tier-a", t.enforcer.tier(s.ctx, s.org))
	s.Require().NoError(s.store.Organizations.Upsert(s.ctx, &store.Organization{ID: s.org, Name: s.org, Tier: "tier-b"}))

	t.enforcer.DropOrganization(s.org, "")

	s.Equal("tier-b", t.enforcer.tier(s.ctx, s.org), "management upsert drops the cached tier immediately")
}

func (s *PolicySuite) TestAFailedReadKeepsTheLastTier() {
	t := s.tiered()
	s.Require().NoError(s.store.Organizations.Upsert(s.ctx, &store.Organization{ID: s.org, Name: s.org, Tier: "tier-a"}))
	s.Require().Equal("tier-a", t.enforcer.tier(s.ctx, s.org))
	s.Require().NoError(t.store.Close())
	t.clock = t.clock.Add(tierTTL)

	s.Equal("tier-a", t.enforcer.tier(s.ctx, s.org))
}

func (s *PolicySuite) TestDropTierClearsCachedTierWithoutTouchingOtherOrgsOrDecisions() {
	otherOrg, otherApp := "org-other-"+uuid.NewString(), "app-other-"+uuid.NewString()
	s.Require().NoError(s.store.Organizations.Upsert(s.ctx, &store.Organization{ID: s.org, Name: s.org, Tier: "tier-a"}))
	s.Require().NoError(s.store.Organizations.Upsert(s.ctx, &store.Organization{ID: otherOrg, Name: otherOrg, Tier: "tier-a"}))
	s.Require().NoError(s.store.Apps.Insert(s.ctx, &store.App{ID: otherApp, OrganizationID: otherOrg, Name: otherApp}))

	t := s.tiered()
	_, err := t.enforcer.Admit(s.ctx, ownerOf(s.app))
	s.Require().NoError(err)
	_, err = t.enforcer.Admit(s.ctx, ownerOf(otherApp))
	s.Require().NoError(err)
	s.Require().Equal("tier-a", t.enforcer.tier(s.ctx, s.org))
	s.Require().Equal("tier-a", t.enforcer.tier(s.ctx, otherOrg))

	s.Require().NoError(s.store.Organizations.Upsert(s.ctx, &store.Organization{ID: s.org, Name: s.org, Tier: "tier-b"}))
	s.Require().NoError(s.store.Organizations.Upsert(s.ctx, &store.Organization{ID: otherOrg, Name: otherOrg, Tier: "tier-b"}))

	(*Enforcer)(nil).DropTier(s.org)
	t.enforcer.tiersMu.Lock()
	emptyDone := make(chan struct{})
	go func() {
		t.enforcer.DropTier("")
		close(emptyDone)
	}()
	var fastEmpty bool
	select {
	case <-emptyDone:
		fastEmpty = true
	case <-time.After(100 * time.Millisecond):
	}
	t.enforcer.tiersMu.Unlock()
	s.True(fastEmpty, "empty DropTier returns before acquiring tiersMu")
	<-emptyDone
	s.Equal("tier-a", t.enforcer.tier(s.ctx, s.org), "empty and nil DropTier leave the cache intact")

	t.enforcer.DropTier(s.org)

	admitted, err := t.enforcer.Attribute(s.ctx, s.app)
	s.Require().NoError(err)
	s.Equal("tier-b", admitted.OrganizationTier)
	s.Equal("tier-a", t.enforcer.tier(s.ctx, otherOrg), "other organizations keep their cached tier")

	t.enforcer.mu.Lock()
	_, hasApp := t.enforcer.decisions[s.app]
	_, hasOtherApp := t.enforcer.decisions[otherApp]
	t.enforcer.mu.Unlock()
	s.True(hasApp, "DropTier leaves app decisions intact")
	s.True(hasOtherApp, "DropTier leaves other organizations' decisions intact")
}

func (s *PolicySuite) TestDropTierWakesMoneyStandingsOnTrackedOrganizationOnly() {
	enforcer := s.billed(func(settings *Settings) { settings.Fresh, settings.Idle = time.Hour, time.Hour })
	s.joinTier(enforcer, s.app, s.org, openTier)
	s.read(enforcer.Enforcer, s.org)

	s.Require().NoError(s.store.Organizations.Upsert(s.ctx, &store.Organization{ID: s.org, Name: s.org, Tier: closedTier}))
	before := enforcer.front.standings.Load()

	enforcer.DropTier(s.org)

	s.eventually(func() bool {
		enforcer.money.mu.Lock()
		defer enforcer.money.mu.Unlock()
		acct := enforcer.money.accounts[s.org]
		return acct != nil && acct.standing.OrganizationTier == closedTier
	}, 5*time.Second, 10*time.Millisecond)
	s.Greater(enforcer.front.standings.Load(), before)

	enforcer.money.stop()
	for len(enforcer.money.kick) > 0 {
		<-enforcer.money.kick
	}
	for len(enforcer.money.kickLimits) > 0 {
		<-enforcer.money.kickLimits
	}

	enforcer.DropTier("org-untracked-" + uuid.NewString())
	s.Empty(enforcer.money.kick)
	(*money)(nil).tierChanged(s.org)
	offMoney := &money{
		settings: Settings{Mode: config.LimitsOff},
		accounts: map[string]*account{s.org: {}},
		kick:     make(chan struct{}, 1),
	}
	offMoney.tierChanged(s.org)
	s.Empty(offMoney.kick)
	enforcer.money.tierChanged("")
	s.Empty(enforcer.money.kick)

	enforcer.DropTier(s.org)
	s.Len(enforcer.money.kick, 1)
	s.Empty(enforcer.money.kickLimits)
}
