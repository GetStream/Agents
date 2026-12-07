package mem0

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/llm"
	"github.com/GetStream/Vision-Agents/acceleration/internal/memory"
)

// extracting stands in for mem0 as it behaves: an add is queued and answered PENDING, and its
// memory is written, and listed, only once extraction has taken extractFor. Its event reads
// PENDING until then and SUCCEEDED after.
type extracting struct {
	server     *httptest.Server
	extractFor time.Duration

	mu       sync.Mutex
	events   map[string]queuedAdd
	memories map[string]extracted
	polls    int
	// lost are events it answers 404 for, as for an event mem0 no longer keeps.
	lost map[string]bool
	// addTakes and readTakes are how long an add and a read of an event take to be answered.
	addTakes, readTakes time.Duration
}

type queuedAdd struct {
	appID, runID string
	at           time.Time
	written      bool
}

type extracted struct{ appID, runID string }

func newExtracting(extractFor time.Duration) *extracting {
	e := &extracting{extractFor: extractFor, events: map[string]queuedAdd{}, memories: map[string]extracted{}, lost: map[string]bool{}}
	e.server = httptest.NewServer(http.HandlerFunc(e.serve))
	return e
}

func (e *extracting) serve(w http.ResponseWriter, r *http.Request) {
	e.mu.Lock()
	addTakes, readTakes := e.addTakes, e.readTakes
	e.mu.Unlock()
	switch {
	case r.URL.Path == "/v3/memories/add/":
		time.Sleep(addTakes)
	case strings.HasPrefix(r.URL.Path, "/v1/event/"):
		time.Sleep(readTakes)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.extract()
	var body map[string]any
	raw, _ := io.ReadAll(r.Body)
	_ = json.Unmarshal(raw, &body)
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/v3/memories/add/":
		id := fmt.Sprintf("event-%d", len(e.events)+1)
		e.events[id] = queuedAdd{appID: body["app_id"].(string), runID: body["run_id"].(string), at: time.Now()}
		_, _ = fmt.Fprintf(w, `{"event_id":%q,"status":"PENDING"}`, id)
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/event/"):
		e.polls++
		id := strings.Trim(strings.TrimPrefix(r.URL.Path, "/v1/event/"), "/")
		event, found := e.events[id]
		if !found || e.lost[id] {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"detail":"Event not found or you don't have permission to access it."}`))
			return
		}
		status := "PENDING"
		if event.written {
			status = addSucceeded
		}
		_, _ = fmt.Fprintf(w, `{"id":%q,"status":%q}`, id, status)
	case r.Method == http.MethodPost && r.URL.Path == "/v3/memories/":
		filters, _ := body["filters"].(map[string]any)
		var results []string
		for id, held := range e.memories {
			if held.appID == filters["app_id"] && held.runID == filters["run_id"] {
				results = append(results, fmt.Sprintf(`{"id":%q,"memory":"likes tea"}`, id))
			}
		}
		_, _ = fmt.Fprintf(w, `{"results":[%s],"next":null}`, strings.Join(results, ","))
	case r.Method == http.MethodDelete && r.URL.Path == "/v1/batch/":
		for _, deleted := range body["memories"].([]any) {
			delete(e.memories, deleted.(map[string]any)["memory_id"].(string))
		}
		_, _ = w.Write([]byte(`{"message":"ok"}`))
	default:
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{}`))
	}
}

// extract writes the memory of every add whose extraction has finished. e.mu is held.
func (e *extracting) extract() {
	for id, event := range e.events {
		if !event.written && time.Since(event.at) >= e.extractFor {
			event.written = true
			e.events[id] = event
			e.memories["memory-of-"+id] = extracted{appID: event.appID, runID: event.runID}
		}
	}
}

// kept is how many memories of runID mem0 holds once every add queued so far is extracted.
func (e *extracting) kept(runID string) int {
	time.Sleep(e.extractFor)
	e.mu.Lock()
	defer e.mu.Unlock()
	e.extract()
	count := 0
	for _, held := range e.memories {
		if held.runID == runID {
			count++
		}
	}
	return count
}

