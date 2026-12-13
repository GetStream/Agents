package mem0

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
)

// queueLog is the store's log, which names the event each conversation was queued as.
type queueLog struct {
	bytes.Buffer
	read int
}

// unread is the events queued since it was last called, so a test waits only for its own:
// one an earlier test's wait has already seen is not asked about again.
func (l *queueLog) unread() []string {
	log := l.String()
	var events []string
	for line := range strings.Lines(log[l.read:]) {
		var record struct {
			Msg   string `json:"msg"`
			Event string `json:"event"`
		}
		if json.Unmarshal([]byte(line), &record) == nil && record.Msg == "queued a conversation to remember" {
			events = append(events, record.Event)
		}
	}
	l.read = len(log)
	return events
}

// extractionWait waits for mem0 to finish the conversations it was handed. mem0 may start one
// minutes after queueing it, and recall cannot tell one still queued from one that was lost.
type extractionWait struct {
	client  *http.Client
	baseURL string
	apiKey  string
	// bound is how long mem0 may take to finish an event it is still working on.
	bound time.Duration
	every time.Duration
}

// eventFailed is mem0 giving up on an event, which writes nothing, so only handing the conversation
// over again can get its memories.
type eventFailed struct {
	event string
	// reason is ": <mem0's error text>" when mem0 gave one, otherwise empty.
	reason string
}

func (e *eventFailed) Error() string {
	return fmt.Sprintf("mem0 will not extract event %s: it is %q%s", e.event, "FAILED", e.reason)
}

// handAttempts is how many times a conversation is handed to mem0 before a FAILED event fails the
// test. mem0 fails an event now and then on its side, and one it fails for what it was sent fails
// every time, so the test still fails after this many.
const handAttempts = 3

// until returns once every event has SUCCEEDED. An event mem0 does not call PENDING or RUNNING
// (FAILED, an unknown status, a refused request) ends the wait at once, since waiting longer
// cannot change it. A request that did not get an answer, or got a 5xx, is asked again.
func (w extractionWait) until(ctx context.Context, events []string) error {
	deadline := time.Now().Add(w.bound)
	for _, event := range events {
		for {
			answer, err := w.status(ctx, event)
			if err != nil {
				return err
			}
			if answer.name == "SUCCEEDED" {
				break
			}
			if !answer.working {
				if answer.name == "FAILED" {
					return &eventFailed{event: event, reason: answer.reason}
				}
				return fmt.Errorf("mem0 will not extract event %s: it is %q", event, answer.name)
			}
			if !time.Now().Before(deadline) {
				return fmt.Errorf("mem0 never extracted event %s: it is %q", event, answer.name)
			}
			time.Sleep(w.every)
		}
	}
	return nil
}

// handedOver hands a conversation to mem0 with hand, which returns the events it was queued as,
// and waits for them. It hands the conversation over again when mem0 fails an event, up to
// handAttempts times in all. Any other failure, such as a refused request, ends it at once.
func (w extractionWait) handedOver(ctx context.Context, hand func() ([]string, error)) error {
	var failed error
	for range handAttempts {
		events, err := hand()
		if err != nil {
			return err
		}
		failed = w.until(ctx, events)
		if !errors.As(failed, new(*eventFailed)) {
			return failed
		}
	}
	return fmt.Errorf("mem0 failed the conversation %d times in a row, the last time: %w", handAttempts, failed)
}

// eventAnswer is what mem0 says of an event.
type eventAnswer struct {
	name string
	// working is whether the status may still change: true for PENDING, RUNNING and an answer
	// that is no answer yet.
	working bool
	// reason is ": <mem0's error text>" for an event mem0 gave a reason for, otherwise empty.
	reason string
}

