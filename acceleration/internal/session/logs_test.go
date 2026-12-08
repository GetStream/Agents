package session

import (
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/agent"
	"github.com/GetStream/Vision-Agents/acceleration/internal/harness"
	"github.com/GetStream/Vision-Agents/acceleration/internal/policy"
	"github.com/GetStream/Vision-Agents/acceleration/internal/publish"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/sandbox"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

func (s *SessionSuite) joinedRowFor(sfu agent.SFU) store.AgentLog {
	queue := make(chan store.AgentLog, 1)
	sess := &Session{spec: Spec{CustomerID: "customer-1"}}
	queuedLog(queue)(sess).Publish(agent.Joined{At: time.Now(), SFU: sfu})
	return <-queue
}

func (s *SessionSuite) TestTheJoinedRowNamesTheAgentsSFU() {
	row := s.joinedRowFor(agent.SFU{Edge: "sfu-a1", Host: "sfu-a1.example.com"})

	s.Equal("joined", row.EventType)
	s.Equal(map[string]any{"sfu_edge": "sfu-a1", "sfu_host": "sfu-a1.example.com"}, row.Details)
}

func (s *SessionSuite) TestAJoinedRowWithoutAnSFUHasNoSFUKeys() {
	row := s.joinedRowFor(agent.SFU{})

	s.Equal("joined", row.EventType)
	s.Empty(row.Details)
}

// toolRow is the agent log row of one finished call of tool whose result the model was told.
func (s *SessionSuite) toolRow(tool, result string) store.AgentLog {
	queue := make(chan store.AgentLog, 1)
	sess := &Session{spec: Spec{CustomerID: "customer-1"}}
	queuedLog(queue)(sess).Publish(agent.ToolRan{ID: "call-1", TurnID: "turn-1", Tool: tool, Result: result})
	return <-queue
}

func (s *SessionSuite) TestARunWhoseHostTheSandboxRefusedWarnsInTheAgentLog() {
	said, _ := harness.HandBack(s.ctx, nil, sandbox.Result{Output: "URLError: <urlopen error Tunnel connection failed: 403 Forbidden>\n",
		ExitCode: 1, Refused: true, Reachable: []string{"example.com"}}, slog.New(slog.DiscardHandler))

	row := s.toolRow(sandbox.ToolName, said)

	s.Equal("tool_finished", row.EventType)
	s.Equal("warn", row.Severity, "a filter for warnings finds the refused host")
	s.Contains(row.Message, "allowed_domains")
	s.Equal(true, row.Details["egress_refused"])
}

func (s *SessionSuite) TestARunTheSandboxLetThroughIsInfoInTheAgentLog() {
	said, _ := harness.HandBack(s.ctx, nil, sandbox.Result{Output: "HTTP status 200, title Example Domain\n"}, slog.New(slog.DiscardHandler))

	row := s.toolRow(sandbox.ToolName, said)

	s.Equal("info", row.Severity)
	s.Equal(sandbox.ToolName+" completed", row.Message)
	s.NotContains(row.Details, "egress_refused")
}

// Close used to wait forever without Start, because only the writer closes done, and a second
// Start closed done twice and panicked. Nothing is queued, so no store is reached.
func (s *SessionSuite) TestAnAgentLogClosesWithoutStartAndStartsOnce() {
	unstarted := NewAgentLog(nil, slog.Default())
	s.Eventually(func() bool { unstarted.Close(); return true }, 5*time.Second, 10*time.Millisecond, "Close without Start returns")

	twice := NewAgentLog(nil, slog.Default())
	twice.Start()
	twice.Start()
	s.NotPanics(twice.Close)
}

// A session given its publishers as newSession gives them writes each event to the agent
// log and sends it to its watchers.
func (s *SessionSuite) TestASessionEventReachesTheAgentLogAndItsWatchers() {
	sess, queue := s.logged()
	sess.state = Live
	sess.watchers = map[uint64]*watcher{}
	events, detach := sess.Watch()
	defer detach()

	sess.events.Publish(agent.Joined{At: time.Now()})

	select {
	case row := <-queue:
		s.Equal("joined", row.EventType)
	case <-time.After(time.Second):
		s.Fail("no agent log row")
	}
	select {
	case got := <-events:
		s.IsType(agent.Joined{}, got)
	case <-time.After(time.Second):
		s.Fail("the watcher got nothing")
	}
}

// queuedLog is an agent log whose rows go to queue instead of Postgres.
func queuedLog(queue chan store.AgentLog) func(*Session) publish.Publisher[Event] {
	return (&AgentLog{recorder: &logRecorder{queue: queue, store: &store.Store{}}}).For
}

// logged is a session that writes its agent log rows to the returned queue.
func (s *SessionSuite) logged() (*Session, chan store.AgentLog) {
	queue := make(chan store.AgentLog, 1)
	sess := &Session{
		spec:   Spec{CustomerID: "customer-1"},
		logger: slog.New(slog.DiscardHandler),
	}
	sess.usePublishers(queuedLog(queue))
	return sess, queue
}

func (s *SessionSuite) TestAFailedTaskRowSaysOnlyThatTheToolFailed() {
	sess, queue := s.logged()

	sess.logOnly.Publish(agent.TaskSettled{TaskID: "task-1", Skill: "think",
		Err: errors.New(`http 400: {"error":"no model at https://vendor.example/v1"}`)})

	row := <-queue
	s.Equal("task_settled", row.EventType)
	s.Equal("the tool failed", row.Details["error_message"])
}

func (s *SessionSuite) TestARuntimeErrorRowSaysNothingOfAVendorsFailure() {
	sess, queue := s.logged()

	sess.Report(errors.New(`dial tcp 10.0.3.7:5432: connect: connection refused`), "llm")

	row := <-queue
	s.Equal("runtime_error", row.EventType)
	s.Equal("something went wrong", row.Details["error_message"])
}

func (s *SessionSuite) TestARuntimeErrorRowKeepsARefusalTheCallerCanCorrectInItsWords() {
	sess, queue := s.logged()

	sess.Report(fmt.Errorf("%w: temperature must be at most 2", routing.ErrRequest), "llm")

	row := <-queue
	s.Equal("runtime_error", row.EventType)
	s.Contains(row.Details["error_message"], "temperature must be at most 2")
}

func (s *SessionSuite) TestARuntimeErrorRowForATurnTheScreenRefusedNamesNoHarm() {
	sess, queue := s.logged()

	sess.Report(fmt.Errorf("%w: jailbreak", policy.ErrPromptInjection), "llm")

	row := <-queue
	s.Equal(policy.ErrPromptInjection.Error(), row.Details["error_message"])
}

func (s *SessionSuite) TestARuntimeErrorRowForATurnTheScreenCouldNotCheckDoesNotCallItAnInjection() {
	for name, cause := range map[string]error{
		"no cause":            policy.ErrScreenUnavailable,
		"a routing refusal":   fmt.Errorf("%w: it allows none of internalvendor/judge-model", routing.ErrModelNotAllowed),
		"a request refusal":   fmt.Errorf("%w: internalvendor/judge-model does not take realtime", routing.ErrRequest),
		"a refusal with code": statusRefusal{"internalvendor/judge-model is refused"},
	} {
		sess, queue := s.logged()

		sess.Report(fmt.Errorf("%w: %w: %w", policy.ErrPromptInjection, policy.ErrScreenUnchecked, cause), "llm")

		row := <-queue
		s.Equal(policy.ErrScreenUnchecked.Error(), row.Details["error_message"], name)
	}
}

func (s *SessionSuite) TestARuntimeErrorRowForAnImageTheScreenCannotReadSaysSo() {
	sess, queue := s.logged()

	sess.Report(fmt.Errorf("%w: %w", policy.ErrPromptInjection, policy.ErrScreenImages), "llm")

	row := <-queue
	s.Equal(policy.ErrScreenImages.Error(), row.Details["error_message"])
}

// statusRefusal is a refusal with the HTTP status it is answered with, as the API's are.
type statusRefusal struct{ message string }

func (r statusRefusal) Error() string  { return r.message }
func (r statusRefusal) GetStatus() int { return 400 }

func (s *SessionSuite) TestARuntimeErrorRowKeepsTheMessageOfARefusalTheCallerIsAnsweredWith() {
	sess, queue := s.logged()

	sess.Report(fmt.Errorf("dispatch to 10.0.3.7: %w", statusRefusal{"tool_approval needs allowed"}), "tool")

	row := <-queue
	s.Equal("tool_approval needs allowed", row.Details["error_message"])
}

func (s *SessionSuite) TestARuntimeErrorRowForARefusalAboutMoneyNamesItsCode() {
	sess, queue := s.logged()

	sess.Report(fmt.Errorf("llm: reserve at 10.0.3.7: %w", policy.ErrNoCredits), "llm")

	row := <-queue
	s.Equal("insufficient_credits", row.Details["error_message"])
}