// queued is a Pending kept in this process, as the store's is kept in Redis.
type queued struct {
	mu    sync.Mutex
	notes map[string]map[string]time.Time
	// failing is what every call answers with, and slow makes every call wait for its context.
	failing error
	slow    bool
}

func (q *queued) answer(ctx context.Context) error {
	if q.slow {
		// A Redis that never answers, bounded so that a call nothing bounds fails the test
		// rather than hanging it.
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
			return errors.New("redis: i/o timeout")
		}
	}
	return q.failing
}

func (q *queued) Adding(ctx context.Context, appID, runID, marker string) error {
	if err := q.answer(ctx); err != nil {
		return err
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.notes[appID+"/"+runID] == nil {
		q.notes[appID+"/"+runID] = map[string]time.Time{}
	}
	q.notes[appID+"/"+runID][marker] = time.Now()
	return nil
}

func (q *queued) Queued(ctx context.Context, appID, runID, marker, eventID string) error {
	if err := q.answer(ctx); err != nil {
		return err
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	delete(q.notes[appID+"/"+runID], marker)
	if eventID != "" {
		q.notes[appID+"/"+runID][eventID] = time.Now()
	}
	return nil
}

func (q *queued) Of(ctx context.Context, appID, runID string) (map[string]time.Time, error) {
	if err := q.answer(ctx); err != nil {
		return nil, err
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	return maps.Clone(q.notes[appID+"/"+runID]), nil
}

func (q *queued) Settled(ctx context.Context, appID, runID string, notes []string) error {
	if err := q.answer(ctx); err != nil {
		return err
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, note := range notes {
		delete(q.notes[appID+"/"+runID], note)
	}
	return nil
}

type ForgetRunSuite struct {
	suite.Suite
	ctx      context.Context
	platform *extracting
	pending  *queued
	store    *Store
	scope    memory.Scope
}

func TestForgetRunSuite(t *testing.T) {
	suite.Run(t, new(ForgetRunSuite))
}

func (s *ForgetRunSuite) SetupTest() {
	s.ctx = context.Background()
	s.platform = newExtracting(300 * time.Millisecond)
	s.pending = &queued{notes: map[string]map[string]time.Time{}}
	s.T().Cleanup(s.platform.server.Close)
	store, err := New(Options{
		APIKey: "test-key", BaseURL: s.platform.server.URL, Logger: slog.New(slog.DiscardHandler),
		Pending: s.pending,
	})
	s.Require().NoError(err)
	store.settlePoll = 20 * time.Millisecond
	s.store = store
	s.scope = memory.Scope{AppID: "acme", UserID: "alice", AgentID: "support", RunID: "session-1"}
}

func (s *ForgetRunSuite) remember() {
	_, err := s.store.Remember(s.ctx, s.scope, []llm.Message{{Role: llm.User, Content: "I like tea"}})
	s.Require().NoError(err)
}

// AI-4845: a session deleted right after its last exchange kept what mem0 extracted from it,
// because the extraction was written after the deletion had listed nothing. The deletion now
// waits for the run's queued adds, so nothing of the session is left once they are written.
func (s *ForgetRunSuite) TestASessionForgottenWhileItsExchangeIsExtractedKeepsNothing() {
	s.remember()

	_, err := s.store.ForgetRun(s.ctx, "acme", "session-1")

	s.Require().NoError(err)
	s.Zero(s.platform.kept("session-1"), "the memory extracted after the deletion began is deleted too")
}

// A deletion that cannot wait for the extraction to end fails, so the session is kept to be
// deleted again, rather than reporting it forgotten while a memory is still to be written.
func (s *ForgetRunSuite) TestAnExtractionThatOutlastsTheWaitFailsTheDeletion() {
	s.store.settleWithin = 50 * time.Millisecond
	s.remember()

	_, err := s.store.ForgetRun(s.ctx, "acme", "session-1")

	s.Require().ErrorIs(err, ErrStillExtracting)
	s.store.settleWithin = time.Second
	_, err = s.store.ForgetRun(s.ctx, "acme", "session-1")
	s.Require().NoError(err, "deleting again once it is written")
	s.Zero(s.platform.kept("session-1"))
}

// An event mem0 no longer knows has nothing left to write, so it does not hold the deletion, and
// the refused look at it is not billed.
func (s *ForgetRunSuite) TestAnEventMem0NoLongerKnowsDoesNotHoldTheDeletion() {
	s.remember()
	s.platform.mu.Lock()
	s.platform.lost["event-1"] = true
	s.platform.mu.Unlock()

	billed, err := s.store.ForgetRun(s.ctx, "acme", "session-1")

	s.Require().NoError(err)
	s.Equal(1, s.platform.polls)
	s.EqualValues(1, billed.Requests, "the listing that finds nothing")
}

// Each look at an event mem0 answers is a request it counts, so it is billed with the deletion.
func (s *ForgetRunSuite) TestEveryLookAtAnEventIsBilled() {
	s.remember()

	billed, err := s.store.ForgetRun(s.ctx, "acme", "session-1")

	s.Require().NoError(err)
	s.platform.mu.Lock()
	polls := s.platform.polls
	s.platform.mu.Unlock()
	s.Positive(polls)
	s.EqualValues(polls+3, billed.Requests, "the looks, then a listing, a delete and the listing that finds nothing")
}

// Another session's queued add does not hold this one's deletion.
func (s *ForgetRunSuite) TestAnotherSessionsExtractionDoesNotHoldTheDeletion() {
	other := s.scope
	other.RunID = "session-2"
	_, err := s.store.Remember(s.ctx, other, []llm.Message{{Role: llm.User, Content: "I like coffee"}})
	s.Require().NoError(err)

	_, err = s.store.ForgetRun(s.ctx, "acme", "session-1")

	s.Require().NoError(err)
	s.Zero(s.platform.polls)
	s.Equal(1, s.platform.kept("session-2"))
}

// A look at an event that mem0 does not answer is tried again, as the next may be answered.
func (s *ForgetRunSuite) TestALookMem0DoesNotAnswerIsTriedAgain() {
	s.remember()
	failing := s.platform.server.Config.Handler
	var failed bool
	s.platform.server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v1/event/") && !failed {
			failed = true
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		failing.ServeHTTP(w, r)
	})

	_, err := s.store.ForgetRun(s.ctx, "acme", "session-1")

	s.Require().NoError(err)
	s.True(failed)
	s.Zero(s.platform.kept("session-1"))
}

// Concern 1 of the pre-merge review: a long session leaves an event per exchange, and read one
// after another they outlasted the wait. They are read settleReads at a time.
func (s *ForgetRunSuite) TestALongSessionsEventsAreReadTogetherWithinTheWait() {
	s.store.settleWithin = 1500 * time.Millisecond
	for range 24 {
		s.remember()
	}
	s.platform.mu.Lock()
	s.platform.readTakes = 150 * time.Millisecond
	s.platform.mu.Unlock()

	_, err := s.store.ForgetRun(s.ctx, "acme", "session-1")

	s.Require().NoError(err, "24 reads of 150 ms one after another take 3.6 s")
	s.Zero(s.platform.kept("session-1"))
}

// Concern 2: with the notes unreadable, a deletion forgets at once, as before the notes, rather
// than refusing every deletion while Redis is down.
func (s *ForgetRunSuite) TestNotesThatCannotBeReadDoNotStopTheDeletion() {
	s.remember()
	time.Sleep(s.platform.extractFor)
	s.pending.failing = errors.New("redis: connection refused")

	_, err := s.store.ForgetRun(s.ctx, "acme", "session-1")

	s.Require().NoError(err)
	s.Zero(s.platform.kept("session-1"), "what was extracted by then is deleted")
}

// Concern 2: a Redis that does not answer holds neither an add nor a deletion past noteWait.
func (s *ForgetRunSuite) TestNotesThatDoNotAnswerHoldNothingLong() {
	s.store.noteWait = 50 * time.Millisecond
	s.pending.slow = true

	started := time.Now()
	s.remember()
	_, err := s.store.ForgetRun(s.ctx, "acme", "session-1")

	s.Require().NoError(err)
	s.Less(time.Since(started), time.Second, "the add, its two notes and the read of the notes wait 50 ms each")
}

// Concern 3: a session that ends on its own is let go of before its writer has sent its last
// exchange. A deletion while that add is in flight waits for it, as its note is written before
// it is sent.
func (s *ForgetRunSuite) TestAnAddInFlightIsWaitedFor() {
	s.platform.mu.Lock()
	s.platform.addTakes = 300 * time.Millisecond
	s.platform.mu.Unlock()
	sent := make(chan struct{})
	go func() {
		defer close(sent)
		_, err := s.store.Remember(s.ctx, s.scope, []llm.Message{{Role: llm.User, Content: "I like tea"}})
		s.Assert().NoError(err)
	}()
	time.Sleep(100 * time.Millisecond)

	_, err := s.store.ForgetRun(s.ctx, "acme", "session-1")

	s.Require().NoError(err)
	<-sent
	s.Zero(s.platform.kept("session-1"))
}

// An add whose router stopped before it named its event is not waited for past addingFor.
func (s *ForgetRunSuite) TestAnAddThatNeverNamedItsEventIsNotWaitedFor() {
	s.Require().NoError(s.pending.Adding(s.ctx, "acme", "session-1", addingPrefix+"lost"))
	s.pending.notes["acme/session-1"][addingPrefix+"lost"] = time.Now().Add(-addingFor)

	_, err := s.store.ForgetRun(s.ctx, "acme", "session-1")

	s.Require().NoError(err)
	s.Empty(s.pending.notes["acme/session-1"], "its note is dropped")
}

// Concern 4: a deadline on the deletion leaves forgetReserve for listing and deleting, so the
// wait gives up in time to answer.
func (s *ForgetRunSuite) TestADeadlineLeavesRoomToAnswer() {
	s.platform.extractFor = 5 * time.Second
	s.store.forgetReserve = 300 * time.Millisecond
	s.remember()
	ctx, cancel := context.WithTimeout(s.ctx, 500*time.Millisecond)
	defer cancel()

	_, err := s.store.ForgetRun(ctx, "acme", "session-1")

	s.Require().ErrorIs(err, ErrStillExtracting)
	s.NoError(ctx.Err(), "the wait ended with time left to answer")
}

// Round 3 of the AI review: an add whose answer was cut off may have been queued all the same, so
// its marker is kept and a deletion right after waits on it rather than missing what mem0 writes.
func (s *ForgetRunSuite) TestAnAddCutOffBeforeItsAnswerIsStillWaitedFor() {
	answering := s.platform.server.Config.Handler
	s.platform.server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v3/memories/add/" {
			answering.ServeHTTP(w, r)
			return
		}
		answering.ServeHTTP(httptest.NewRecorder(), r)
		panic(http.ErrAbortHandler)
	})
	_, err := s.store.Remember(s.ctx, s.scope, []llm.Message{{Role: llm.User, Content: "I like tea"}})
	s.Require().Error(err, "the answer was cut off")
	s.store.settleWithin = 100 * time.Millisecond

	_, err = s.store.ForgetRun(s.ctx, "acme", "session-1")

	s.Require().ErrorIs(err, ErrStillExtracting, "the queued add it cannot name is waited for")
}

// An add mem0 refused queued nothing, so it holds no deletion.
func (s *ForgetRunSuite) TestAnAddMem0RefusedHoldsNoDeletion() {
	answering := s.platform.server.Config.Handler
	s.platform.server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v3/memories/add/" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		answering.ServeHTTP(w, r)
	})
	_, err := s.store.Remember(s.ctx, s.scope, []llm.Message{{Role: llm.User, Content: "I like tea"}})
	s.Require().Error(err)

	_, err = s.store.ForgetRun(s.ctx, "acme", "session-1")

	s.Require().NoError(err)
}
