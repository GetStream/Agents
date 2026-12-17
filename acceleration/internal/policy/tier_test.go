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

	// An entry at exact Idle age is kept until Idle has strictly elapsed.
	t.enforcer.inUse(t.clock.Add(t.enforcer.settings.Idle))
	t.enforcer.tiersMu.Lock()
	_, atIdlePresent := t.enforcer.tiers[activeOrg]
	t.enforcer.tiersMu.Unlock()
	s.True(atIdlePresent)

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

	// Fast-path tier() hit also refreshes entry.used so inUse does not prune it.
	fastOrg := "org-fast-" + uuid.NewString()
	tFast := s.tiered()
	tFast.enforcer.settings.Idle = 5 * time.Second
	tFast.enforcer.SeeTier(fastOrg, strictTier, true, 0)
	tFast.clock = tFast.clock.Add(4 * time.Second)
	s.Equal(strictTier, tFast.enforcer.tier(s.ctx, fastOrg))
	tFast.clock = tFast.clock.Add(2 * time.Second)
	tFast.enforcer.inUse(tFast.clock)
	s.Equal(strictTier, tFast.enforcer.knownTier(fastOrg))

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
	enforcer.tiersMu.Lock()
	s.Len(enforcer.tiers, enforcer.maxTiers)
	enforcer.tiersMu.Unlock()

	// An undropped org keeps drop generation 0 even after another org was dropped and evicted.
	unseenOrg := "org-unseen-" + uuid.NewString()
	s.Require().NoError(s.store.Organizations.Upsert(s.ctx, &store.Organization{ID: unseenOrg, Name: unseenOrg, Tier: strictTier}))
	unseenDrops := enforcer.TierDrops(unseenOrg)
	s.Zero(unseenDrops)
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
	// Updating another org at capacity leaves drop records for dropped orgs intact.
	t.clock = t.clock.Add(time.Millisecond)
	t.enforcer.SeeTier("org-cap-evict-2", openTier, true, t.enforcer.TierDrops("org-cap-evict-2"))

	t.enforcer.SeeTier(s.org, "tier-a", false, drops)
	s.Empty(t.enforcer.knownTier(s.org))

	// Active cached entries for undropped orgs still report drop generation 0.
	keptDrops := t.enforcer.TierDrops("org-cap-evict-1")
	s.Zero(keptDrops)
	t.enforcer.SeeTier("org-cap-evict-1", closedTier, true, keptDrops)
	s.Equal(closedTier, t.enforcer.knownTier("org-cap-evict-1"))

	drops2 := t.enforcer.TierDrops(s.org)
	s.NotZero(drops2)
	t.enforcer.SeeTier(s.org, "tier-b", true, drops2)
	s.Equal("tier-b", t.enforcer.knownTier(s.org))

	// Subsequent SeeTier calls keep matching the organization's stored drop generation.
	drops3 := t.enforcer.TierDrops(s.org)
	s.Equal(drops2, drops3)
	t.enforcer.SeeTier(s.org, "tier-c", true, drops3)
	s.Equal("tier-c", t.enforcer.knownTier(s.org))

	// Pruning within Idle keeps the drop record so stale claims are still skipped.
	idleDropOrg := "org-idle-drop-" + uuid.NewString()
	dropsIdle := t.enforcer.TierDrops(idleDropOrg)
	t.enforcer.DropOrganization(idleDropOrg, "")
	t.clock = t.clock.Add(t.enforcer.settings.Idle / 2)
	t.enforcer.inUse(t.clock)
	t.enforcer.SeeTier(idleDropOrg, "tier-a", false, dropsIdle)
	s.Empty(t.enforcer.knownTier(idleDropOrg))
}

