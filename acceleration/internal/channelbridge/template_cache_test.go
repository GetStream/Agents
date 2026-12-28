package channelbridge

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/channelbridge/whatsapptemplate"
	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/core"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// TemplateCacheSuite is how long and how many templates the bridge keeps. Reading through it
// end to end is WhatsAppChannelSuite's in internal/api.
type TemplateCacheSuite struct {
	suite.Suite
}

func TestTemplateCacheSuite(t *testing.T) {
	suite.Run(t, new(TemplateCacheSuite))
}

var approvedTemplate = whatsapptemplate.Template{Name: "order_update", Language: "en_US", Status: "APPROVED"}

func cacheKey(connection string) templateKey {
	return appCacheKey("customer-a", connection)
}

// appCacheKey is cacheKey for a connection of app.
func appCacheKey(app, connection string) templateKey {
	return templateKey{connection: core.ConnectionRef{CustomerID: app, ConnectionID: connection}, waba: "waba-1",
		name: approvedTemplate.Name, language: approvedTemplate.Language}
}

// sharedCacheKey is the key of entry i of a cache that apps fill together, each up to its share.
func sharedCacheKey(i int) templateKey {
	return appCacheKey("app-"+strconv.Itoa(i%(maxCachedTemplates/maxCachedTemplatesPerApp)), strconv.Itoa(i))
}

// A template is used until templateTTL has passed since it was read, and read again after.
// Defect caught: an entry that never expires, so a template edited on Meta is never read again.
func (s *TemplateCacheSuite) TestATemplateIsKeptForTheTTL() {
	synctest.Test(s.T(), func(t *testing.T) {
		cache := newTemplateCache()
		cache.put(cacheKey("c1"), approvedTemplate, nil)

		time.Sleep(templateTTL - time.Second)
		kept, found := cache.get(cacheKey("c1"))
		s.True(found)
		s.Equal(approvedTemplate, kept.template)

		time.Sleep(time.Second)
		_, found = cache.get(cacheKey("c1"))
		s.False(found, "at templateTTL the template is read again")
		s.Empty(cache.entries, "the entry past its time is dropped")
	})
}

// Another connection, another customer or another WABA does not get a template the first one
// read. Defect caught: a key without the connection, so one customer's line is answered with
// another's template without Meta checking its token.
func (s *TemplateCacheSuite) TestATemplateIsKeptForItsConnectionOnly() {
	cache := newTemplateCache()
	cache.put(cacheKey("c1"), approvedTemplate, nil)

	otherCustomer := cacheKey("c1")
	otherCustomer.connection.CustomerID = "customer-b"
	otherWABA := cacheKey("c1")
	otherWABA.waba = "waba-2"
	for _, key := range []templateKey{cacheKey("c2"), otherCustomer, otherWABA} {
		_, found := cache.get(key)
		s.False(found, "%+v", key)
	}
}

// A template Meta does not send yet, such as one still PENDING review, is kept for the TTL like an
// approved one. Defect caught: a pending template read from Meta again by every session of its line,
// against the hourly limit its sends need too.
func (s *TemplateCacheSuite) TestATemplateIsKeptWhateverItsStatus() {
	synctest.Test(s.T(), func(t *testing.T) {
		cache := newTemplateCache()
		pending := approvedTemplate
		pending.Status = "PENDING"
		var asked atomic.Int32
		fetch := func() (whatsapptemplate.Template, error) {
			asked.Add(1)
			return pending, nil
		}

		for range 5 {
			template, err := cache.read(t.Context(), cacheKey("c1"), fetch)
			s.Require().NoError(err)
			s.Equal(pending, template)
		}
		s.EqualValues(1, asked.Load(), "five sessions read the pending template once")

		time.Sleep(templateTTL)
		_, err := cache.read(t.Context(), cacheKey("c1"), fetch)
		s.Require().NoError(err)
		s.EqualValues(2, asked.Load(), "at templateTTL the pending template is read again")
	})
}

