package agent

import (
	"slices"
	"strings"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/harness"
	"github.com/GetStream/Vision-Agents/acceleration/internal/llm"
	"github.com/GetStream/Vision-Agents/acceleration/internal/options"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
)

// resultFor returns the tool result a request carried for the call with this id.
func resultFor(request llm.ResponseParams, callID string) (llm.Message, bool) {
	at := slices.IndexFunc(request.Input, func(message llm.Message) bool {
		return message.Role == llm.ToolResult && message.ToolCallID == callID
	})
	if at < 0 {
		return llm.Message{}, false
	}
	return request.Input[at], true
}

// endsWithAnswer reports whether the agent's history ends with a reply that calls nothing.
func (s *AgentSuite) endsWithAnswer() bool {
	history := s.history()
	return len(history) > 0 && history[len(history)-1].Role == llm.Assistant &&
		len(history[len(history)-1].ToolCalls) == 0
}

func (s *AgentSuite) TestACallForAHiddenToolIsAnsweredAndTheTurnEnds() {
	// A call nobody answers leaves the turn waiting for a result, so the model is told the
	// tool is not one of its tools and the turn goes on to an answer.
	s.defersRefunds()
	s.joinText()
	s.model.reply = []string{"Refunding."}
	s.model.then = []string{"I can't refund that here."}
	s.asksFor("refund_last_order", `{}`)

	_, err := s.agent.RespondTo(s.ctx, "I want my money back", nil, options.LLM{})
	s.Require().NoError(err)

	s.eventually(func() bool { return len(s.model.requests()) == 2 }, "the model was never answered after it called a hidden tool")
	s.eventually(s.endsWithAnswer, "the turn never ended with an answer")
	s.eventually(func() bool { return !s.agent.Busy() }, "the agent still had work after the turn ended")
	result, answered := resultFor(s.model.requests()[1], "call-1")
	s.Require().True(answered, "the call for the hidden tool had no result")
	s.Contains(result.Content, "refund_last_order is not one of your tools")
	s.NotContains(result.Content, "money back", "the result showed the hidden tool's description")
	s.NotContains(offeredNames(toolsOf(s.model.requests()[1].Tools)), "refund_last_order", "the hidden tool was offered")
	s.Empty(s.runner.asked(), "the hidden tool ran")
	s.Equal(s.model.requests()[0].ID, s.awaitToolRan().TurnID, "the refused call was reported on no reply")
	s.never(func() bool { return len(s.model.requests()) > 2 }, "the turn kept asking the model after it answered")
}

func (s *AgentSuite) TestASpokenCallForAToolNeverOfferedIsAnsweredAndSaid() {
	s.ownsTools("order 12 ships tomorrow")
	s.join(false)
	s.model.reply = []string{"Let me check."}
	s.model.then = []string{"I can't do that on this call."}
	s.asksFor("refund_order", `{"order":"12"}`)
	participant := stt.Participant{ID: "alice"}
	s.speak(participant)

	s.says(participant, "refund order twelve")

	s.eventually(func() bool { return s.spokenText("I can't do that on this call") },
		"the caller was left in silence after the model called a tool it was never offered")
	result, answered := resultFor(s.model.requests()[1], "call-1")
	s.Require().True(answered, "the call for the unknown tool had no result")
	s.Contains(result.Content, "refund_order is not one of your tools")
	s.Empty(s.runner.asked(), "a tool the model was never offered ran")
}

func (s *AgentSuite) TestAReplyCallingAKnownAndAnUnknownToolRunsTheKnownOne() {
	s.ownsTools("order 12 ships tomorrow")
	s.joinText()
	s.model.reply = []string{"Checking."}
	s.model.then = []string{"Order 12 ships tomorrow."}
	s.model.calls = []llm.ToolCall{
		{ID: "call-1", Name: "refund_order", Arguments: `{"order":"12"}`},
		{ID: "call-2", Name: "lookup_order", Arguments: `{"order":"12"}`},
	}

	_, err := s.agent.RespondTo(s.ctx, "where is order twelve, and refund it", nil, options.LLM{})
	s.Require().NoError(err)

	s.eventually(func() bool { return len(s.model.requests()) == 2 }, "the model was never answered")
	s.eventually(s.endsWithAnswer, "the turn never ended with an answer")
	s.Require().Len(s.runner.asked(), 1)
	s.Equal("lookup_order", s.runner.asked()[0].Name)
	known, answered := resultFor(s.model.requests()[1], "call-2")
	s.Require().True(answered, "the known call had no result")
	s.Equal("order 12 ships tomorrow", known.Content)
	unknown, answered := resultFor(s.model.requests()[1], "call-1")
	s.Require().True(answered, "the unknown call had no result")
	s.Contains(unknown.Content, "refund_order is not one of your tools")
	s.never(func() bool { return len(s.model.requests()) > 2 }, "the two results started more than one reply")
}

// resultsFor returns every tool result a request carried for the calls with this id.
func resultsFor(request llm.ResponseParams, callID string) []string {
	var results []string
	for _, message := range request.Input {
		if message.Role == llm.ToolResult && message.ToolCallID == callID {
			results = append(results, message.Content)
		}
	}
	return results
}

