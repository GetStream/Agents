//go:build integration

package policy

import (
	"context"
	"log/slog"
	"strings"
	"sync"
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

type blockSelectTierHook struct {
	mu               sync.Mutex
	armed            bool
	entered, release chan struct{}
}

func (h *blockSelectTierHook) arm() (entered, release chan struct{}) {
	entered, release = make(chan struct{}), make(chan struct{})
	h.mu.Lock()
	h.armed, h.entered, h.release = true, entered, release
	h.mu.Unlock()
	return entered, release
}

func (h *blockSelectTierHook) BeforeQuery(ctx context.Context, event *bun.QueryEvent) context.Context {
	if strings.HasPrefix(strings.TrimSpace(event.Query), "SELECT") && strings.Contains(event.Query, `"organizations"`) {
		h.mu.Lock()
		armed, entered, release := h.armed, h.entered, h.release
		h.armed = false
		h.mu.Unlock()
		if armed {
			close(entered)
			<-release
		}
	}
	return ctx
}

func (*blockSelectTierHook) AfterQuery(context.Context, *bun.QueryEvent) {}

func (s *PolicySuite) TestSeeingATierUpdatesMemoryImmediatelyAndWakesMoneyStandingsPromptly() {
	enforcer := s.billed(func(settings *Settings) { settings.Fresh, settings.Idle = time.Hour, time.Hour })
	s.joinTier(enforcer, s.app, s.org, openTier)
	s.read(enforcer.Enforcer, s.org)

	beforeStandings := enforcer.front.standings.Load()
	enforcer.SeeTier(s.org, closedTier)

	admitted, err := enforcer.Attribute(s.ctx, s.app)
	s.Require().NoError(err)
	s.Equal(closedTier, admitted.OrganizationTier)

	s.eventually(func() bool {
		enforcer.money.mu.Lock()
		defer enforcer.money.mu.Unlock()
		acct := enforcer.money.accounts[s.org]
		return acct != nil && acct.standing.OrganizationTier == closedTier
	}, 5*time.Second, 10*time.Millisecond, "SeeTier wakes money loop without waiting for Fresh")
	s.Greater(enforcer.front.standings.Load(), beforeStandings)

	enforcer.money.stop()
	for len(enforcer.money.kick) > 0 {
		<-enforcer.money.kick
	}
	enforcer.SeeTier("org-untracked-"+uuid.NewString(), openTier)
	s.Empty(enforcer.money.kick)
	enforcer.money.tierChanged("")
	s.Empty(enforcer.money.kick)
	enforcer.SeeTier(s.org, closedTier)
	s.Empty(enforcer.money.kick)
	enforcer.SeeTier(s.org, openTier)
	s.Len(enforcer.money.kick, 1)

	off := s.newEnforcer(s.store, slog.New(slog.DiscardHandler), func(settings *Settings) { settings.Mode = config.LimitsOff })
	off.SeeTier(s.org, openTier)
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
	t.enforcer.SeeTier(s.org, "tier-b")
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
	(*Enforcer)(nil).SeeTier(s.org, "tier-a")
	t := s.tiered()
	s.Require().NoError(s.store.Organizations.Upsert(s.ctx, &store.Organization{ID: s.org, Name: s.org, Tier: "tier-a"}))
	s.Require().Equal("tier-a", t.enforcer.tier(s.ctx, s.org))

	t.enforcer.SeeTier(s.org, "")
	t.enforcer.SeeTier("", "tier-b")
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
		go func() {
			defer wg.Done()
			for i := range 30 {
				fn(i)
			}
		}()
	}
	run(func(i int) { t.enforcer.SeeTier(s.org, []string{"tier-a", "tier-b"}[i%2]) })
	run(func(int) { s.Contains([]string{"", "tier-a", "tier-b"}, t.enforcer.tier(s.ctx, s.org)) })
	run(func(int) { t.enforcer.DropOrganization(s.org, "") })
	run(func(int) { _, _ = t.enforcer.Attribute(s.ctx, s.app) })
	wg.Wait()

	t.enforcer.SeeTier(s.org, "tier-final")
	s.Equal("tier-final", t.enforcer.tier(s.ctx, s.org))
}
