//go:build integration

package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/conversation"
	"github.com/GetStream/Vision-Agents/acceleration/internal/harness"
	"github.com/GetStream/Vision-Agents/acceleration/internal/llm"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// haltingLLM says a few words and calls a tool on its first request, and fails the next, as a
// provider that runs out of quota halfway through a turn does.
type haltingLLM struct {
	scriptedLLM
}

func (h *haltingLLM) Provider() string { return "halting" }
func (h *haltingLLM) Model() string    { return "halting-model" }

func (h *haltingLLM) Create(ctx context.Context, params llm.ResponseParams) (*llm.Stream, error) {
	h.mu.Lock()
	first := h.turns == 0
	h.turns++
	h.mu.Unlock()
	if !first {
		return nil, &llm.ProviderFailure{Err: errors.New("halting: insufficient_quota")}
	}
	once := &scriptedLLM{reply: "Checking.", calls: []llm.ToolCall{{
		ID: store.NewID(), Name: harness.LoadSkillTool, Arguments: `{"name":"policy"}`,
	}}}
	return once.Create(ctx, params)
}

// A turn whose model failed sends the person the notice rather than nothing.
func (s *ChannelsSuite) TestATurnThatFailedTellsThePersonToTryAgain() {
	number := s.number()
	line := s.connect(number)
	s.agentOnModel(number, "", "failing/failing-model")
	writer := s.writer()

	s.Equal(http.StatusAccepted, s.deliver(line, writer, "msg-"+s.utils.uuid(), "what is open?"))

	s.Equal(conversation.FailedTurnNotice, s.answer(writer))
}

// A turn that wrote back part of its answer before its model failed sends no notice: the
// person has a reply, and a second message would be one more billed.
func (s *ChannelsSuite) TestATurnThatFailedAfterItAnsweredSendsNoNotice() {
	number := s.number()
	line := s.connect(number)
	s.agentOnModel(number, "", "halting/halting-model")
	writer := s.writer()

	s.Equal(http.StatusAccepted, s.deliver(line, writer, "msg-"+s.utils.uuid(), "what is open?"))

	s.Equal("Checking.", s.answer(writer))
	// A notice would go out once the turn settled, 2 s after its last event (channels.settleGap).
	s.Never(func() bool { return len(s.meta.to(writer)) > 1 }, 6*time.Second, 50*time.Millisecond,
		"a notice followed the reply")
}