// status is what mem0 says of an event.
func (w extractionWait) status(ctx context.Context, event string) (eventAnswer, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, w.baseURL+"/v1/event/"+event+"/", nil)
	if err != nil {
		return eventAnswer{}, err
	}
	request.Header.Set("Authorization", "Token "+w.apiKey)
	response, err := w.client.Do(request)
	if err != nil {
		return eventAnswer{name: err.Error(), working: true}, nil
	}
	defer response.Body.Close()
	if response.StatusCode >= http.StatusInternalServerError {
		return eventAnswer{name: response.Status, working: true}, nil
	}
	var answer struct {
		Status string          `json:"status"`
		Error  json.RawMessage `json:"error"`
	}
	if response.StatusCode != http.StatusOK || json.NewDecoder(response.Body).Decode(&answer) != nil {
		return eventAnswer{name: response.Status}, nil
	}
	found := eventAnswer{name: answer.Status, working: answer.Status == "PENDING" || answer.Status == "RUNNING"}
	if reason := string(answer.Error); reason != "" && reason != "null" {
		found.reason = ": " + reason
	}
	return found, nil
}

// ExtractionWaitSuite proves the wait ends at once on what waiting cannot change and keeps to
// its bound on what it can. mem0 is a stand-in that answers each event with a canned status.
type ExtractionWaitSuite struct {
	suite.Suite
	answers  map[string]func(int) (int, string)
	asked    atomic.Int32
	wait     extractionWait
	server   *httptest.Server
	finished time.Duration
}

func TestExtractionWaitSuite(t *testing.T) { suite.Run(t, new(ExtractionWaitSuite)) }

func (s *ExtractionWaitSuite) SetupTest() {
	s.answers = map[string]func(int) (int, string){}
	s.asked.Store(0)
	s.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		event := r.URL.Path[len("/v1/event/") : len(r.URL.Path)-1]
		status, body := s.answers[event](int(s.asked.Add(1)))
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	s.T().Cleanup(s.server.Close)
	s.wait = extractionWait{
		client: s.server.Client(), baseURL: s.server.URL, apiKey: "key",
		bound: 2 * time.Second, every: 20 * time.Millisecond,
	}
}

func (s *ExtractionWaitSuite) until(events ...string) error {
	started := time.Now()
	err := s.wait.until(context.Background(), events)
	s.finished = time.Since(started)
	return err
}

func (s *ExtractionWaitSuite) TestAnEventStillWorkedOnIsWaitedForUntilItSucceeds() {
	s.answers["ev"] = func(n int) (int, string) {
		switch {
		case n < 3:
			return http.StatusOK, `{"status":"PENDING"}`
		case n < 5:
			return http.StatusOK, `{"status":"RUNNING"}`
		}
		return http.StatusOK, `{"status":"SUCCEEDED"}`
	}

	s.Require().NoError(s.until("ev"))
	s.GreaterOrEqual(int(s.asked.Load()), 5)
}

func (s *ExtractionWaitSuite) TestAnEventThatStaysPendingFailsAtTheBound() {
	s.answers["ev"] = func(int) (int, string) { return http.StatusOK, `{"status":"PENDING"}` }

	s.ErrorContains(s.until("ev"), "never extracted event ev")
	s.GreaterOrEqual(s.finished, s.wait.bound)
}

func (s *ExtractionWaitSuite) TestAFailedEventFailsAtOnce() {
	s.answers["ev"] = func(int) (int, string) { return http.StatusOK, `{"status":"FAILED"}` }

	s.ErrorContains(s.until("ev"), `will not extract event ev: it is "FAILED"`)
	s.Less(s.finished, s.wait.bound/2)
}

func (s *ExtractionWaitSuite) TestAFailedEventNamesWhyMem0FailedIt() {
	s.answers["ev"] = func(int) (int, string) { return http.StatusOK, `{"status":"FAILED","error":"model timed out"}` }

	s.EqualError(s.until("ev"), `mem0 will not extract event ev: it is "FAILED": "model timed out"`)
}

func (s *ExtractionWaitSuite) TestAFailedEventWithNoReasonNamesNone() {
	s.answers["null"] = func(int) (int, string) { return http.StatusOK, `{"status":"FAILED","error":null}` }
	s.answers["absent"] = func(int) (int, string) { return http.StatusOK, `{"status":"FAILED"}` }

	s.EqualError(s.until("null"), `mem0 will not extract event null: it is "FAILED"`)
	s.EqualError(s.until("absent"), `mem0 will not extract event absent: it is "FAILED"`)
}

