//go:build integration

package policy

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/GetStream/Vision-Agents/acceleration/internal/config"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
	"github.com/GetStream/Vision-Agents/acceleration/internal/usage"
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

type blockSelectTierHook struct {
	mu                      sync.Mutex
	beforeArmed, afterArmed bool
	entered, release        chan struct{}
}

func (h *blockSelectTierHook) arm() (entered, release chan struct{}) {
	entered, release = make(chan struct{}), make(chan struct{})
	h.mu.Lock()
	h.beforeArmed, h.afterArmed, h.entered, h.release = true, false, entered, release
	h.mu.Unlock()
	return entered, release
}

func (h *blockSelectTierHook) armAfter() (entered, release chan struct{}) {
	entered, release = make(chan struct{}), make(chan struct{})
	h.mu.Lock()
	h.beforeArmed, h.afterArmed, h.entered, h.release = false, true, entered, release
	h.mu.Unlock()
	return entered, release
}

func (h *blockSelectTierHook) BeforeQuery(ctx context.Context, event *bun.QueryEvent) context.Context {
	if strings.HasPrefix(strings.TrimSpace(event.Query), "SELECT") && strings.Contains(event.Query, `"organizations"`) {
		h.mu.Lock()
		armed, entered, release := h.beforeArmed, h.entered, h.release
		h.beforeArmed = false
		h.mu.Unlock()
		if armed {
			close(entered)
			<-release
		}
	}
	return ctx
}

func (h *blockSelectTierHook) AfterQuery(_ context.Context, event *bun.QueryEvent) {
	if strings.HasPrefix(strings.TrimSpace(event.Query), "SELECT") && strings.Contains(event.Query, `"organizations"`) {
		h.mu.Lock()
		armed, entered, release := h.afterArmed, h.entered, h.release
		h.afterArmed = false
		h.mu.Unlock()
		if armed {
			close(entered)
			<-release
		}
	}
}

func (s *PolicySuite) TestSeeingATierUpdatesMemoryImmediatelyAndWakesMoneyStandingsPromptly() {
	enforcer := s.billed(func(settings *Settings) { settings.Fresh, settings.Idle = time.Hour, time.Hour })
	s.joinTier(enforcer, s.app, s.org, openTier)
	s.read(enforcer.Enforcer, s.org)

	before := enforcer.front.standings.Load()
	enforcer.SeeTier(s.org, closedTier, true, 0)
	admitted, err := enforcer.Attribute(s.ctx, s.app)
	s.Require().NoError(err)
	s.Equal(closedTier, admitted.OrganizationTier)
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
	enforcer.SeeTier("org-untracked-"+uuid.NewString(), openTier, true, 0)
	s.Empty(enforcer.money.kick)
	(*money)(nil).tierChanged("org")
	offMoney := &money{
		settings: Settings{Mode: config.LimitsOff},
		accounts: map[string]*account{s.org: {}},
		kick:     make(chan struct{}, 1),
	}
	offMoney.tierChanged(s.org)
	s.Empty(offMoney.kick)
	enforcer.money.tierChanged("")
	s.Empty(enforcer.money.kick)
	enforcer.SeeTier(s.org, closedTier, true, 0)
	s.Empty(enforcer.money.kick)
	enforcer.SeeTier(s.org, openTier, true, 0)
	s.Len(enforcer.money.kick, 1)

	off := s.newEnforcer(s.store, slog.New(slog.DiscardHandler), func(settings *Settings) { settings.Mode = config.LimitsOff })
	off.SeeTier(s.org, openTier, true, 0)
	s.Equal(openTier, off.tier(s.ctx, s.org))
}

func (s *PolicySuite) TestTierReadDoesNotOverwriteConcurrentSeeTierOrDropOrganization() {
	t := s.tiered()
	hook := &blockSelectTierHook{}
	t.store.GlobalDB().AddQueryHook(hook)
	s.Require().NoError(s.store.Organizations.Upsert(s.ctx, &store.Organization{ID: s.org, Name: s.org, Tier: "tier-a"}))

	entered, release := hook.arm()
	gotCh := make(chan string, 1)
	go func() { gotCh <- t.enforcer.tier(s.ctx, s.org) }()
	<-entered
	t.enforcer.SeeTier(s.org, "tier-b", true, t.enforcer.TierDrops(s.org))
	close(release)
	s.Equal("tier-b", <-gotCh)
	readsBefore := t.reads.reads.Load()
	s.Equal("tier-b", t.enforcer.tier(s.ctx, s.org))
	s.Equal(readsBefore, t.reads.reads.Load())

	t.clock = t.clock.Add(tierTTL)
	entered, release = hook.arm()
	go func() { gotCh <- t.enforcer.tier(s.ctx, s.org) }()
	<-entered
	s.Require().NoError(s.store.Organizations.Upsert(s.ctx, &store.Organization{ID: s.org, Name: s.org, Tier: "tier-c"}))
	t.enforcer.DropOrganization(s.org, "")
	close(release)
	s.Empty(<-gotCh)
	s.Equal("tier-c", t.enforcer.tier(s.ctx, s.org))
}