func (s *PolicySuite) TestEnforcerTierDropsArePrunedOnIdleAndCappedAtMaxTiers() {
	t := s.tiered()
	t.enforcer.maxTiers = 4
	t.enforcer.settings.Idle = time.Minute

	idleOrg := "org-drop-idle-" + uuid.NewString()
	activeOrg := "org-drop-active-" + uuid.NewString()
	t.enforcer.DropOrganization(idleOrg, "")
	idleDrops := t.enforcer.TierDrops(idleOrg)
	t.clock = t.clock.Add(t.enforcer.settings.Idle)
	t.enforcer.DropOrganization(activeOrg, "")

	t.enforcer.inUse(t.clock.Add(time.Second))
	t.enforcer.tiersMu.Lock()
	_, idlePresent := t.enforcer.tierDrops[idleOrg]
	_, activePresent := t.enforcer.tierDrops[activeOrg]
	t.enforcer.tiersMu.Unlock()
	s.False(idlePresent)
	s.True(activePresent)
	s.Zero(t.enforcer.TierDrops(idleOrg))
	s.NotZero(t.enforcer.TierDrops(activeOrg))
	t.enforcer.SeeTier(idleOrg, openTier, true, idleDrops)
	s.Empty(t.enforcer.knownTier(idleOrg))

	// A drop record at exact Idle age is kept until Idle has strictly elapsed.
	t.enforcer.inUse(t.clock.Add(t.enforcer.settings.Idle))
	s.NotZero(t.enforcer.TierDrops(activeOrg))

	capped := s.tiered()
	capped.enforcer.maxTiers = 4
	capped.enforcer.settings.Idle = time.Minute

	for i := range capped.enforcer.maxTiers + 5 {
		capped.clock = capped.clock.Add(time.Millisecond)
		capped.enforcer.DropOrganization(fmt.Sprintf("org-drop-cap-%d", i), "")
	}
	capped.enforcer.tiersMu.Lock()
	s.Len(capped.enforcer.tierDrops, capped.enforcer.maxTiers)
	_, oldestPresent := capped.enforcer.tierDrops["org-drop-cap-0"]
	_, newestPresent := capped.enforcer.tierDrops[fmt.Sprintf("org-drop-cap-%d", capped.enforcer.maxTiers+4)]
	capped.enforcer.tiersMu.Unlock()
	s.False(oldestPresent)
	s.True(newestPresent)

	// Re-dropping an organization already in tierDrops must not evict another entry.
	capped.enforcer.DropOrganization("org-drop-cap-8", "")
	capped.enforcer.tiersMu.Lock()
	s.Len(capped.enforcer.tierDrops, capped.enforcer.maxTiers)
	_, keptPresent := capped.enforcer.tierDrops["org-drop-cap-5"]
	capped.enforcer.tiersMu.Unlock()
	s.True(keptPresent)

	// Idle drop entries are pruned before active oldest entries when adding a new drop at capacity.
	capped.clock = capped.clock.Add(capped.enforcer.settings.Idle - 2*time.Millisecond)
	capped.enforcer.DropOrganization("org-drop-fresh", "")
	capped.clock = capped.clock.Add(3 * time.Millisecond)
	capped.enforcer.DropOrganization("org-drop-after-idle", "")
	capped.enforcer.tiersMu.Lock()
	_, freshStillPresent := capped.enforcer.tierDrops["org-drop-fresh"]
	_, afterIdlePresent := capped.enforcer.tierDrops["org-drop-after-idle"]
	s.Len(capped.enforcer.tierDrops, 2)
	capped.enforcer.tiersMu.Unlock()
	s.True(freshStillPresent)
	s.True(afterIdlePresent)
}

func (s *PolicySuite) TestTierReadAndBookAreIsolatedFromOtherOrganizationsDropAndEviction() {
	otherOrg := "org-other-" + uuid.NewString()
	s.Require().NoError(s.store.Organizations.Upsert(s.ctx, &store.Organization{ID: s.org, Name: s.org, Tier: strictTier}))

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
	var clockMu sync.Mutex
	clock := time.Now()
	enforcer.now = func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return clock
	}

	// Cold orgA runs Book() while orgB is dropped and capacity-evicted from e.tiers.
	entered, release := bookHook.arm()
	bookErr := make(chan error, 1)
	go func() {
		_, err := enforcer.Book(s.ctx, ownerOf(s.app), 1_000)
		bookErr <- err
	}()
	<-entered
	enforcer.tiersMu.Lock()
	s.Empty(enforcer.tiers)
	enforcer.tiersMu.Unlock()
	enforcer.DropOrganization(otherOrg, "")
	for i := range enforcer.maxTiers {
		clockMu.Lock()
		clock = clock.Add(time.Millisecond)
		clockMu.Unlock()
		enforcer.SeeTier(fmt.Sprintf("org-evict-other-%d-%s", i, uuid.NewString()), openTier, true, 0)
	}
	close(release)
	s.ErrorIs(<-bookErr, ErrSystemLimit)
	s.Equal(strictTier, enforcer.knownTier(s.org))

	// Cached-then-evicted orgA runs tier() past tierTTL while orgB is dropped and evicted.
	clockMu.Lock()
	clock = clock.Add(tierTTL)
	clockMu.Unlock()
	entered, release = bookHook.arm()
	tierGot := make(chan string, 1)
	go func() { tierGot <- enforcer.tier(s.ctx, s.org) }()
	<-entered
	enforcer.DropOrganization(otherOrg, "")
	for i := range enforcer.maxTiers {
		clockMu.Lock()
		clock = clock.Add(time.Millisecond)
		clockMu.Unlock()
		enforcer.SeeTier(fmt.Sprintf("org-evict-tier-%d-%s", i, uuid.NewString()), openTier, true, 0)
	}
	s.Empty(enforcer.knownTier(s.org))
	close(release)
	s.Equal(strictTier, <-tierGot)
	s.Equal(strictTier, enforcer.knownTier(s.org))
}

