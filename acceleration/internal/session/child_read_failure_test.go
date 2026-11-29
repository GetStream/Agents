//go:build integration

package session

import (
	"context"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"github.com/GetStream/Vision-Agents/acceleration/internal/auth"
	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/core"
	"github.com/GetStream/Vision-Agents/acceleration/internal/harness"
	"github.com/GetStream/Vision-Agents/acceleration/internal/llm"
	"github.com/GetStream/Vision-Agents/acceleration/internal/options"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/sandbox"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// unreachableAgent is what the model, the tool call's frame and the stored result say when the
// store could not be read for the child the parent called.
const unreachableAgent = askKid + " could not reach its agent"

// failingReads makes the queries that match fail, as when the database does not answer in time:
// the query stops before Postgres gets it. It fails nothing until a test arms it.
type failingReads struct {
	match atomic.Pointer[func(query string) bool]
	// cancel, when set, ends the call's context as a matching query starts, so the read fails because
	// the call ended.
	cancel context.CancelFunc
}

func (f *failingReads) BeforeQuery(ctx context.Context, event *bun.QueryEvent) context.Context {
	match := f.match.Load()
	if match == nil || !(*match)(event.Query) {
		return ctx
	}
	if f.cancel != nil {
		f.cancel()
		return ctx
	}
	expired, cancel := context.WithDeadline(ctx, time.Time{})
	cancel()
	return expired
}

func (*failingReads) AfterQuery(context.Context, *bun.QueryEvent) {}

// failReads makes each query that reads table and contains each of mentions fail, until the test
// ends.
func (s *ChildConversationSuite) failReads(table string, mentions ...string) *failingReads {
	reads := &failingReads{}
	s.store.GlobalDB().AddQueryHook(reads)
	match := func(query string) bool {
		if !strings.Contains(query, `FROM "`+table+`"`) {
			return false
		}
		for _, mention := range mentions {
			if !strings.Contains(query, mention) {
				return false
			}
		}
		return true
	}
	reads.match.Store(&match)
	s.T().Cleanup(func() { reads.match.Store(nil) })
	return reads
}

// delegated is what a parent's call to its child left behind, as the model, a watcher of the
// session and the stored items each read it.
type delegated struct {
	// toolResult is the tool message the parent's model was sent.
	toolResult string
	// frameError is the error of the call's finished state, which the tool_call frame carries.
	frameError string
	// itemText and itemError are the stored tool result's text and its payload's error.
	itemText, itemError string
	// childAsked is whether the child's model was asked anything.
	childAsked bool
}

// delegates runs a parent of agents as alice and returns what its call to the child left, once the
// parent's model has read the call's result.
func (s *ChildConversationSuite) delegates(agents ...store.ChildAgent) delegated {
	spec := Spec{
		CustomerID: s.customerID, Text: true, LLMTarget: "en-low-latency",
		Caller: routing.Caller{UserID: "alice"}, CallerKind: auth.KindAuthenticated, Agents: agents,
	}
	parent, err := s.manager.Create(s.ctx, spec)
	s.Require().NoError(err)
	s.T().Cleanup(func() { _ = parent.Close() })
	events, stop := parent.Watch()
	defer stop()

	_, err = parent.Respond(s.ctx, "Ask the kid.", nil, options.LLM{})
	s.Require().NoError(err)

	var found delegated
	deadline := time.After(10 * time.Second)
	for finished := false; !finished; {
		select {
		case event := <-events:
			if changed, ok := event.(ToolCallChanged); ok && changed.Phase == ToolCallFinished {
				found.frameError, finished = changed.State.Error, true
			}
		case <-deadline:
			s.FailNow("the call to the child never finished")
		}
	}
	s.Require().Eventually(func() bool {
		s.model.mu.Lock()
		defer s.model.mu.Unlock()
		for _, request := range s.model.asked {
			for _, message := range request.input {
				if message.Role == llm.ToolResult {
					found.toolResult = message.Content + llm.TextOf(message.Parts)
				}
			}
		}
		return found.toolResult != ""
	}, 10*time.Second, 10*time.Millisecond, "the parent's model never read the call's result")
	s.Require().Eventually(func() bool {
		var item struct {
			Text  string
			Error string
		}
		err := s.store.GlobalDB().NewSelect().Table("agent_response_items").
			ColumnExpr("text, coalesce(payload->>'error', '') AS error").
			Where("session_id = ? AND kind = ? AND tool_name = ?", parent.ID(), store.ItemToolResult, askKid).
			Scan(s.ctx, &item)
		found.itemText, found.itemError = item.Text, item.Error
		return err == nil
	}, 10*time.Second, 10*time.Millisecond, "the call's result was never stored")
	_, found.childAsked = s.model.child()
	return found
}

// readsNothingOf requires that the model's tool result, the frame and the stored result hold nothing
// of the store's error.
func (s *ChildConversationSuite) readsNothingOf(found delegated) {
	for _, internal := range []string{"deadline", "agent_configs", "connector_definitions", "SELECT", s.customerID} {
		s.NotContains(found.toolResult, internal, "the model's tool result")
		s.NotContains(found.frameError, internal, "the tool_call frame")
		s.NotContains(found.itemText, internal, "the stored tool result")
		s.NotContains(found.itemError, internal, "the stored tool result's error")
	}
}

// readsAs requires the model's tool result, the frame and the stored result to say failure, and
// that the child did not run.
func (s *ChildConversationSuite) readsAs(found delegated, failure string) {
	s.Contains(found.toolResult, "That did not work: "+failure+".", "the model's tool result")
	s.Equal(failure, found.frameError, "the tool_call frame")
	s.Contains(found.itemText, failure, "the stored tool result")
	s.Equal(failure, found.itemError, "the stored tool result's error")
	s.False(found.childAsked, "the child ran")
}

// TestAChildWhoseConfigCannotBeReadIsUnreachable: the store fails to read the child's config as the
// call runs.
func (s *ChildConversationSuite) TestAChildWhoseConfigCannotBeReadIsUnreachable() {
	s.failReads("agent_configs", s.child.Name)

	found := s.delegates(store.ChildAgent{Config: s.child.Name, Tool: askKid})

	s.readsAs(found, unreachableAgent)
	s.readsNothingOf(found)
}

// TestAChildWhoseSiblingCannotBeReadIsUnreachable: the child reads, and the store fails reading
// the other child the parent offers, which the sensitive rule weighs with it.
func (s *ChildConversationSuite) TestAChildWhoseSiblingCannotBeReadIsUnreachable() {
	sibling := store.AgentConfig{CustomerID: s.customerID, Name: "sibling-" + uuid.NewString(), Mode: store.AgentModeText,
		Models: store.AgentModels{LLM: "en-low-latency"}}
	s.Require().NoError(s.store.AgentConfigs.Insert(s.ctx, &sibling))
	s.failReads("agent_configs", sibling.Name)

	found := s.delegates(store.ChildAgent{Config: s.child.Name, Tool: askKid},
		store.ChildAgent{Config: sibling.Name, Tool: "ask_sibling"})

	s.readsAs(found, unreachableAgent)
	s.readsNothingOf(found)
}

// TestAChildWhoseConnectorDefinitionCannotBeReadIsUnreachable: the store fails reading the
// definition of the connector the child binds, which the sensitive rule reads.
func (s *ChildConversationSuite) TestAChildWhoseConnectorDefinitionCannotBeReadIsUnreachable() {
	s.failReads("connector_definitions", s.connectorID)

	found := s.delegates(store.ChildAgent{Config: s.child.Name, Tool: askKid})

	s.readsAs(found, unreachableAgent)
	s.readsNothingOf(found)
}

// TestAFailedReadIsLoggedWithTheSessionsIds: the end user reads nothing of the failure, so the log
// is where to find it, by the session.
func (s *ChildConversationSuite) TestAFailedReadIsLoggedWithTheSessionsIds() {
	var logged lockedBuffer
	s.manager.logger = slog.New(slog.NewTextHandler(&logged, nil))
	s.failReads("agent_configs", s.child.Name)

	s.delegates(store.ChildAgent{Config: s.child.Name, Tool: askKid})

	line := ""
	for l := range strings.SplitSeq(logged.String(), "\n") {
		if strings.Contains(l, "could not read the agent's config") {
			line = l
		}
	}
	s.Require().NotEmpty(line, "nothing was logged for the failed read")
	s.Contains(line, "level=ERROR")
	s.Contains(line, "app_id="+s.customerID)
	s.Contains(line, "session=")
	s.Contains(line, "tool="+askKid)
	s.Contains(line, "deadline", "the log keeps the store's error")
}

// TestAChildThatNoLongerExistsKeepsItsOwnRefusal: a config deleted since the parent was saved is
// no read failure. Its error is as it was, and the model is told only that the tool failed.
func (s *ChildConversationSuite) TestAChildThatNoLongerExistsKeepsItsOwnRefusal() {
	s.Require().NoError(s.store.AgentConfigs.Delete(s.ctx, s.customerID, s.child.ID))

	found := s.delegates(store.ChildAgent{Config: s.child.Name, Tool: askKid})

	s.Contains(found.toolResult, "That did not work: the tool failed.")
	s.Equal("the tool failed", found.frameError)
	s.Equal("the tool failed", found.itemError)
	s.False(found.childAsked)
	_, err := s.runnerOfChild().Run(s.ctx, askCall)
	s.EqualError(err, `the agent "`+s.child.Name+`" behind `+askKid+" no longer exists")
	s.NotErrorIs(err, harness.ErrCorrectable)
}

// TestADelegationTheSensitiveRuleRefusesKeepsItsOwnRefusal: a delegation the sensitive rule refuses
// has its error as it was, and the model is told only that the tool failed.
func (s *ChildConversationSuite) TestADelegationTheSensitiveRuleRefusesKeepsItsOwnRefusal() {
	manifest, err := core.ParseManifest([]byte(s.crmManifest(s.connectorID, 2) + "sensitive: true\n"))
	s.Require().NoError(err)
	_, err = s.store.ConnectorDefinitions.Revise(s.ctx, s.customerID, manifest)
	s.Require().NoError(err)
	s.child.Sandbox = store.AgentSandbox{Provider: "daytona", Options: sandbox.Config{}}
	s.Require().NoError(s.store.AgentConfigs.Update(s.ctx, &s.child))

	found := s.delegates(store.ChildAgent{Config: s.child.Name, Tool: askKid})

	s.Contains(found.toolResult, "That did not work: the tool failed.")
	s.Equal("the tool failed", found.frameError)
	s.Equal("the tool failed", found.itemError)
	s.False(found.childAsked)
	_, err = s.runnerOfChild().Run(s.ctx, askCall)
	s.EqualError(err, askKid+" was not run: the agents it works with together read private data and can send data out")
	s.NotErrorIs(err, harness.ErrCorrectable)
}

// TestAReadCutShortByTheCallEndingIsThatEnding: a read that fails because the call was stopped is
// reported as the call being stopped, not as a child that could not be reached.
func (s *ChildConversationSuite) TestAReadCutShortByTheCallEndingIsThatEnding() {
	ctx, cancel := context.WithCancel(s.ctx)
	defer cancel()
	s.failReads("agent_configs", s.child.Name).cancel = cancel

	_, err := s.runnerOfChild().Run(ctx, askCall)

	s.ErrorIs(err, context.Canceled)
	s.NotErrorIs(err, harness.ErrCorrectable)
	s.EqualError(err, askKid+" was stopped before it finished")
}

// askCall is the parent's model calling the child.
var askCall = llm.ToolCall{Name: askKid, Arguments: `{"input":"look into it"}`}

// runnerOfChild is the runner of a parent that offers the child, with no session of its own.
func (s *ChildConversationSuite) runnerOfChild() *childRunner {
	return &childRunner{
		manager: s.manager, parent: &Session{id: "parent"}, spec: Spec{CustomerID: s.customerID},
		children: map[string]store.ChildAgent{askKid: {Config: s.child.Name, Tool: askKid}}, slots: make(chan struct{}, 1),
	}
}
