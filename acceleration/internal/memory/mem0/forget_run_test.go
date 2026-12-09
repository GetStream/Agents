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
	// reads are the polls of each event.
	reads map[string]int
	// lost are events it answers 404 for, as for an event mem0 no longer keeps.
	lost map[string]bool
	// addTakes and readTakes are how long an add and a read of an event take to be answered.
	addTakes, readTakes time.Duration
}

type queuedAdd struct {
	held    extracted
	at      time.Time
	written bool
}

type extracted struct{ appID, userID, runID, turnID string }

// lists is whether a listing by filters finds held.
func (held extracted) lists(filters map[string]any) bool {
	for key, want := range map[string]string{"app_id": held.appID, "user_id": held.userID, "run_id": held.runID} {
		if asked, ok := filters[key]; ok && asked != want {
			return false
		}
	}
	return true
}

func newExtracting(extractFor time.Duration) *extracting {
	e := &extracting{extractFor: extractFor, events: map[string]queuedAdd{}, memories: map[string]extracted{}, lost: map[string]bool{}, reads: map[string]int{}}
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
		metadata, _ := body["metadata"].(map[string]any)
		turnID, _ := metadata[turnLabel].(string)
		e.events[id] = queuedAdd{held: extracted{
			appID: body["app_id"].(string), userID: body["user_id"].(string), runID: body["run_id"].(string), turnID: turnID,
		}, at: time.Now()}
		_, _ = fmt.Fprintf(w, `{"event_id":%q,"status":"PENDING"}`, id)
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/event/"):
		e.polls++
		id := strings.Trim(strings.TrimPrefix(r.URL.Path, "/v1/event/"), "/")
		e.reads[id]++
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
			if held.lists(filters) {
				results = append(results, fmt.Sprintf(`{"id":%q,"memory":"likes tea","metadata":{%q:%q}}`, id, turnLabel, held.turnID))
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
			e.memories["memory-of-"+id] = event.held
		}
	}
}

// kept is how many memories of runID mem0 holds once every add queued so far is extracted.
func (e *extracting) kept(runID string) int {
	return e.keptWhere(func(held extracted) bool { return held.runID == runID })
}