func (s *PolicySuite) TestSeeTierIsIsolatedFromOtherOrganizationsDropAndEviction() {
	t := s.tiered()
	t.enforcer.maxTiers = 2

	otherOrg := "org-other-" + uuid.NewString()
	cachedOrg := "org-cached-" + uuid.NewString()

	dropsCold := t.enforcer.TierDrops(s.org)
	s.Zero(dropsCold)

	t.enforcer.SeeTier(cachedOrg, openTier, true, 0)
	dropsCached := t.enforcer.TierDrops(cachedOrg)
	s.Zero(dropsCached)

	t.enforcer.DropOrganization(otherOrg, "")
	for i := range t.enforcer.maxTiers {
		t.clock = t.clock.Add(time.Millisecond)
		t.enforcer.SeeTier(fmt.Sprintf("org-evict-see-%d", i), openTier, true, 0)
	}
	s.Empty(t.enforcer.knownTier(cachedOrg))

	t.enforcer.SeeTier(s.org, closedTier, true, dropsCold)
	s.Equal(closedTier, t.enforcer.knownTier(s.org))

	t.enforcer.SeeTier(cachedOrg, closedTier, true, dropsCached)
	s.Equal(closedTier, t.enforcer.knownTier(cachedOrg))
}

func (s *PolicySuite) TestTierReadAndBookKeepDatabaseTierWhenPriorDropRecordIsEvictedOrPruned() {
	// Part A (!stillKnown): Book() still enforces SpendHardLimit when capacity evicts a prior drop record.
	s.Require().NoError(s.store.Organizations.Upsert(s.ctx, &store.Organization{ID: s.org, Name: s.org, Tier: strictTier}))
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
	s.NotZero(enforcer.TierDrops(s.org))

	entered, release := bookHook.arm()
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
		enforcer.DropOrganization(fmt.Sprintf("org-drop-cap-evict-%d-%s", i, uuid.NewString()), "")
	}
	s.Zero(enforcer.TierDrops(s.org))
	s.Empty(enforcer.knownTier(s.org))
	close(release)
	s.ErrorIs(<-bookErr, ErrSystemLimit)
	s.Equal(strictTier, enforcer.knownTier(s.org))

	// Part B (stillKnown): tier() still refreshes from Postgres when Idle prunes a prior drop record.
	t := s.tiered()
	t.enforcer.settings.Idle = time.Minute
	var clockMu sync.Mutex
	clock := t.clock
	t.enforcer.now = func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return clock
	}
	hook := &blockSelectTierHook{}
	t.store.GlobalDB().AddQueryHook(hook)

	t.enforcer.DropOrganization(s.org, "")
	drops := t.enforcer.TierDrops(s.org)
	s.NotZero(drops)
	t.enforcer.SeeTier(s.org, openTier, true, drops)
	s.Require().NoError(s.store.Organizations.Upsert(s.ctx, &store.Organization{ID: s.org, Name: s.org, Tier: closedTier}))

	clockMu.Lock()
	clock = clock.Add(t.enforcer.settings.Idle)
	clockMu.Unlock()

	entered, release = hook.arm()
	tierGot := make(chan string, 1)
	go func() { tierGot <- t.enforcer.tier(s.ctx, s.org) }()
	<-entered

	clockMu.Lock()
	inUseAt := clock.Add(time.Second)
	clockMu.Unlock()
	t.enforcer.inUse(inUseAt)
	s.Zero(t.enforcer.TierDrops(s.org))
	s.Equal(openTier, t.enforcer.knownTier(s.org))

	close(release)
	s.Equal(closedTier, <-tierGot)
	s.Equal(closedTier, t.enforcer.knownTier(s.org))
}
