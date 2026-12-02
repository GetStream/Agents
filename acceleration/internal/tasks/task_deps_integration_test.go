//go:build integration

package tasks_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tasks/taskstest"
)

// LogAgentEvent writes one row to a customer's agent log. It carries only what the row says;
// what it writes with is its handler's.
type LogAgentEvent struct {
	CustomerID string `json:"customer_id"`
	SessionID  string `json:"session_id"`
	Message    string `json:"message"`
}

func (LogAgentEvent) TaskType() tasks.TaskType { return "example:log_agent_event" }
func (LogAgentEvent) Queue() tasks.Queue       { return tasks.QueueMaintenance }
func (LogAgentEvent) Scope() tasks.Scope       { return tasks.ScopeShard }

// AgentLogs is what the handler calls, narrowed to that one call. In a domain it is the
// service that owns the work; here the store's agent logs are that service.
type AgentLogs interface {
	Insert(ctx context.Context, entry *store.AgentLog) error
}

// TaskDeps are the task's own dependencies, as a domain's tasks.Deps. The code that
// publishes the task never sees them.
type TaskDeps struct {
	Logs AgentLogs
}

type logAgentEvent struct {
	logs AgentLogs
}

func (h logAgentEvent) Handle(ctx context.Context, t LogAgentEvent) error {
	return h.logs.Insert(ctx, &store.AgentLog{
		CustomerID: t.CustomerID,
		SessionID:  t.SessionID,
		Source:     "system",
		Severity:   "info",
		EventType:  "example",
		Message:    t.Message,
	})
}

// RegisterTasks is a domain's tasks.Register: cmd/router's registerAsyncTasks calls it once,
// with the dependencies it built.
func RegisterTasks(reg *tasks.Registry, deps TaskDeps) {
	tasks.Register(reg, logAgentEvent{logs: deps.Logs})
}

type TaskDepsSuite struct {
	suite.Suite
	store *store.Store
	tasks tasks.Manager
}

func TestTaskDepsSuite(t *testing.T) {
	suite.Run(t, new(TaskDepsSuite))
}

func (s *TaskDepsSuite) SetupSuite() {
	dsn := os.Getenv("ROUTER_POSTGRES_DSN")
	if dsn == "" {
		s.T().Skip("ROUTER_POSTGRES_DSN not set")
	}
	pgStore, err := store.Open(dsn)
	s.Require().NoError(err)
	s.Require().NoError(pgStore.Migrate(s.T().Context()))
	s.T().Cleanup(func() { _ = pgStore.Close() })
	s.store = pgStore
}

func (s *TaskDepsSuite) SetupTest() {
	queue := taskstest.New(s.T())
	RegisterTasks(queue.Registry(), TaskDeps{Logs: s.store.AgentLogs})
	s.tasks = tasks.NewManager(queue)
}

func (s *TaskDepsSuite) TestAPublishedTaskWritesThroughWhatItsHandlerWasGiven() {
	ctx := s.T().Context()
	customerID := "customer-" + time.Now().Format("150405.000000000")

	_, err := s.tasks.Publish(ctx, LogAgentEvent{
		CustomerID: customerID,
		SessionID:  "session-1",
		Message:    "written by a task",
	})
	s.Require().NoError(err)

	logs, err := s.store.AgentLogs.Select(ctx, customerID, store.AgentLogFilter{Limit: 10})
	s.Require().NoError(err)
	s.Require().Len(logs, 1)
	s.Equal("session-1", logs[0].SessionID)
	s.Equal("written by a task", logs[0].Message)
}