// keptWhere is how many memories matching mem0 holds once every add queued so far is extracted.
func (e *extracting) keptWhere(matching func(extracted) bool) int {
	time.Sleep(e.extractFor)
	e.mu.Lock()
	defer e.mu.Unlock()
	e.extract()
	count := 0
	for _, held := range e.memories {
		if matching(held) {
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
	// settling is what Settled answers with.
	settling error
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

func (q *queued) Adding(ctx context.Context, appID string, of []string, marker string) error {
	if err := q.answer(ctx); err != nil {
		return err
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, under := range of {
		if q.notes[appID+"/"+under] == nil {
			q.notes[appID+"/"+under] = map[string]time.Time{}
		}
		q.notes[appID+"/"+under][marker] = time.Now()
	}
	return nil
}

func (q *queued) Queued(ctx context.Context, appID string, of []string, marker, eventID string) error {
	if err := q.answer(ctx); err != nil {
		return err
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, under := range of {
		delete(q.notes[appID+"/"+under], marker)
		if eventID != "" {
			q.notes[appID+"/"+under][eventID] = time.Now()
		}
	}
	return nil
}

func (q *queued) Of(ctx context.Context, appID, of string) (map[string]time.Time, error) {
	if err := q.answer(ctx); err != nil {
		return nil, err
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	return maps.Clone(q.notes[appID+"/"+of]), nil
}

// Settled drops the notes under every key of the app, as the store hides them by its settled set.
func (q *queued) Settled(ctx context.Context, appID, of string, notes []string) error {
	if err := q.answer(ctx); err != nil {
		return err
	}
	if q.settling != nil {
		return q.settling
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	for key, under := range q.notes {
		if strings.HasPrefix(key, appID+"/") {
			for _, note := range notes {
				delete(under, note)
			}
		}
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
	s.Require().NoError(s.pending.Adding(s.ctx, "acme", []string{notesOfRun("session-1")}, addingPrefix+"lost"))
	s.pending.notes["acme/run:session-1"][addingPrefix+"lost"] = time.Now().Add(-addingFor)

	_, err := s.store.ForgetRun(s.ctx, "acme", "session-1")

	s.Require().NoError(err)
	s.Empty(s.pending.notes["acme/run:session-1"], "its note is dropped")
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

// AI-4859: forgetting an edited branch's turns right after its exchange missed what mem0 was
// still extracting from it. ForgetTurns now waits for the session's adds as ForgetRun does.
func (s *ForgetRunSuite) TestTurnsForgottenWhileTheirExchangeIsExtractedKeepNothing() {
	s.scope.TurnID = "turn-1"
	s.remember()

	_, err := s.store.ForgetTurns(s.ctx, "acme", "session-1", []string{"turn-1"})

	s.Require().NoError(err)
	s.Zero(s.platform.kept("session-1"), "the memory of the turn extracted after the listing is deleted too")
}

// AI-4859: unlike a session's deletion, nothing asks to forget the turns again soon, so a wait
// that runs out still forgets what it finds. That is routine in a live session, so it is not an
// error the agent logs as a failure.
func (s *ForgetRunSuite) TestTurnsAreForgottenEvenWhenTheWaitRunsOut() {
	s.scope.TurnID = "turn-1"
	s.remember()
	time.Sleep(s.platform.extractFor)
	s.scope.TurnID = "turn-2"
	s.platform.mu.Lock()
	s.platform.extractFor = 5 * time.Second
	s.platform.mu.Unlock()
	s.remember()
	s.store.settleWithin = 50 * time.Millisecond

	_, err := s.store.ForgetTurns(s.ctx, "acme", "session-1", []string{"turn-1"})

	s.Require().NoError(err)
	s.platform.mu.Lock()
	defer s.platform.mu.Unlock()
	s.NotContains(s.platform.memories, "memory-of-event-1", "the turn's memory found is forgotten")
}

// AI-4859: truncating a user right after one of their sessions' exchanges missed what mem0 was
// still extracting from it. Truncate now waits for the user's adds, in every session.
func (s *ForgetRunSuite) TestAUserTruncatedWhileTheirExchangesAreExtractedKeepsNothing() {
	s.remember()
	other := s.scope
	other.RunID = "session-2"
	_, err := s.store.Remember(s.ctx, other, []llm.Message{{Role: llm.User, Content: "I like coffee"}})
	s.Require().NoError(err)
	bob := s.scope
	bob.UserID, bob.RunID = "bob", "session-3"
	_, err = s.store.Remember(s.ctx, bob, []llm.Message{{Role: llm.User, Content: "I like juice"}})
	s.Require().NoError(err)

	_, err = s.store.Truncate(s.ctx, "acme", "alice")

	s.Require().NoError(err)
	s.Zero(s.platform.keptWhere(func(held extracted) bool { return held.userID == "alice" }), "both sessions' memories extracted after the listing are deleted too")
	s.Equal(1, s.platform.keptWhere(func(held extracted) bool { return held.userID == "bob" }), "another user's are kept")
}

// AI-4859: a truncate that cannot wait for the extraction fails like a session's deletion, so it
// is asked again rather than reporting the user forgotten while a memory is still to be written.
func (s *ForgetRunSuite) TestATruncateThatOutlastsTheWaitFails() {
	s.store.settleWithin = 50 * time.Millisecond
	s.remember()

	_, err := s.store.Truncate(s.ctx, "acme", "alice")

	s.Require().ErrorIs(err, ErrStillExtracting)
}

// Round 1 of the AI review on #3116: a deadline that leaves less than forgetReserve still reads
// the events once, so an add mem0 has finished does not fail the deletion.
func (s *ForgetRunSuite) TestADeadlineShorterThanTheReserveStillReadsTheEvents() {
	s.store.forgetReserve = time.Second
	s.remember()
	time.Sleep(s.platform.extractFor)
	ctx, cancel := context.WithTimeout(s.ctx, 800*time.Millisecond)
	defer cancel()

	_, err := s.store.ForgetRun(ctx, "acme", "session-1")

	s.Require().NoError(err, "the finished event is read and the session deleted")
	s.Zero(s.platform.kept("session-1"))
}

// Fable's review of #3116: notes unreadable because the deletion's own context ended are not
// reported as Redis being down, with a warning that the deletion forgets at once; the deletion
// fails, as it would on its own.
func (s *ForgetRunSuite) TestADeletionOutOfTimeDoesNotForgetAtOnce() {
	s.remember()
	s.pending.slow = true
	ctx, cancel := context.WithCancel(s.ctx)
	cancel()
	var logged strings.Builder
	s.store.logger = slog.New(slog.NewTextHandler(&logged, nil))

	_, err := s.store.ForgetRun(ctx, "acme", "session-1")

	s.Require().ErrorIs(err, context.Canceled)
	s.NotContains(logged.String(), "forgetting at once")
}

// AI-4866: an event found finished while the wait goes on for another is read once, even when its
// note cannot be dropped, rather than at every poll, each read billed.
func (s *ForgetRunSuite) TestAFinishedEventIsReadOnceWhileTheWaitGoesOn() {
	s.remember()
	time.Sleep(s.platform.extractFor)
	// The second add's request writes the first's memory before the extraction slows down.
	s.remember()
	s.platform.mu.Lock()
	s.platform.extractFor = 5 * time.Second
	s.platform.mu.Unlock()
	s.pending.settling = errors.New("redis: connection reset")
	s.store.settleWithin = 300 * time.Millisecond

	_, err := s.store.ForgetRun(s.ctx, "acme", "session-1")

	s.Require().ErrorIs(err, ErrStillExtracting)
	s.platform.mu.Lock()
	defer s.platform.mu.Unlock()
	s.Equal(1, s.platform.reads["event-1"], "the finished event")
	s.Greater(s.platform.reads["event-2"], 1, "the pending one is read at each poll")
}