// handOver hands a conversation over, each time as the next of events, and returns how many times
// it was handed and what the wait made of it.
func (s *ExtractionWaitSuite) handOver(events ...string) (int, error) {
	hands := 0
	err := s.wait.handedOver(context.Background(), func() ([]string, error) {
		hands++
		return []string{events[min(hands, len(events))-1]}, nil
	})
	return hands, err
}

func (s *ExtractionWaitSuite) TestAConversationMem0FailedIsHandedOverAgain() {
	s.answers["first"] = func(int) (int, string) { return http.StatusOK, `{"status":"FAILED"}` }
	s.answers["second"] = func(int) (int, string) { return http.StatusOK, `{"status":"SUCCEEDED"}` }

	hands, err := s.handOver("first", "second")

	s.Require().NoError(err)
	s.Equal(2, hands)
}

func (s *ExtractionWaitSuite) TestAConversationMem0KeepsFailingIsHandedOverThreeTimesAndFails() {
	s.answers["ev"] = func(int) (int, string) { return http.StatusOK, `{"status":"FAILED","error":"model timed out"}` }

	hands, err := s.handOver("ev")

	s.Equal(3, hands)
	s.EqualError(err, `mem0 failed the conversation 3 times in a row, the last time: `+
		`mem0 will not extract event ev: it is "FAILED": "model timed out"`)
}

func (s *ExtractionWaitSuite) TestAConversationMem0RefusesIsNotHandedOverAgain() {
	s.answers["refused"] = func(int) (int, string) { return http.StatusNotFound, `{}` }
	s.answers["unknown"] = func(int) (int, string) { return http.StatusOK, `{"status":"WEIRD"}` }

	hands, err := s.handOver("refused", "unknown")
	s.Equal(1, hands)
	s.ErrorContains(err, "will not extract event refused")

	hands, err = s.handOver("unknown", "refused")
	s.Equal(1, hands)
	s.ErrorContains(err, "will not extract event unknown")
}

func (s *ExtractionWaitSuite) TestAConversationMem0NeverFinishesIsNotHandedOverAgain() {
	s.answers["ev"] = func(int) (int, string) { return http.StatusOK, `{"status":"RUNNING"}` }
	s.wait.bound = 100 * time.Millisecond

	hands, err := s.handOver("ev")

	s.Equal(1, hands)
	s.ErrorContains(err, "never extracted event ev")
}

func (s *ExtractionWaitSuite) TestAHandOverThatFailsIsNotAskedAgain() {
	hands := 0
	err := s.wait.handedOver(context.Background(), func() ([]string, error) {
		hands++
		return nil, errors.New("mem0 refused the add")
	})

	s.EqualError(err, "mem0 refused the add")
	s.Equal(1, hands)
}

func (s *ExtractionWaitSuite) TestAnUnknownStatusFailsAtOnce() {
	s.answers["ev"] = func(int) (int, string) { return http.StatusOK, `{"status":"WEIRD"}` }

	s.ErrorContains(s.until("ev"), "will not extract event ev")
	s.Less(s.finished, s.wait.bound/2)
}

func (s *ExtractionWaitSuite) TestARefusedRequestFailsAtOnce() {
	s.answers["ev"] = func(int) (int, string) { return http.StatusNotFound, `{}` }

	s.ErrorContains(s.until("ev"), "will not extract event ev")
	s.Less(s.finished, s.wait.bound/2)
}

func (s *ExtractionWaitSuite) TestAServerErrorIsAskedAgain() {
	s.answers["ev"] = func(n int) (int, string) {
		if n < 3 {
			return http.StatusBadGateway, ``
		}
		return http.StatusOK, `{"status":"SUCCEEDED"}`
	}

	s.Require().NoError(s.until("ev"))
}

func (s *ExtractionWaitSuite) TestOnlyTheEventsQueuedSinceTheLastReadAreWaitedFor() {
	var log queueLog
	line := func(msg, event string) string { return fmt.Sprintf(`{"msg":%q,"event":%q}`+"\n", msg, event) }
	log.WriteString(line("queued a conversation to remember", "first"))
	log.WriteString(line("called mem0", "other"))
	s.Equal([]string{"first"}, log.unread())

	log.WriteString(line("queued a conversation to remember", "second"))
	s.Equal([]string{"second"}, log.unread())
	s.Empty(log.unread())
}