// A send that reads a template Meta paused since the cache kept it replaces the kept one. Defect
// caught: the next tool description still lists the template as it was before the pause.
func (s *TemplateCacheSuite) TestATemplatePausedSinceItWasKeptReplacesIt() {
	cache := newTemplateCache()
	cache.put(cacheKey("c1"), approvedTemplate, nil)
	paused := approvedTemplate
	paused.Status = "PAUSED"

	cache.put(cacheKey("c1"), paused, nil)

	kept, found := cache.get(cacheKey("c1"))
	s.Require().True(found)
	s.Equal(paused, kept.template)
}

// A full cache holds maxCachedTemplates and still keeps the newest template. Defect caught: a
// cache that grows with every connection the router serves.
func (s *TemplateCacheSuite) TestAFullCacheStaysAtItsBound() {
	cache := newTemplateCache()
	for i := range maxCachedTemplates {
		cache.put(sharedCacheKey(i), approvedTemplate, nil)
	}

	cache.put(appCacheKey("app-new", "newest"), approvedTemplate, nil)
	cache.put(sharedCacheKey(1), approvedTemplate, nil)

	s.Len(cache.entries, maxCachedTemplates)
	_, found := cache.get(appCacheKey("app-new", "newest"))
	s.True(found)
}

// While the cache has room, one app's reads, failed ones included, never push another app's
// template out: past its share, an app drops one of its own entries. When the cache is full, an app
// can push out at most its share of other apps' entries, once. Defect caught: one app that reads
// made-up template names fills the shared cache and pushes out the templates of every other app,
// whose sessions then read Meta again against their own hourly limit.
func (s *TemplateCacheSuite) TestOneAppsReadsDoNotPushOutAnotherAppsTemplateWhileTheCacheHasRoom() {
	cache := newTemplateCache()
	kept := appCacheKey("app-a", "c1")
	cache.put(kept, approvedTemplate, nil)

	for i := range 10 * maxCachedTemplates {
		made := appCacheKey("app-b", "c2")
		made.name = "made_up_" + strconv.Itoa(i)
		cache.put(made, whatsapptemplate.Template{}, errors.New("meta does not list it"))
	}

	entry, found := cache.get(kept)
	s.Require().True(found)
	s.Equal(approvedTemplate, entry.template)
	s.Equal(maxCachedTemplatesPerApp+1, len(cache.entries))
}

// An app past its share drops its entry that expires first, and keeps the new one. Defect caught:
// the app's newest read dropped, or a random entry of it, so a template its lines read a second
// ago is read from Meta again.
func (s *TemplateCacheSuite) TestAnAppPastItsShareDropsItsEntryThatExpiresFirst() {
	synctest.Test(s.T(), func(t *testing.T) {
		cache := newTemplateCache()
		cache.put(appCacheKey("app-a", "first"), approvedTemplate, nil)
		time.Sleep(time.Second)
		for i := range maxCachedTemplatesPerApp - 1 {
			cache.put(appCacheKey("app-a", strconv.Itoa(i)), approvedTemplate, nil)
		}

		cache.put(appCacheKey("app-a", "newest"), approvedTemplate, nil)

		s.Equal(maxCachedTemplatesPerApp, len(cache.entries))
		_, found := cache.get(appCacheKey("app-a", "first"))
		s.False(found, "the entry that expires first is dropped")
		for _, connection := range []string{"newest", "0", strconv.Itoa(maxCachedTemplatesPerApp - 2)} {
			_, found := cache.get(appCacheKey("app-a", connection))
			s.True(found, connection)
		}
	})
}

// The entries of an app that expired and were dropped no longer count toward its share. Defect
// caught: a count that only grows, so an app whose templates expired once drops its fresh reads
// as if it were past its share.
func (s *TemplateCacheSuite) TestAnAppsExpiredEntriesLeaveItsShare() {
	synctest.Test(s.T(), func(t *testing.T) {
		cache := newTemplateCache()
		for i := range maxCachedTemplatesPerApp {
			cache.put(appCacheKey("app-a", "old-"+strconv.Itoa(i)), approvedTemplate, nil)
		}
		time.Sleep(templateTTL)
		for i := range maxCachedTemplatesPerApp {
			_, found := cache.get(appCacheKey("app-a", "old-"+strconv.Itoa(i)))
			s.Require().False(found)
		}

		for i := range maxCachedTemplatesPerApp {
			cache.put(appCacheKey("app-a", strconv.Itoa(i)), approvedTemplate, nil)
		}

		for i := range maxCachedTemplatesPerApp {
			_, found := cache.get(appCacheKey("app-a", strconv.Itoa(i)))
			s.Require().True(found, i)
		}
	})
}

