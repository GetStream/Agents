package channelbridge

import (
	"context"
	"errors"
	"strconv"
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
	return templateKey{connection: core.ConnectionRef{CustomerID: "customer-a", ConnectionID: connection}, waba: "waba-1",
		name: approvedTemplate.Name, language: approvedTemplate.Language}
}

// A template is used until templateTTL has passed since it was read, and read again after.
// Defect caught: an entry that never expires, so a template edited on Meta is never read again.
func (s *TemplateCacheSuite) TestATemplateIsKeptForTheTTL() {
	synctest.Test(s.T(), func(t *testing.T) {
		cache := newTemplateCache()
		cache.put(cacheKey("c1"), approvedTemplate)

		time.Sleep(templateTTL - time.Second)
		kept, found := cache.get(cacheKey("c1"))
		s.True(found)
		s.Equal(approvedTemplate, kept)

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
	cache.put(cacheKey("c1"), approvedTemplate)

	otherCustomer := cacheKey("c1")
	otherCustomer.connection.CustomerID = "customer-b"
	otherWABA := cacheKey("c1")
	otherWABA.waba = "waba-2"
	for _, key := range []templateKey{cacheKey("c2"), otherCustomer, otherWABA} {
		_, found := cache.get(key)
		s.False(found, "%+v", key)
	}
}

// A template Meta does not send now is not kept, so the next call reads its status again.
// Defect caught: a paused template kept for the TTL after Meta approved it again.
func (s *TemplateCacheSuite) TestATemplateThatIsNotApprovedIsNotKept() {
	cache := newTemplateCache()
	paused := approvedTemplate
	paused.Status = "PAUSED"

	cache.put(cacheKey("c1"), paused)

	_, found := cache.get(cacheKey("c1"))
	s.False(found)
}

// A send that reads a template Meta paused since the cache kept it drops the kept one. Defect
// caught: the next tool description still lists the template as it was before the pause.
func (s *TemplateCacheSuite) TestATemplatePausedSinceItWasKeptIsDropped() {
	cache := newTemplateCache()
	cache.put(cacheKey("c1"), approvedTemplate)
	paused := approvedTemplate
	paused.Status = "PAUSED"

	cache.put(cacheKey("c1"), paused)

	_, found := cache.get(cacheKey("c1"))
	s.False(found)
}

// A full cache holds maxCachedTemplates and still keeps the newest template. Defect caught: a
// cache that grows with every connection the router serves.
func (s *TemplateCacheSuite) TestAFullCacheStaysAtItsBound() {
	cache := newTemplateCache()
	for i := range maxCachedTemplates {
		cache.put(cacheKey(strconv.Itoa(i)), approvedTemplate)
	}

	cache.put(cacheKey("newest"), approvedTemplate)
	cache.put(cacheKey("1"), approvedTemplate)

	s.Len(cache.entries, maxCachedTemplates)
	_, found := cache.get(cacheKey("newest"))
	s.True(found)
}

// A full cache drops the templates past their time before any other. Defect caught: a template
// read a second ago dropped while expired ones stay.
func (s *TemplateCacheSuite) TestAFullCacheDropsExpiredTemplatesFirst() {
	synctest.Test(s.T(), func(t *testing.T) {
		cache := newTemplateCache()
		for i := range maxCachedTemplates / 2 {
			cache.put(cacheKey("old-"+strconv.Itoa(i)), approvedTemplate)
		}
		time.Sleep(templateTTL)
		for i := range maxCachedTemplates / 2 {
			cache.put(cacheKey("fresh-"+strconv.Itoa(i)), approvedTemplate)
		}

		cache.put(cacheKey("newest"), approvedTemplate)

		s.Len(cache.entries, maxCachedTemplates/2+1)
		for i := range maxCachedTemplates / 2 {
			_, found := cache.get(cacheKey("fresh-" + strconv.Itoa(i)))
			s.Require().True(found, "fresh-%d", i)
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
			answers[i], _ = cache.read(context.Background(), cacheKey("c1"), fetch)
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

// Reads of other templates do not wait for each other, and a failed read is not kept.
// Defect caught: one lock for all reads, so a slow template holds up the others, or a failure that
// stays for every later session.
func (s *TemplateCacheSuite) TestAFailedReadIsNotKeptAndOtherTemplatesAreNotHeldUp() {
	cache := newTemplateCache()
	failed := errors.New("meta is down")
	_, err := cache.read(context.Background(), cacheKey("c1"), func() (whatsapptemplate.Template, error) {
		return whatsapptemplate.Template{}, failed
	})
	s.ErrorIs(err, failed)

	template, err := cache.read(context.Background(), cacheKey("c1"), func() (whatsapptemplate.Template, error) {
		return approvedTemplate, nil
	})
	s.NoError(err)
	s.Equal(approvedTemplate, template)

	blocked := make(chan struct{})
	started := make(chan struct{})
	go func() {
		_, _ = cache.read(context.Background(), cacheKey("slow"), func() (whatsapptemplate.Template, error) {
			close(started)
			<-blocked
			return approvedTemplate, nil
		})
	}()
	<-started
	other, err := cache.read(context.Background(), cacheKey("other"), func() (whatsapptemplate.Template, error) {
		return approvedTemplate, nil
	})
	close(blocked)
	s.NoError(err)
	s.Equal(approvedTemplate, other)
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
			_, _ = cache.read(context.Background(), cacheKey("c1"), func() (whatsapptemplate.Template, error) {
				<-release
				panic("a bug in the read")
			})
		}()
		synctest.Wait()

		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := cache.read(ctx, cacheKey("c1"), func() (whatsapptemplate.Template, error) { return approvedTemplate, nil })
		s.ErrorIs(err, context.Canceled)

		waiting := make(chan error, 1)
		go func() {
			_, err := cache.read(context.Background(), cacheKey("c1"), func() (whatsapptemplate.Template, error) {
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

	unread, failure := bridge.readText(context.Background(), store.ChannelThread{},
		store.ConnectorConnection{AuthScheme: "api_key"}, listed)

	s.Equal(2, unread)
	s.ErrorIs(failure, errUnread)
	s.Equal([]whatsapptemplate.Template{{Name: "a", Language: "en_US"}, {Name: "b", Language: "en_US"}}, listed,
		"a template that was not read keeps its name and language")
}