func (s *PolicySuite) TestSeeingAnEmptyTierIsANoOp() {
	(*Enforcer)(nil).SeeTier(s.org, "tier-a", true, 0)
	s.Zero((*Enforcer)(nil).TierDrops(s.org))
	t := s.tiered()
	s.Zero(t.enforcer.TierDrops(""))
	s.Require().NoError(s.store.Organizations.Upsert(s.ctx, &store.Organization{ID: s.org, Name: s.org, Tier: "tier-a"}))
	s.Require().Equal("tier-a", t.enforcer.tier(s.ctx, s.org))
	t.enforcer.SeeTier(s.org, "", true, t.enforcer.TierDrops(s.org))
	t.enforcer.SeeTier("", "tier-b", true, 0)
	s.Empty(t.enforcer.knownTier(""))
	s.Equal("tier-a", t.enforcer.tier(s.ctx, s.org))
	s.Empty(t.enforcer.tier(s.ctx, ""))
	s.EqualValues(1, t.reads.reads.Load())
}

func (s *PolicySuite) TestSeeTierTierAndDropOrganizationConcurrently() {
	t := s.tiered()
	s.Require().NoError(s.store.Organizations.Upsert(s.ctx, &store.Organization{ID: s.org, Name: s.org, Tier: "tier-a"}))
	var wg sync.WaitGroup
	run := func(fn func(int)) {
		wg.Add(1)
		go func() { defer wg.Done(); for i := range 30 { fn(i) } }()
	}
	run(func(i int) { t.enforcer.SeeTier(s.org, []string{"tier-a", "tier-b"}[i%2], true, t.enforcer.TierDrops(s.org)) })
	run(func(int) { s.Contains([]string{"", "tier-a", "tier-b"}, t.enforcer.tier(s.ctx, s.org)) })
	run(func(int) { t.enforcer.DropOrganization(s.org, "") })
	run(func(int) { _, _ = t.enforcer.Attribute(s.ctx, s.app) })
	wg.Wait()
	t.enforcer.SeeTier(s.org, "tier-final", true, t.enforcer.TierDrops(s.org))
	s.Equal("tier-final", t.enforcer.tier(s.ctx, s.org))
}

const strictTier = "strict-tier"

func (s *PolicySuite) TestTierReadIsIsolatedFromOtherOrganizationsSeeTier() {
	otherOrg := "org-b-" + uuid.NewString()

	t := s.tiered()
	hook := &blockSelectTierHook{}
	t.store.GlobalDB().AddQueryHook(hook)
	s.Require().NoError(s.store.Organizations.Upsert(s.ctx, &store.Organization{ID: s.org, Name: s.org, Tier: strictTier}))

	entered, release := hook.arm()
	gotCh := make(chan string, 1)
	go func() { gotCh <- t.enforcer.tier(s.ctx, s.org) }()
	<-entered
	t.enforcer.SeeTier(otherOrg, openTier, true, 0)
	t.enforcer.DropOrganization(otherOrg, "")
	close(release)
	s.Equal(strictTier, <-gotCh)
	s.Equal(strictTier, t.enforcer.knownTier(s.org))

	s.usage().SetTier(s.T(), usage.Tier{
		Name: strictTier, FailMode: usage.FailClosed,
		Limits: usage.Limits{SpendHardLimit: &usage.SpendHardLimit{DailyMicros: new(int64(1))}},
	})
	s.usage().Credit(s.T(), s.org, 100_000_000)
	s.usage().Spend(s.T(), s.org, 1)

	db, err := store.Open(s.dsn)
	s.Require().NoError(err)
	s.T().Cleanup(func() { _ = db.Close() })
	bookHook := &blockSelectTierHook{}
	db.GlobalDB().AddQueryHook(bookHook)
	enforcer := s.billedOn(db, mode(config.LimitsEnforce))

	entered, release = bookHook.arm()
	bookErr := make(chan error, 1)
	go func() {
		_, err := enforcer.Book(s.ctx, ownerOf(s.app), 1_000)
		bookErr <- err
	}()
	<-entered
	enforcer.SeeTier(otherOrg, openTier, true, 0)
	enforcer.DropOrganization(otherOrg, "")
	close(release)
	s.ErrorIs(<-bookErr, ErrSystemLimit)
}

