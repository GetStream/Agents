package agent

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/GetStream/Vision-Agents/acceleration/internal/harness"
	"github.com/GetStream/Vision-Agents/acceleration/internal/sts/openairealtime"
)

func (s *AgentSuite) TestANativeTurnRunsNoMoreToolRoundsThanItsLimit() {
	peer, runner := s.joinNativeLookingUp(openairealtime.OpenAI, 2)

	choices := s.chainNativeCalls(peer, 1, 4)

	s.Equal([]string{"1", "2"}, ordersLookedUp(runner), "the model chained more tool rounds than max_tool_rounds allows")
	s.Equal([]string{"", "none", "none", "none"}, choices,
		"the reply after the last allowed round was still offered tools")
	s.Equal([]string{"call3", "call4"}, s.refusedAsSpent())
}

func (s *AgentSuite) TestANativeTurnUnderItsToolRoundLimitKeepsItsTools() {
	// The expected values are what the base, with no limit on a native turn, does.
	peer, runner := s.joinNativeLookingUp(openairealtime.OpenAI, 0)

	choices := s.chainNativeCalls(peer, 1, 2)

	s.Equal([]string{"1", "2"}, ordersLookedUp(runner))
	s.Equal([]string{"", ""}, choices)
	s.Empty(s.refusedAsSpent())
}

func (s *AgentSuite) TestANativeTurnTakesTheDefaultToolRoundLimit() {
	peer, runner := s.joinNativeLookingUp(openairealtime.OpenAI, 0)

	choices := s.chainNativeCalls(peer, 1, 9)

	s.Len(ordersLookedUp(runner), 8, "a native turn with no max_tool_rounds set takes the cascade's 8")
	s.Equal([]string{"", "", "", "", "", "", "", "none", "none"}, choices)
}

func (s *AgentSuite) TestANegativeToolRoundLimitLeavesANativeTurnUnlimited() {
	peer, runner := s.joinNativeLookingUp(openairealtime.OpenAI, -1)

	choices := s.chainNativeCalls(peer, 1, 3)

	s.Equal([]string{"1", "2", "3"}, ordersLookedUp(runner))
	s.Equal([]string{"", "", ""}, choices)
}

func (s *AgentSuite) TestACallerWhoSpeaksStartsTheNativeToolRoundsAgain() {
	peer, runner := s.joinNativeLookingUp(openairealtime.OpenAI, 2)
	first := s.chainNativeCalls(peer, 1, 2)

	s.nativeSend(peer, `{"type":"input_audio_buffer.speech_started"}`)
	s.stoppedSpeaking(peer)
	second := s.chainNativeCalls(peer, 3, 4)

	s.Equal([]string{"1", "2", "3", "4"}, ordersLookedUp(runner))
	s.Equal([]string{"", "none", "", "none"}, slices.Concat(first, second))
}

func (s *AgentSuite) TestACallerWhoTypesStartsTheNativeToolRoundsAgain() {
	peer, runner := s.joinNativeLookingUp(openairealtime.OpenAI, 2)
	first := s.chainNativeCalls(peer, 1, 2)

	s.Require().NoError(s.agent.SimpleResponse(s.ctx, "and my other order?"))
	s.nativeFrame(peer, "conversation.item.create")
	s.nativeFrame(peer, "response.create")
	second := s.chainNativeCalls(peer, 3, 4)

	s.Equal([]string{"1", "2", "3", "4"}, ordersLookedUp(runner))
	s.Equal([]string{"", "none", "", "none"}, slices.Concat(first, second))
}

func (s *AgentSuite) TestTheCallsOfOneNativeReplyAreOneToolRound() {
	peer, runner := s.joinNativeLookingUp(openairealtime.OpenAI, 2)

	s.nativeSend(peer, `{"type":"response.created","response":{"id":"r1"}}`)
	s.nativeSend(peer, lookupCall("r1", "call1a", "1a"))
	s.nativeSend(peer, lookupCall("r1", "call1b", "1b"))
	s.nativeSend(peer, `{"type":"response.done","response":{"id":"r1","status":"completed"}}`)
	both := []string{s.nativeAnswerChoice(peer), s.nativeAnswerChoice(peer)}
	next := s.chainNativeCalls(peer, 2, 3)

	s.ElementsMatch([]string{"1a", "1b", "2"}, ordersLookedUp(runner))
	s.Equal([]string{"", ""}, both, "two calls of one reply took two rounds")
	s.Equal([]string{"none", "none"}, next)
}

func (s *AgentSuite) TestALaterCallOfTheReplyThatSpentTheRoundsStillRuns() {
	// All the calls of one reply belong to its round, so one that arrives after another of
	// them was answered is not past the limit.
	peer, runner := s.joinNativeLookingUp(openairealtime.OpenAI, 1)

	s.nativeSend(peer, `{"type":"response.created","response":{"id":"r1"}}`)
	s.nativeSend(peer, lookupCall("r1", "call1a", "1a"))
	first := s.nativeAnswerChoice(peer)
	s.nativeSend(peer, lookupCall("r1", "call1b", "1b"))
	s.nativeSend(peer, `{"type":"response.done","response":{"id":"r1","status":"completed"}}`)
	second := s.nativeAnswerChoice(peer)

	s.Equal([]string{"1a", "1b"}, ordersLookedUp(runner))
	s.Equal([]string{"none", "none"}, []string{first, second})
	s.Empty(s.refusedAsSpent())
}