// An app past its share drops its own entry even when another app's entry expires earlier.
// Defect caught: the drop looks at every app's entries, so an app that reads many templates pushes
// out a template another app read a second before.
func (s *TemplateCacheSuite) TestAnAppPastItsShareKeepsAnotherAppsEarlierEntry() {
	synctest.Test(s.T(), func(t *testing.T) {
		cache := newTemplateCache()
		other := appCacheKey("app-a", "other")
		cache.put(other, approvedTemplate, nil)
		time.Sleep(time.Second)
		for i := range maxCachedTemplatesPerApp {
			cache.put(appCacheKey("app-b", strconv.Itoa(i)), approvedTemplate, nil)
		}

		cache.put(appCacheKey("app-b", "newest"), approvedTemplate, nil)

		_, found := cache.get(other)
		s.True(found)
	})
}

// In a full cache, an app at its share drops its own entry and no other app's. Defect caught: the
// cache's bound is checked before the app's share, so an app at its share drops a random entry of
// any app.
func (s *TemplateCacheSuite) TestAnAppAtItsShareInAFullCacheDropsItsOwnEntry() {
	cache := newTemplateCache()
	for i := range maxCachedTemplates {
		cache.put(sharedCacheKey(i), approvedTemplate, nil)
	}
	s.Require().Len(cache.entries, maxCachedTemplates)
	before := map[string]int{}
	for app, n := range cache.perApp {
		before[app] = n
	}

	// Sixteen new keys, not one: under the mutant the dropped entry is a random one, and one put
	// leaves the counts equal 1 time in 4, when that entry is the app's own.
	for i := range 16 {
		cache.put(appCacheKey("app-0", "new-"+strconv.Itoa(i)), approvedTemplate, nil)
	}

	s.Equal(before, cache.perApp)
	s.Len(cache.entries, maxCachedTemplates)
}

// An app whose last entry expired has no count left. Defect caught: a count that stays at zero
// for every app that ever read, so the map grows with the apps and never shrinks.
func (s *TemplateCacheSuite) TestAnAppWithNoEntryLeftHasNoCount() {
	synctest.Test(s.T(), func(t *testing.T) {
		cache := newTemplateCache()
		cache.put(appCacheKey("app-a", "c1"), approvedTemplate, nil)
		time.Sleep(templateTTL)

		_, found := cache.get(appCacheKey("app-a", "c1"))

		s.False(found)
		s.Empty(cache.perApp)
	})
}

// A full cache drops the templates past their time before any other. Defect caught: a template
// read a second ago dropped while expired ones stay.
func (s *TemplateCacheSuite) TestAFullCacheDropsExpiredTemplatesFirst() {
	synctest.Test(s.T(), func(t *testing.T) {
		cache := newTemplateCache()
		for i := range maxCachedTemplates / 2 {
			old := sharedCacheKey(i)
			old.name = "old"
			cache.put(old, approvedTemplate, nil)
		}
		time.Sleep(templateTTL)
		for i := range maxCachedTemplates / 2 {
			cache.put(sharedCacheKey(i), approvedTemplate, nil)
		}

		cache.put(appCacheKey("app-new", "newest"), approvedTemplate, nil)

		s.Len(cache.entries, maxCachedTemplates/2+1)
		for i := range maxCachedTemplates / 2 {
			_, found := cache.get(sharedCacheKey(i))
			s.Require().True(found, "fresh %d", i)
		}
	})
}

