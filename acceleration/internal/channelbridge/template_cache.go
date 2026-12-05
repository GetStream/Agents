package channelbridge

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/channelbridge/whatsapptemplate"
	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/core"
	"github.com/GetStream/Vision-Agents/acceleration/internal/quota"
)

// templateTTL is how long the bridge uses a template it read from Meta before it reads it again.
// A session opens on every turn of a thread, and Meta allows 5000 reads of message_templates an
// hour per app and active WABA, 200 for a WABA with no registered number
// (https://developers.facebook.com/docs/graph-api/overview/rate-limiting/). Five minutes is our
// choice: a line then reads each of its templates at most 12 times an hour on each router. Only the
// tool's description uses the cache. A send reads its template from Meta, so a template Meta paused
// or moved to another category within the five minutes is refused.
const templateTTL = 5 * time.Minute

// failedReadTTL is how long the bridge keeps a read that got no template: Meta refused it, did not
// list the template, or did not answer within describeTimeout. One minute is our choice. A template
// created since, or a Meta that is back, is read again within a minute, and a line reads such a
// template at most 60 times an hour on each router instead of once per session.
const failedReadTTL = time.Minute

// maxCachedTemplates bounds how many templates one router keeps. It is our choice: a binding lists
// at most 32 templates (api.WhatsAppTemplate's maxItems), so this holds every template of 128 such
// lines, and a template is small (the largest of the test account is 1185 bytes as JSON).
const maxCachedTemplates = 4096

// templateKey names one template of one connection. The customer and the connection keep each
// customer's templates apart. The WABA is part of it, so a connection saved again with another
// account reads that account's templates.
type templateKey struct {
	connection core.ConnectionRef
	waba       string
	name       string
	language   string
}

// templateCache holds what the bridge read from Meta: a template for templateTTL, whatever its
// status, and a read that failed for failedReadTTL. Its owner is the Bridge. It starts no
// goroutine: an entry past its time is dropped when it is read, or when the cache is full.
type templateCache struct {
	mu      sync.Mutex
	entries map[templateKey]cachedTemplate
	// reads are the reads from Meta that run now, one for each template. A session that needs a
	// template while it is read waits for that read, so two sessions of a line do not both ask Meta.
	reads map[templateKey]*templateRead
	// warnings throttles the warn lines of template reads (warnDue), since every session of a line
	// whose reads fail would log them again.
	warnings quota.Throttle
}

// templateRead is one read from Meta that others may wait for. Its result is set before done
// closes.
type templateRead struct {
	done     chan struct{}
	template whatsapptemplate.Template
	err      error
	// callerEnded is whether the read failed after the call that ran it was cancelled or ran out of
	// its own time. That error is the caller's, so a waiter with time left reads again and the cache
	// keeps nothing.
	callerEnded bool
}

// errReadStopped is what a session that waited gets when the read it waited for ended without an
// answer, because its code panicked.
var errReadStopped = errors.New("channelbridge: the read of the template ended without an answer")

type cachedTemplate struct {
	template whatsapptemplate.Template
	// err is why the read got no template. The cache keeps it, so the sessions of a line do not each
	// ask Meta again while it refuses or is down.
	err     error
	expires time.Time
}

func newTemplateCache() *templateCache {
	return &templateCache{entries: map[templateKey]cachedTemplate{}, reads: map[templateKey]*templateRead{}}
}

// read returns the template or the error kept under key. When nothing is kept, it calls fetch and
// keeps its answer. A second call for the same key while fetch runs waits for that answer and
// returns it, an error included. The read runs under the first call's ctx, so it fails when that
// call is cancelled or runs out of time. A waiter then reads again under its own ctx, so one
// session's short budget does not cost another session the text of its template. A ctx that ran
// out of describeTimeout (errMetaTooSlow) is the exception: Meta took the whole time, so that
// failure is Meta's and is kept.
func (c *templateCache) read(ctx context.Context, key templateKey,
	fetch func() (whatsapptemplate.Template, error)) (whatsapptemplate.Template, error) {
	for {
		if err := ctx.Err(); err != nil {
			return whatsapptemplate.Template{}, err
		}
		c.mu.Lock()
		if entry, found := c.kept(key); found {
			c.mu.Unlock()
			return entry.template, entry.err
		}
		running, found := c.reads[key]
		if !found {
			break
		}
		c.mu.Unlock()
		select {
		case <-running.done:
		case <-ctx.Done():
			return whatsapptemplate.Template{}, ctx.Err()
		}
		if !running.callerEnded {
			return running.template, running.err
		}
	}
	read := &templateRead{done: make(chan struct{}), err: errReadStopped}
	c.reads[key] = read
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.reads, key)
		c.mu.Unlock()
		close(read.done)
	}()
	read.template, read.err = fetch()
	read.callerEnded = read.err != nil && ctx.Err() != nil && !errors.Is(context.Cause(ctx), errMetaTooSlow)
	if !read.callerEnded {
		c.put(key, read.template, read.err)
	}
	return read.template, read.err
}

// get returns what is kept under key, if it was kept less than its time ago.
func (c *templateCache) get(key templateKey) (cachedTemplate, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.kept(key)
}

// kept is get for a caller that holds c.mu.
func (c *templateCache) kept(key templateKey) (cachedTemplate, bool) {
	entry, found := c.entries[key]
	if !found {
		return cachedTemplate{}, false
	}
	if !time.Now().Before(entry.expires) {
		delete(c.entries, key)
		return cachedTemplate{}, false
	}
	return entry, true
}

// put keeps the answer of a read under key: template for templateTTL, or err for failedReadTTL.
// A template is kept whatever its status, since only the tool's description reads the cache and a
// send reads the status from Meta itself.
func (c *templateCache) put(key templateKey, template whatsapptemplate.Template, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if _, found := c.entries[key]; !found && len(c.entries) >= maxCachedTemplates {
		c.makeRoom(now)
	}
	ttl := templateTTL
	if err != nil {
		ttl = failedReadTTL
	}
	c.entries[key] = cachedTemplate{template: template, err: err, expires: now.Add(ttl)}
}

// warnDue is whether a warn line about the templates of connection may be logged now, at most
// once a minute for each kind of line and connection (quota.Throttle, as logging.md asks).
func (c *templateCache) warnDue(kind, connection string) bool {
	return c.warnings.Due(kind+"/"+connection, time.Minute)
}

// makeRoom drops the entries past their time, or one entry when none is. Go's map order is
// random, so that entry is a random one.
func (c *templateCache) makeRoom(now time.Time) {
	for key, entry := range c.entries {
		if !now.Before(entry.expires) {
			delete(c.entries, key)
		}
	}
	if len(c.entries) < maxCachedTemplates {
		return
	}
	for key := range c.entries {
		delete(c.entries, key)
		return
	}
}