func (s *AgentSuite) TestNativeCallsWithNoReplyAreEachAToolRound() {
	peer, runner := s.joinNativeLookingUp(openairealtime.OpenAI, 2)

	var choices []string
	for _, order := range []string{"1", "2", "3"} {
		s.nativeSend(peer, lookupCall("", "call"+order, order))
		choices = append(choices, s.nativeAnswerChoice(peer))
	}

	s.Equal([]string{"1", "2"}, ordersLookedUp(runner))
	s.Equal([]string{"", "none", "none"}, choices)
	s.Equal([]string{"call3"}, s.refusedAsSpent())
}

func (s *AgentSuite) TestANativeModelThatCannotBeAskedForNoToolsHasItsLaterCallsRefused() {
	peer, runner := s.joinNativeLookingUp(openairealtime.XAI, 2)

	choices := s.chainNativeCalls(peer, 1, 4)

	s.Equal([]string{"1", "2"}, ordersLookedUp(runner))
	s.Equal([]string{"", "", "", ""}, choices, "xAI's realtime API documents no tool_choice")
	s.Equal([]string{"call3", "call4"}, s.refusedAsSpent())
}

func (s *AgentSuite) TestTheSecondCallOfARefusedReplyIsRefusedToo() {
	peer, runner := s.joinNativeLookingUp(openairealtime.XAI, 2)
	s.chainNativeCalls(peer, 1, 2)

	s.nativeSend(peer, `{"type":"response.created","response":{"id":"r3"}}`)
	s.nativeSend(peer, lookupCall("r3", "call3a", "3a"))
	s.nativeFrame(peer, "conversation.item.create")
	s.nativeSend(peer, lookupCall("r3", "call3b", "3b"))
	s.nativeSend(peer, `{"type":"response.done","response":{"id":"r3","status":"completed"}}`)
	s.nativeFrame(peer, "conversation.item.create")

	s.Equal([]string{"1", "2"}, ordersLookedUp(runner))
	s.Equal([]string{"call3a", "call3b"}, s.refusedAsSpent())
}

// joinNativeLookingUp joins a native agent on vendor's realtime socket, offered lookup_order
// and allowed rounds tool rounds per caller turn.
func (s *AgentSuite) joinNativeLookingUp(vendor openairealtime.Vendor, rounds int) (*nativePeer, *stubToolRunner) {
	runner := &stubToolRunner{result: "it ships tomorrow"}
	configure := func(options *Options) {
		options.ToolRunner = runner
		options.MaxToolRounds = rounds
		options.Tools = harness.Tools{Tools: []harness.Tool{{
			Name: "lookup_order", Description: "find an order by its number",
			Parameters: map[string]any{"type": "object"},
		}}}
	}
	peer := s.joinRealtimeWith(vendor, configure)
	s.nativeFrame(peer, "session.update")
	return peer, runner
}

// chainNativeCalls has replies first to last each call lookup_order for an order of their
// own, and returns the tool_choice of the reply the agent asks for with each result.
func (s *AgentSuite) chainNativeCalls(peer *nativePeer, first, last int) []string {
	var choices []string
	for n := first; n <= last; n++ {
		reply := fmt.Sprintf("r%d", n)
		s.nativeSend(peer, fmt.Sprintf(`{"type":"response.created","response":{"id":%q}}`, reply))
		s.nativeSend(peer, lookupCall(reply, fmt.Sprintf("call%d", n), fmt.Sprint(n)))
		s.nativeSend(peer, fmt.Sprintf(`{"type":"response.done","response":{"id":%q,"status":"completed"}}`, reply))
		choices = append(choices, s.nativeAnswerChoice(peer))
	}
	return choices
}

// lookupCall is a call of reply for lookup_order with the order given, and with no reply id
// when reply is empty.
func lookupCall(reply, callID, order string) string {
	arguments, _ := json.Marshal(fmt.Sprintf(`{"order":%q}`, order))
	frame := map[string]json.RawMessage{
		"type":      json.RawMessage(`"response.function_call_arguments.done"`),
		"call_id":   json.RawMessage(fmt.Sprintf("%q", callID)),
		"name":      json.RawMessage(`"lookup_order"`),
		"arguments": arguments,
	}
	if reply != "" {
		frame["response_id"] = json.RawMessage(fmt.Sprintf("%q", reply))
	}
	encoded, _ := json.Marshal(frame)
	return string(encoded)
}

// nativeAnswerChoice waits for the agent to answer a call and returns the tool_choice of the
// reply it asks for, empty when it leaves the session's own.
func (s *AgentSuite) nativeAnswerChoice(peer *nativePeer) string {
	s.nativeFrame(peer, "conversation.item.create")
	frame := s.nativeFrame(peer, "response.create")
	var response struct {
		ToolChoice string `json:"tool_choice"`
	}
	if raw, ok := frame["response"]; ok {
		s.Require().NoError(json.Unmarshal(raw, &response))
	}
	return response.ToolChoice
}

// ordersLookedUp is the order of each lookup_order the runner ran, in the order they ran.
func ordersLookedUp(runner *stubToolRunner) []string {
	var orders []string
	for _, call := range runner.asked() {
		var arguments struct {
			Order string `json:"order"`
		}
		_ = json.Unmarshal([]byte(call.Arguments), &arguments)
		orders = append(orders, arguments.Order)
	}
	return orders
}

// refusedAsSpent is the id of each call refused because the turn's tool rounds were spent.
func (s *AgentSuite) refusedAsSpent() []string {
	var refused []string
	for _, ran := range toolsRanIn(s.reported()) {
		if ran.Err != nil && ran.Err.Error() == harness.AnswerNow {
			refused = append(refused, ran.ID)
		}
	}
	return refused
}