// Sessions of one line that need the same template at the same time share one read from Meta.
// Defect caught: each session asks Meta for the template, so many sessions opening together multiply
// the reads of a line, which Meta limits per hour.
func (s *TemplateCacheSuite) TestSessionsThatNeedTheSameTemplateShareOneRead() {
	cache := newTemplateCache()
	var asked atomic.Int32
	release := make(chan struct{})
	fetch := func() (whatsapptemplate.Template, error) {
		asked.Add(1)
		<-release
		return approvedTemplate, nil
	}
	const sessions = 8
	var group sync.WaitGroup
	answers := make([]whatsapptemplate.Template, sessions)
	for i := range sessions {
		group.Add(1)
		go func() {
			defer group.Done()
			answers[i], _ = cache.read(s.T().Context(), cacheKey("c1"), fetch)
		}()
	}
	s.Eventually(func() bool {
		cache.mu.Lock()
		defer cache.mu.Unlock()
		return len(cache.reads) == 1
	}, 5*time.Second, time.Millisecond, "the first session started its read")
	close(release)
	group.Wait()

	s.EqualValues(1, asked.Load())
	for _, answer := range answers {
		s.Equal(approvedTemplate, answer)
	}
	s.Empty(cache.reads, "a finished read is forgotten")
}

// A failed read is kept for failedReadTTL: the sessions after it get the same failure without
// asking Meta, and the first session past that minute reads again. Defect caught: a failure that
// is not kept, so while Meta refuses or is down every session of the line reads it again; or one
// kept for the whole TTL, so a template created since stays unread for five minutes.
func (s *TemplateCacheSuite) TestAFailedReadIsKeptForAMinute() {
	synctest.Test(s.T(), func(t *testing.T) {
		cache := newTemplateCache()
		failed := errors.New("meta is down")
		var asked atomic.Int32
		fetch := func() (whatsapptemplate.Template, error) {
			if asked.Add(1) == 1 {
				return whatsapptemplate.Template{}, failed
			}
			return approvedTemplate, nil
		}

		for range 5 {
			_, err := cache.read(t.Context(), cacheKey("c1"), fetch)
			s.Require().ErrorIs(err, failed)
		}
		s.EqualValues(1, asked.Load(), "five sessions asked Meta once")

		time.Sleep(failedReadTTL - time.Second)
		_, err := cache.read(t.Context(), cacheKey("c1"), fetch)
		s.Require().ErrorIs(err, failed, "the failure is kept for its whole minute")

		time.Sleep(time.Second)
		template, err := cache.read(t.Context(), cacheKey("c1"), fetch)
		s.Require().NoError(err)
		s.Equal(approvedTemplate, template)
		s.EqualValues(2, asked.Load())
	})
}

// Reads of other templates do not wait for each other. Defect caught: one lock for all reads, so a
// slow template holds up the others.
func (s *TemplateCacheSuite) TestOtherTemplatesAreNotHeldUpByASlowRead() {
	cache := newTemplateCache()
	blocked := make(chan struct{})
	started := make(chan struct{})
	go func() {
		_, _ = cache.read(s.T().Context(), cacheKey("slow"), func() (whatsapptemplate.Template, error) {
			close(started)
			<-blocked
			return approvedTemplate, nil
		})
	}()
	<-started
	other, err := cache.read(s.T().Context(), cacheKey("other"), func() (whatsapptemplate.Template, error) {
		return approvedTemplate, nil
	})
	close(blocked)
	s.NoError(err)
	s.Equal(approvedTemplate, other)
}

// A read cut short by its own session is not kept, so the next session reads again. Defect caught:
// a person who hung up leaves every session of the line without the template's text for a minute.
func (s *TemplateCacheSuite) TestAReadItsSessionCancelledIsNotKept() {
	cache := newTemplateCache()
	ctx, cancel := context.WithCancel(s.T().Context())
	_, err := cache.read(ctx, cacheKey("c1"), func() (whatsapptemplate.Template, error) {
		cancel()
		return whatsapptemplate.Template{}, ctx.Err()
	})
	s.Require().ErrorIs(err, context.Canceled)

	_, found := cache.get(cacheKey("c1"))
	s.False(found)
}

