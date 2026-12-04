package api

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"runtime/pprof"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/dispatch"
)

// DispatchHoldSuite is how a dispatch socket answers the tool_hold frames of a worker that sends them faster than
// it reads the answers. The router reads the worker's frames for real, and the test stands in for the writer.
type DispatchHoldSuite struct {
	suite.Suite

	pool   *dispatch.Pool
	worker *dispatch.Worker
	client *websocket.Conn

	// replies is what the reader hands the writer. Nothing takes from it until a test does, as when the writer is
	// stuck on a worker that does not read.
	replies    chan frame
	stopWriter func()
	stopped    chan error
}

func TestDispatchHoldSuite(t *testing.T) { suite.Run(t, new(DispatchHoldSuite)) }

func (s *DispatchHoldSuite) SetupTest() {
	s.pool = dispatch.NewPool()
	worker, release := s.pool.Register("a-customer", dispatch.Registration{Capacity: 1})
	s.T().Cleanup(release)
	s.worker = worker

	upgraded := make(chan *websocket.Conn, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		connection, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		s.Require().NoError(err)
		upgraded <- connection
		<-r.Context().Done()
	}))
	s.T().Cleanup(server.Close)
	client, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	s.Require().NoError(err)
	s.client = client
	routerSide := <-upgraded

	s.replies = make(chan frame)
	writerDone := make(chan struct{})
	s.stopWriter = sync.OnceFunc(func() { close(writerDone) })
	s.stopped = make(chan error, 1)
	router := &Server{logger: slog.New(slog.DiscardHandler)}
	go func() {
		s.stopped <- router.readWorker(s.T().Context(), routerSide, worker, make(chan float64), s.replies, writerDone)
	}()
}

// TearDownTest ends the socket as dispatchCalls does and checks that no hold outlives it.
func (s *DispatchHoldSuite) TearDownTest() {
	s.stopWriter()
	s.Require().NoError(s.client.Close())
	select {
	case <-s.stopped:
	case <-time.After(5 * time.Second):
		s.Fail("the reader never stopped")
	}
	s.Eventually(func() bool { return holdsInFlight() == 0 }, 5*time.Second, 10*time.Millisecond,
		"a hold outlived its socket")
}

// holdsInFlight counts the goroutines readWorker started that have not ended yet.
func holdsInFlight() int {
	var stacks bytes.Buffer
	if err := pprof.Lookup("goroutine").WriteTo(&stacks, 2); err != nil {
		panic(err)
	}
	const startedByTheReader = "created by github.com/GetStream/Vision-Agents/acceleration/internal/api.(*Server).readWorker in "
	return strings.Count(stacks.String(), startedByTheReader)
}

// sendsHolds sends holds for calls nobody made, then one for the running call held, without reading anything back.
// It returns the number of frames sent.
func (s *DispatchHoldSuite) sendsHolds(held string) int {
	unknown := 4 * maxCapacity
	go func() {
		for i := range unknown {
			if s.client.WriteJSON(frame{"type": "tool_hold", "tool_call_id": "nobody-made-" + strconv.Itoa(i)}) != nil {
				return
			}
		}
		_ = s.client.WriteJSON(frame{"type": "tool_hold", "tool_call_id": held})
	}()
	return unknown + 1
}

// runningCall is a hosted call still running, which a hold keeps running.
type runningCall struct{}

func (runningCall) HoldTool(string) bool                            { return true }
func (runningCall) ToolUpdate(string, string, bool, map[string]any) {}

// runs makes one call to a tool the worker hosts, and returns once the worker has been handed it.
func (s *DispatchHoldSuite) runs(id string) {
	hosted := []dispatch.Tool{{Name: "a-tool", Description: "does a thing"}}
	s.Require().NoError(s.pool.Host(s.worker, "an-agent", hosted, time.Minute))
	go func() {
		_, _ = s.pool.RunHosted(s.T().Context(), "a-customer", "an-agent",
			dispatch.ToolCall{ID: id, SessionID: "a-session", Name: "a-tool", Progress: runningCall{}})
	}()
	select {
	case <-s.worker.ToolCalls():
	case <-time.After(5 * time.Second):
		s.FailNow("the worker was never handed the call")
	}
}

func (s *DispatchHoldSuite) TestHoldsWaitingOnTheWriterStopAtTheWorkersLimit() {
	s.sendsHolds("nobody-made-either")

	s.Require().Eventually(func() bool { return holdsInFlight() >= maxCapacity }, 10*time.Second, 10*time.Millisecond)
	s.Never(func() bool { return holdsInFlight() > maxCapacity }, time.Second, 50*time.Millisecond,
		"each hold started a goroutine of its own while the writer could take none")
}

func (s *DispatchHoldSuite) TestEveryHoldIsAnsweredOnceTheWriterTakesAnswers() {
	s.runs("a-call")
	sent := s.sendsHolds("a-call")
	s.Require().Eventually(func() bool { return holdsInFlight() >= maxCapacity }, 10*time.Second, 10*time.Millisecond)

	answered := map[string]int{}
	var held []any
	for range sent {
		select {
		case reply := <-s.replies:
			answered[reply["type"].(string)]++
			if reply["type"] == "tool_held" {
				held = append(held, reply["id"])
			}
		case <-time.After(5 * time.Second):
			s.FailNow("a hold was never answered", "answered %v of %d", answered, sent)
		}
	}
	s.Equal(map[string]int{"tool_cancel": sent - 1, "tool_held": 1}, answered)
	s.Equal([]any{"a-call"}, held, "the running call sent last was not held")
}

func (s *DispatchHoldSuite) TestTheReaderStopsWhenTheWriterDoesWhileEveryHoldIsWaiting() {
	s.sendsHolds("nobody-made-either")
	s.Require().Eventually(func() bool { return holdsInFlight() >= maxCapacity }, 10*time.Second, 10*time.Millisecond)

	s.stopWriter()

	select {
	case err := <-s.stopped:
		s.NoError(err)
		s.stopped <- err
	case <-time.After(5 * time.Second):
		s.Fail("the reader kept reading after the writer stopped")
	}
}