func (s *AgentSuite) TestTwoHiddenCallsSharingAnIDAreBothRefused() {
	// Providers pass the model's call ids through, and nothing makes them unique. Each refused
	// call keeps its own answer, so the second call is refused as well and never runs.
	s.ownsTools("refunded")
	s.joinText()
	s.model.reply = []string{"Refunding."}
	s.model.then = []string{"I can't refund those here."}
	s.model.calls = []llm.ToolCall{
		{ID: "call-1", Name: "refund_order", Arguments: `{"order":"12"}`},
		{ID: "call-1", Name: "refund_order", Arguments: `{"order":"13"}`},
	}

	_, err := s.agent.RespondTo(s.ctx, "refund orders twelve and thirteen", nil, options.LLM{})
	s.Require().NoError(err)

	s.eventually(func() bool { return len(s.model.requests()) == 2 }, "the model was never answered")
	s.eventually(s.endsWithAnswer, "the turn never ended with an answer")
	s.Empty(s.runner.asked(), "a tool the reply was not offered ran")
	results := resultsFor(s.model.requests()[1], "call-1")
	s.Require().NotEmpty(results, "the calls had no result")
	for _, result := range results {
		s.Contains(result, "refund_order is not one of your tools")
	}
}

func (s *AgentSuite) TestAKnownAndAHiddenCallSharingAnIDRunOnlyTheKnownOne() {
	s.ownsTools("order 12 ships tomorrow")
	s.joinText()
	s.model.reply = []string{"Checking."}
	s.model.then = []string{"Order 12 ships tomorrow."}
	s.model.calls = []llm.ToolCall{
		{ID: "call-1", Name: "lookup_order", Arguments: `{"order":"12"}`},
		{ID: "call-1", Name: "refund_order", Arguments: `{"order":"12"}`},
	}

	_, err := s.agent.RespondTo(s.ctx, "where is order twelve, and refund it", nil, options.LLM{})
	s.Require().NoError(err)

	s.eventually(func() bool { return len(s.model.requests()) == 2 }, "the model was never answered")
	s.eventually(s.endsWithAnswer, "the turn never ended with an answer")
	s.eventually(func() bool { return !s.agent.Busy() }, "the agent still had work after the turn ended")
	s.Require().Len(s.runner.asked(), 1, "the runner was asked for something other than the offered tool")
	s.Equal("lookup_order", s.runner.asked()[0].Name)
}

func (s *AgentSuite) TestACallForAToolLoadedInTheSameReplyIsRefused() {
	// The reply was not offered the tool it loads, so its calls for that tool are refused even
	// when the load has finished by the time they run. Several calls give the load more chances
	// to finish first.
	s.defersRefunds()
	s.joinText()
	s.model.reply = []string{"Refunding."}
	s.model.then = []string{"I can't refund those yet."}
	s.model.calls = []llm.ToolCall{
		{ID: "call-1", Name: harness.LoadToolName, Arguments: `{"names":["refund_last_order"]}`},
		{ID: "call-2", Name: "refund_last_order", Arguments: `{"order":"2"}`},
		{ID: "call-3", Name: "refund_last_order", Arguments: `{"order":"3"}`},
		{ID: "call-4", Name: "refund_last_order", Arguments: `{"order":"4"}`},
		{ID: "call-5", Name: "refund_last_order", Arguments: `{"order":"5"}`},
		{ID: "call-6", Name: "refund_last_order", Arguments: `{"order":"6"}`},
		{ID: "call-7", Name: "refund_last_order", Arguments: `{"order":"7"}`},
		{ID: "call-8", Name: "refund_last_order", Arguments: `{"order":"8"}`},
		{ID: "call-9", Name: "refund_last_order", Arguments: `{"order":"9"}`},
	}

	_, err := s.agent.RespondTo(s.ctx, "I want my money back", nil, options.LLM{})
	s.Require().NoError(err)

	s.eventually(func() bool { return len(s.model.requests()) >= 2 }, "the model was never answered")
	s.eventually(func() bool { return !s.agent.Busy() }, "the agent still had work after the turn ended")
	s.Empty(s.runner.asked(), "a tool the reply was not offered ran")
}

func (s *AgentSuite) TestACallThatCarriesNoToolIsRefusedWhenItIsNotOffered() {
	// A call handed over without its tool is looked up in the tools offered now. When it is
	// not there, it is refused instead of going to the runner with no approval to ask.
	s.ownsTools("refunded")
	s.joinText()

	s.agent.runTool(harness.ToolRequested{TurnID: "turn-1", Call: llm.ToolCall{ID: "call-1", Name: "refund_order", Arguments: `{"order":"12"}`}})

	ran := s.awaitToolRan()
	s.Contains(ran.Result, "refund_order is not one of your tools")
	s.Empty(s.runner.asked(), "a tool that is not offered ran")
}