// A read that took the whole describeTimeout is kept as Meta's failure, and a session that waited
// for it gets that failure without reading again. Defect caught: while Meta is slow, every session
// of the line waits the full three seconds before its reply.
func (s *TemplateCacheSuite) TestAReadThatRanOutOfTheDescriptionsTimeIsKept() {
	synctest.Test(s.T(), func(t *testing.T) {
		cache := newTemplateCache()
		first, cancelFirst := context.WithTimeoutCause(t.Context(), describeTimeout, errMetaTooSlow)
		defer cancelFirst()
		go func() {
			_, _ = cache.read(first, cacheKey("c1"), waitForContext(first))
		}()
		synctest.Wait()
		var asked atomic.Int32
		answer := make(chan error, 1)
		go func() {
			_, err := cache.read(t.Context(), cacheKey("c1"), func() (whatsapptemplate.Template, error) {
				asked.Add(1)
				return approvedTemplate, nil
			})
			answer <- err
		}()

		time.Sleep(describeTimeout)

		s.ErrorIs(<-answer, context.DeadlineExceeded)
		s.Zero(asked.Load(), "the waiting session did not read again")
		kept, found := cache.get(cacheKey("c1"))
		s.Require().True(found)
		s.ErrorIs(kept.err, context.DeadlineExceeded)
	})
}

// A session whose own context is cancelled while it waits for another session's read stops at
// once, before that read ends. Defect caught: a waiter that ignores its own cancellation and holds
// its session until the other session's read is done.
func (s *TemplateCacheSuite) TestAWaitingSessionStopsWhenItIsCancelled() {
	synctest.Test(s.T(), func(t *testing.T) {
		cache := newTemplateCache()
		release := make(chan struct{})
		defer close(release)
		go func() {
			_, _ = cache.read(t.Context(), cacheKey("c1"), func() (whatsapptemplate.Template, error) {
				<-release
				return approvedTemplate, nil
			})
		}()
		synctest.Wait()
		ctx, cancel := context.WithCancel(t.Context())
		answer := make(chan error, 1)
		go func() {
			_, err := cache.read(ctx, cacheKey("c1"), func() (whatsapptemplate.Template, error) {
				return approvedTemplate, nil
			})
			answer <- err
		}()
		synctest.Wait()

		cancel()
		synctest.Wait()

		select {
		case err := <-answer:
			s.ErrorIs(err, context.Canceled)
		default:
			s.Fail("the cancelled session still waits for the other session's read")
		}
	})
}

// A warn line about an app's templates is logged at most once a minute, for each kind of line
// and app. Defect caught: a warn on every session of a line whose reads fail, or one app's warn
// hiding another's.
func (s *TemplateCacheSuite) TestAWarnIsDueOnceAMinutePerApp() {
	synctest.Test(s.T(), func(t *testing.T) {
		cache := newTemplateCache()
		s.True(cache.warnDue("describe", "app-a"))
		s.False(cache.warnDue("describe", "app-a"))
		s.True(cache.warnDue("describe", "app-b"), "another app")
		s.True(cache.warnDue("refusal", "app-a"), "another kind of line")

		time.Sleep(time.Minute)
		s.True(cache.warnDue("describe", "app-a"))
	})
}

// The warn line of a description that fails is throttled by app, not by connection: a second
// line of the same app within the minute logs nothing, and another app's line logs. Defect caught:
// a throttle keyed by connection, whose map gains a key for every connection whose reads ever
// failed and keeps it for the life of the router.
func (s *TemplateCacheSuite) TestADescriptionsWarnIsThrottledByApp() {
	var logged bytes.Buffer
	bridge := &Bridge{logger: slog.New(slog.NewTextHandler(&logged, nil)), templateCache: newTemplateCache()}
	listed := []store.WhatsAppTemplate{{Name: "a", Language: "en_US"}}
	describe := func(app, connection string) {
		bridge.described(s.T().Context(), store.ChannelThread{CustomerID: app, ConnectionID: connection},
			store.ConnectorConnection{ID: connection, CustomerID: app, AuthScheme: "unregistered"}, listed)
	}

	describe("app-a", "c1")
	describe("app-a", "c2")
	describe("app-b", "c3")

	warned := strings.Count(logged.String(), "could not read the text of WhatsApp templates")
	s.Equal(2, warned)
	s.Contains(logged.String(), "connection=c1")
	s.NotContains(logged.String(), "connection=c2")
	s.Contains(logged.String(), "connection=c3")
}