func (s *PolicySuite) TestSeeTierUnpersistedSurvivesTTLUntilPersistedOrDropped() {
	const updatedTier = "tier-c"
	t := s.tiered()
	s.Require().NoError(s.store.Organizations.Upsert(s.ctx, &store.Organization{ID: s.org, Name: s.org, Tier: openTier}))

	t.enforcer.SeeTier(s.org, closedTier, false, t.enforcer.TierDrops(s.org))
	t.clock = t.clock.Add(tierTTL)
	s.Equal(closedTier, t.enforcer.tier(s.ctx, s.org))
	s.EqualValues(0, t.reads.reads.Load())

	t.enforcer.SeeTier(s.org, closedTier, true, t.enforcer.TierDrops(s.org))
	s.Require().NoError(s.store.Organizations.Upsert(s.ctx, &store.Organization{ID: s.org, Name: s.org, Tier: updatedTier}))
	t.clock = t.clock.Add(tierTTL)
	s.Equal(updatedTier, t.enforcer.tier(s.ctx, s.org))

	t.enforcer.SeeTier(s.org, closedTier, false, t.enforcer.TierDrops(s.org))
	t.enforcer.DropOrganization(s.org, "")
	s.Equal(updatedTier, t.enforcer.tier(s.ctx, s.org))
}

func (s *PolicySuite) TestSeeTierSkipsUpdateWhenDropOrganizationRanAfterSnapshot() {
	t := s.tiered()
	drops := t.enforcer.TierDrops(s.org)
	t.enforcer.DropOrganization(s.org, "")
	t.enforcer.SeeTier(s.org, openTier, true, drops)
	s.Empty(t.enforcer.knownTier(s.org))
}

func (s *PolicySuite) TestEnforcerTiersArePrunedOnIdleAndBoundedUnderLimitsOff() {
	t := s.tiered()
	t.enforcer.SeeTier(s.org, openTier, true, 0)
	activeOrg := "org-active-" + uuid.NewString()
	t.clock = t.clock.Add(t.enforcer.settings.Idle)
	t.enforcer.SeeTier(activeOrg, closedTier, true, 0)

	t.enforcer.inUse(t.clock.Add(time.Second))
	t.enforcer.tiersMu.Lock()
	_, idlePresent := t.enforcer.tiers[s.org]
	_, activePresent := t.enforcer.tiers[activeOrg]
	t.enforcer.tiersMu.Unlock()
	s.False(idlePresent)
	s.True(activePresent)

	off := s.newEnforcer(s.store, slog.New(slog.DiscardHandler), func(settings *Settings) {
		settings.Mode = config.LimitsOff
		settings.Idle = time.Minute
	})
	off.maxTiers = 4
	clock := time.Now()
	off.now = func() time.Time { return clock }

	for i := range off.maxTiers + 5 {
		clock = clock.Add(time.Millisecond)
		off.SeeTier(fmt.Sprintf("org-cap-%d", i), openTier, true, 0)
	}
	off.tiersMu.Lock()
	s.Len(off.tiers, off.maxTiers)
	_, oldestPresent := off.tiers["org-cap-0"]
	_, newestPresent := off.tiers[fmt.Sprintf("org-cap-%d", off.maxTiers+4)]
	off.tiersMu.Unlock()
	s.False(oldestPresent)
	s.True(newestPresent)

	// Updating an existing org at capacity must not evict another entry.
	off.SeeTier("org-cap-8", closedTier, true, 0)
	off.tiersMu.Lock()
	s.Len(off.tiers, off.maxTiers)
	_, keptPresent := off.tiers["org-cap-5"]
	off.tiersMu.Unlock()
	s.True(keptPresent)

	// Idle entries are pruned before active oldest entries when adding a new org at capacity.
	clock = clock.Add(off.settings.Idle - 2*time.Millisecond)
	off.SeeTier("org-cap-fresh", openTier, true, 0)
	clock = clock.Add(3 * time.Millisecond)
	off.SeeTier("org-cap-after-idle", openTier, true, 0)
	off.tiersMu.Lock()
	_, freshStillPresent := off.tiers["org-cap-fresh"]
	_, afterIdlePresent := off.tiers["org-cap-after-idle"]
	s.Len(off.tiers, 2)
	off.tiersMu.Unlock()
	s.True(freshStillPresent)
	s.True(afterIdlePresent)
}