func (s *AgentSuite) TestACallForAnOfferedToolStillRunsAndIsAnswered() {
	// The control: on main a call for an offered tool runs once and its result is the only
	// thing the next request answers it with.
	s.ownsTools("order 12 ships tomorrow")
	s.joinText()
	s.model.reply = []string{"Checking."}
	s.model.then = []string{"Order 12 ships tomorrow."}
	s.asksFor("lookup_order", `{"order":"12"}`)

	_, err := s.agent.RespondTo(s.ctx, "where is order twelve", nil, options.LLM{})
	s.Require().NoError(err)

	s.eventually(func() bool { return len(s.model.requests()) == 2 }, "the model was never answered")
	s.eventually(s.endsWithAnswer, "the turn never ended with an answer")
	s.Require().Len(s.runner.asked(), 1)
	s.Equal("lookup_order", s.runner.asked()[0].Name)
	result, answered := resultFor(s.model.requests()[1], "call-1")
	s.Require().True(answered, "the call had no result")
	s.Equal("order 12 ships tomorrow", result.Content)
	s.False(strings.HasPrefix(result.Content, didNotWork), "the offered tool was refused")
	s.never(func() bool { return len(s.model.requests()) > 2 }, "the turn kept asking the model after it answered")
}

func (s *AgentSuite) TestASpokenCallToPressThatWasNeverOfferedIsStillAnswered() {
	// A press is not followed by a reply, because the menu answers it. With no menu on the
	// line the refusal is all that comes back, so the model is asked again.
	s.ownsTools("order 12 ships tomorrow")
	s.join(false)
	s.model.reply = []string{"One moment."}
	s.model.then = []string{"There is no menu on this call."}
	s.asksFor(toolPress, `{"digits":"1"}`)
	participant := stt.Participant{ID: "alice"}
	s.speak(participant)

	s.says(participant, "press one")

	s.eventually(func() bool { return s.spokenText("There is no menu on this call") },
		"the caller was left in silence after the model pressed with no menu offered")
	result, answered := resultFor(s.model.requests()[1], "call-1")
	s.Require().True(answered, "the press had no result")
	s.Contains(result.Content, "press is not one of your tools")
}

func (s *AgentSuite) TestAWrittenReplyThatPressesIsAnswered() {
	// A written conversation has no phone menu, so press is never offered there. A refused
	// press is not answered by a menu either, so the model is asked again.
	s.ownsTools("order 12 ships tomorrow")
	s.joinText()
	s.model.reply = []string{"Pressing."}
	s.model.then = []string{"There is no menu here."}
	s.asksFor(toolPress, `{"digits":"1"}`)

	_, err := s.agent.RespondTo(s.ctx, "press one", nil, options.LLM{})
	s.Require().NoError(err)

	s.eventually(func() bool { return len(s.model.requests()) == 2 }, "the refused press was never answered")
	s.eventually(s.endsWithAnswer, "the turn never ended with an answer")
	result, answered := resultFor(s.model.requests()[1], "call-1")
	s.Require().True(answered, "the press had no result")
	s.Contains(result.Content, "press is not one of your tools")
}

func (s *AgentSuite) TestTwoNativeCallsSharingAnIDForAToolNotOfferedNeverRun() {
	peer, runner := s.joinNativeWithALookup()

	s.nativeSend(peer, `{"type":"response.created","response":{"id":"r1"}}`)
	s.nativeSend(peer, `{"type":"response.function_call_arguments.done","response_id":"r1","call_id":"call1","name":"refund_order","arguments":"{\"order\":\"1\"}"}`)
	s.nativeSend(peer, `{"type":"response.function_call_arguments.done","response_id":"r1","call_id":"call1","name":"refund_order","arguments":"{\"order\":\"2\"}"}`)

	ran := s.awaitToolRan()
	s.ErrorContains(ran.Err, "refund_order is not one of your tools")
	s.never(func() bool { return len(runner.asked()) > 0 }, "a tool the model is not offered was run")
}

func (s *AgentSuite) TestACallForAToolLoadedWhileItWaitsIsRefused() {
	// The refused call waits until the load has made the tool available, then runs its
	// check. It must still be refused, because the reply was never offered the tool.
	s.defersRefunds()
	s.joinText()
	s.agent.options.OnToolStarted = func(started ToolStarted) {
		if started.Tool != "refund_last_order" {
			return
		}
		deadline := time.Now().Add(settleFor)
		for time.Now().Before(deadline) {
			if slices.Contains(offeredNames(s.agent.availableTools().Tools), "refund_last_order") {
				return
			}
			time.Sleep(time.Millisecond)
		}
	}
	s.model.reply = []string{"Refunding."}
	s.model.then = []string{"I can't refund those yet."}
	s.model.calls = []llm.ToolCall{
		{ID: "call-1", Name: harness.LoadToolName, Arguments: `{"names":["refund_last_order"]}`},
		{ID: "call-2", Name: "refund_last_order", Arguments: `{"order":"2"}`},
	}

	_, err := s.agent.RespondTo(s.ctx, "I want my money back", nil, options.LLM{})
	s.Require().NoError(err)

	s.eventually(func() bool { return len(s.model.requests()) >= 2 }, "the model was never answered")
	s.eventually(func() bool { return !s.agent.Busy() }, "the agent still had work after the turn ended")
	s.Empty(s.runner.asked(), "a tool the reply was not offered ran")
}