// A session that waits for a read ends with its own context, and one whose read panics does not
// leave the others waiting.
// Defect caught: a waiter stuck for good behind a read that never answers.
func (s *TemplateCacheSuite) TestASessionThatWaitsEndsWithItsContextOrWhenTheReadPanics() {
	synctest.Test(s.T(), func(t *testing.T) {
		cache := newTemplateCache()
		release := make(chan struct{})
		first := make(chan struct{})
		go func() {
			defer func() {
				_ = recover()
				close(first)
			}()
			_, _ = cache.read(t.Context(), cacheKey("c1"), func() (whatsapptemplate.Template, error) {
				<-release
				panic("a bug in the read")
			})
		}()
		synctest.Wait()

		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		_, err := cache.read(ctx, cacheKey("c1"), func() (whatsapptemplate.Template, error) { return approvedTemplate, nil })
		s.ErrorIs(err, context.Canceled)

		waiting := make(chan error, 1)
		go func() {
			_, err := cache.read(t.Context(), cacheKey("c1"), func() (whatsapptemplate.Template, error) {
				return approvedTemplate, nil
			})
			waiting <- err
		}()
		synctest.Wait()
		close(release)
		synctest.Wait()

		s.ErrorIs(<-waiting, errReadStopped)
		<-first
		s.Empty(cache.reads)
	})
}

type readAnswer struct {
	template whatsapptemplate.Template
	err      error
}

// waitForContext is a read from Meta that answers only when its session's context ends.
func waitForContext(ctx context.Context) func() (whatsapptemplate.Template, error) {
	return func() (whatsapptemplate.Template, error) {
		<-ctx.Done()
		return whatsapptemplate.Template{}, ctx.Err()
	}
}

// waitBehindFirstRead starts a session that reads cacheKey("c1") with ctx while first runs the read,
// and returns what that session gets. It must run in a synctest bubble.
func waitBehindFirstRead(cache *templateCache, first context.Context, ctx context.Context) chan readAnswer {
	go func() {
		_, _ = cache.read(first, cacheKey("c1"), waitForContext(first))
	}()
	synctest.Wait()
	answer := make(chan readAnswer, 1)
	go func() {
		template, err := cache.read(ctx, cacheKey("c1"), func() (whatsapptemplate.Template, error) {
			return approvedTemplate, nil
		})
		answer <- readAnswer{template: template, err: err}
	}()
	synctest.Wait()
	return answer
}

// A session that waits for another session's read reads again when that session is cancelled.
// Defect caught: the waiting session gets the other one's context.Canceled and lists the template
// by its name only, while its own time is not up.
func (s *TemplateCacheSuite) TestAWaitingSessionReadsAgainWhenTheFirstIsCancelled() {
	synctest.Test(s.T(), func(t *testing.T) {
		cache := newTemplateCache()
		first, cancel := context.WithCancel(t.Context())
		answer := waitBehindFirstRead(cache, first, t.Context())

		cancel()

		got := <-answer
		s.NoError(got.err)
		s.Equal(approvedTemplate, got.template)
		_, kept := cache.get(cacheKey("c1"))
		s.True(kept, "the second read keeps the template")
	})
}

// A session with 5 s left that waits for a read whose session had 100 ms reads again when those
// 100 ms are up. Defect caught: the waiting session gets context.DeadlineExceeded at 100 ms.
func (s *TemplateCacheSuite) TestAWaitingSessionReadsAgainWhenTheFirstRunsOutOfTime() {
	synctest.Test(s.T(), func(t *testing.T) {
		cache := newTemplateCache()
		first, cancelFirst := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancelFirst()
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		answer := waitBehindFirstRead(cache, first, ctx)

		time.Sleep(100 * time.Millisecond)

		got := <-answer
		s.NoError(got.err)
		s.Equal(approvedTemplate, got.template)
	})
}