func (s *PolicySuite) TestTierReadKeepsDatabaseTierWhenPrunedOrEvictedDuringRead() {
	// Part A1: slow-path tier read refreshes entry.used so inUse does not prune it mid-query.
	t := s.tiered()
	t.enforcer.settings.Idle = time.Minute
	hook := &blockSelectTierHook{}
	t.store.GlobalDB().AddQueryHook(hook)
	s.Require().NoError(s.store.Organizations.Upsert(s.ctx, &store.Organization{ID: s.org, Name: s.org, Tier: strictTier}))
	s.Require().Equal(strictTier, t.enforcer.tier(s.ctx, s.org))

	var clockMu sync.Mutex
	clock := t.clock.Add(t.enforcer.settings.Idle + time.Second)
	t.enforcer.now = func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return clock
	}

	entered, release := hook.arm()
	reqCtx, cancelReq := context.WithCancel(s.ctx)
	gotCh := make(chan string, 1)
	go func() { gotCh <- t.enforcer.tier(reqCtx, s.org) }()
	<-entered
	clockMu.Lock()
	inUseAt := clock
	clockMu.Unlock()
	t.enforcer.inUse(inUseAt)
	s.Equal(strictTier, t.enforcer.knownTier(s.org))
	cancelReq()
	close(release)
	s.Equal(strictTier, <-gotCh)

	// Part A2: capacity eviction during Book()'s slow-path read still restores strictTier and refuses with ErrSystemLimit.
	s.usage().SetTier(s.T(), usage.Tier{
		Name: strictTier, FailMode: usage.FailClosed,
		Limits: usage.Limits{SpendHardLimit: &usage.SpendHardLimit{DailyMicros: new(int64(1))}},
	})
	s.usage().Credit(s.T(), s.org, 100_000_000)
	s.usage().Spend(s.T(), s.org, 1)

	db, err := store.Open(s.dsn)
	s.Require().NoError(err)
	s.T().Cleanup(func() { _ = db.Close() })
	bookHook := &blockSelectTierHook{}
	db.GlobalDB().AddQueryHook(bookHook)
	enforcer := s.billedOn(db, mode(config.LimitsEnforce))
	enforcer.maxTiers = 2
	var bookClockMu sync.Mutex
	bookClock := time.Now()
	enforcer.now = func() time.Time {
		bookClockMu.Lock()
		defer bookClockMu.Unlock()
		return bookClock
	}

	enforcer.DropOrganization(s.org, "")
	dropsBefore := enforcer.TierDrops(s.org)
	enforcer.SeeTier(s.org, strictTier, true, dropsBefore)
	bookClockMu.Lock()
	bookClock = bookClock.Add(tierTTL)
	bookClockMu.Unlock()

	entered, release = bookHook.arm()
	bookErr := make(chan error, 1)
	go func() {
		_, err := enforcer.Book(s.ctx, ownerOf(s.app), 1_000)
		bookErr <- err
	}()
	<-entered
	for i := range enforcer.maxTiers {
		bookClockMu.Lock()
		bookClock = bookClock.Add(time.Millisecond)
		bookClockMu.Unlock()
		enforcer.SeeTier(fmt.Sprintf("org-evict-book-%d-%s", i, uuid.NewString()), openTier, true, 0)
	}
	s.Empty(enforcer.knownTier(s.org))
	close(release)
	s.ErrorIs(<-bookErr, ErrSystemLimit)
	s.Equal(strictTier, enforcer.knownTier(s.org))

	// A tier read on an unseen org preserves e.evictedDrop so a concurrent SeeTier using TierDrops still succeeds.
	unseenOrg := "org-unseen-" + uuid.NewString()
	s.Require().NoError(s.store.Organizations.Upsert(s.ctx, &store.Organization{ID: unseenOrg, Name: unseenOrg, Tier: strictTier}))
	unseenDrops := enforcer.TierDrops(unseenOrg)
	s.NotZero(unseenDrops)
	s.Equal(strictTier, enforcer.tier(s.ctx, unseenOrg))
	enforcer.SeeTier(unseenOrg, closedTier, true, unseenDrops)
	s.Equal(closedTier, enforcer.knownTier(unseenOrg))

	// Part A3: concurrent tier read #1 started before DropOrganization+eviction does not overwrite tier read #2 started after.
	raceOrg := "org-race-" + uuid.NewString()
	s.Require().NoError(s.store.Organizations.Upsert(s.ctx, &store.Organization{ID: raceOrg, Name: raceOrg, Tier: openTier}))
	tRace := s.tiered()
	tRace.enforcer.maxTiers = 2
	raceHook := &blockSelectTierHook{}
	tRace.store.GlobalDB().AddQueryHook(raceHook)
	entered, release = raceHook.armAfter()
	raceGot := make(chan string, 1)
	go func() { raceGot <- tRace.enforcer.tier(s.ctx, raceOrg) }()
	<-entered
	tRace.enforcer.DropOrganization(raceOrg, "")
	for i := range tRace.enforcer.maxTiers {
		tRace.clock = tRace.clock.Add(time.Millisecond)
		tRace.enforcer.SeeTier(fmt.Sprintf("org-race-evict-%d", i), openTier, true, 0)
	}
	s.Require().NoError(s.store.Organizations.Upsert(s.ctx, &store.Organization{ID: raceOrg, Name: raceOrg, Tier: closedTier}))
	s.Require().Equal(closedTier, tRace.enforcer.tier(s.ctx, raceOrg))
	close(release)
	s.Equal(closedTier, <-raceGot)
	s.Equal(closedTier, tRace.enforcer.knownTier(raceOrg))

	// Part B: DropOrganization + capacity eviction while tier() DB query is paused rejects the stale DB read.
	tDrop := s.tiered()
	tDrop.enforcer.maxTiers = 2
	dropHook := &blockSelectTierHook{}
	tDrop.store.GlobalDB().AddQueryHook(dropHook)
	entered, release = dropHook.arm()
	dropGot := make(chan string, 1)
	go func() { dropGot <- tDrop.enforcer.tier(s.ctx, s.org) }()
	<-entered
	tDrop.enforcer.DropOrganization(s.org, "")
	for i := range tDrop.enforcer.maxTiers {
		tDrop.clock = tDrop.clock.Add(time.Millisecond)
		tDrop.enforcer.SeeTier(fmt.Sprintf("org-drop-evict-%d", i), openTier, true, 0)
	}
	close(release)
	s.Empty(<-dropGot)
	s.Empty(tDrop.enforcer.knownTier(s.org))
}