// endedWhenSet is a context that reports Canceled from Err once end is called. Its Done channel never
// closes, so a session that waits with it learns of the end only by asking Err.
type endedWhenSet struct {
	context.Context
	ended atomic.Bool
}

func (c *endedWhenSet) Done() <-chan struct{} { return nil }

func (c *endedWhenSet) Err() error {
	if c.ended.Load() {
		return context.Canceled
	}
	return nil
}

// A session whose own context ended while it waited does not read again for the session it waited
// for. Defect caught: the waiter sees the first read end, becomes the reader and calls Meta with a
// context that is already done.
func (s *TemplateCacheSuite) TestAWaitingSessionWhoseContextEndedDoesNotReadAgain() {
	synctest.Test(s.T(), func(t *testing.T) {
		cache := newTemplateCache()
		first, cancelFirst := context.WithCancel(t.Context())
		waiter := &endedWhenSet{Context: t.Context()}
		var fetches atomic.Int32
		go func() {
			_, _ = cache.read(first, cacheKey("c1"), func() (whatsapptemplate.Template, error) {
				<-first.Done()
				fetches.Add(1)
				waiter.ended.Store(true)
				return whatsapptemplate.Template{}, first.Err()
			})
		}()
		synctest.Wait()
		answer := make(chan error, 1)
		go func() {
			_, err := cache.read(waiter, cacheKey("c1"), func() (whatsapptemplate.Template, error) {
				fetches.Add(1)
				return approvedTemplate, nil
			})
			answer <- err
		}()
		synctest.Wait()

		cancelFirst()
		synctest.Wait()

		s.ErrorIs(<-answer, context.Canceled)
		s.EqualValues(1, fetches.Load(), "only the first session's read ran")
	})
}

// A session that waits for a read Meta failed gets that failure and does not ask Meta again.
// Defect caught: every waiting session reads again after any failure, so a slow or failing Meta
// gets one read from each session that opens.
func (s *TemplateCacheSuite) TestAWaitingSessionGetsMetasFailureWithoutReadingAgain() {
	synctest.Test(s.T(), func(t *testing.T) {
		cache := newTemplateCache()
		failed := errors.New("meta is down")
		release := make(chan struct{})
		go func() {
			_, _ = cache.read(t.Context(), cacheKey("c1"), func() (whatsapptemplate.Template, error) {
				<-release
				return whatsapptemplate.Template{}, failed
			})
		}()
		synctest.Wait()
		var asked atomic.Int32
		answer := make(chan error, 1)
		go func() {
			_, err := cache.read(t.Context(), cacheKey("c1"), func() (whatsapptemplate.Template, error) {
				asked.Add(1)
				return approvedTemplate, nil
			})
			answer <- err
		}()
		synctest.Wait()

		close(release)

		s.ErrorIs(<-answer, failed)
		s.Zero(asked.Load())
	})
}

// stubResolver and stubScheme stand in for what a bridge needs to build a client and never use.
type stubResolver struct{ core.Resolver }

type stubScheme struct{ core.Scheme }

// A template whose read panics counts as unread. The panic here is a bridge with no cache, which
// stops each read at its first use of it; goroutine.Go recovers it and logs it.
// Defect caught: the read that panicked left no failure, so the warning said every template was read.
func (s *TemplateCacheSuite) TestATemplateWhoseReadPanicsCountsAsUnread() {
	transports, err := core.NewTransports(core.TransportsConfig{Resolver: stubResolver{}})
	s.Require().NoError(err)
	bridge := &Bridge{schemes: map[string]core.Scheme{"api_key": stubScheme{}}, transports: transports}
	listed := []whatsapptemplate.Template{{Name: "a", Language: "en_US"}, {Name: "b", Language: "en_US"}}

	unread, failure := bridge.readText(s.T().Context(), store.ChannelThread{},
		store.ConnectorConnection{AuthScheme: "api_key"}, listed)

	s.Equal(2, unread)
	s.ErrorIs(failure, errUnread)
	s.Equal([]whatsapptemplate.Template{{Name: "a", Language: "en_US"}, {Name: "b", Language: "en_US"}}, listed,
		"a template that was not read keeps its name and language")
}