func (s *PolicySuite) TestDropOrganizationPreventsStaleSeeTierEvenAfterCapacityEviction() {
	t := s.tiered()
	t.enforcer.maxTiers = 2

	drops := t.enforcer.TierDrops(s.org)
	t.enforcer.DropOrganization(s.org, "")
	for i := range t.enforcer.maxTiers {
		t.clock = t.clock.Add(time.Millisecond)
		t.enforcer.SeeTier(fmt.Sprintf("org-cap-evict-%d", i), openTier, true, 0)
	}
	// Evicting an entry with drops=0 after a dropped tombstone must not lower evictedDrop.
	t.clock = t.clock.Add(time.Millisecond)
	t.enforcer.SeeTier("org-cap-evict-2", openTier, true, t.enforcer.TierDrops("org-cap-evict-2"))

	t.enforcer.SeeTier(s.org, "tier-a", false, drops)
	s.Empty(t.enforcer.knownTier(s.org))

	// Active cached entries with drops=0 must still report 0 rather than evictedDrop.
	keptDrops := t.enforcer.TierDrops("org-cap-evict-1")
	s.Zero(keptDrops)
	t.enforcer.SeeTier("org-cap-evict-1", closedTier, true, keptDrops)
	s.Equal(closedTier, t.enforcer.knownTier("org-cap-evict-1"))

	drops2 := t.enforcer.TierDrops(s.org)
	s.NotZero(drops2)
	t.enforcer.SeeTier(s.org, "tier-b", true, drops2)
	s.Equal("tier-b", t.enforcer.knownTier(s.org))

	// Preserving keptDrops on post-eviction insertion lets subsequent SeeTier calls use TierDrops.
	drops3 := t.enforcer.TierDrops(s.org)
	s.Equal(drops2, drops3)
	t.enforcer.SeeTier(s.org, "tier-c", true, drops3)
	s.Equal("tier-c", t.enforcer.knownTier(s.org))

	// Idle-pruned drop tombstones also advance evictedDrop.
	idleDropOrg := "org-idle-drop-" + uuid.NewString()
	dropsIdle := t.enforcer.TierDrops(idleDropOrg)
	t.enforcer.DropOrganization(idleDropOrg, "")
	t.clock = t.clock.Add(t.enforcer.settings.Idle + time.Second)
	t.enforcer.inUse(t.clock)
	t.enforcer.SeeTier(idleDropOrg, "tier-a", false, dropsIdle)
	s.Empty(t.enforcer.knownTier(idleDropOrg))
}
