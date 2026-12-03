package agent

import (
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/gorilla/websocket"

	"github.com/GetStream/Vision-Agents/acceleration/internal/harness"
	"github.com/GetStream/Vision-Agents/acceleration/internal/options"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/sts"
	"github.com/GetStream/Vision-Agents/acceleration/internal/sts/gemini"
	"github.com/GetStream/Vision-Agents/acceleration/internal/sts/openailive"
	"github.com/GetStream/Vision-Agents/acceleration/internal/sts/openairealtime"
)

func (s *AgentSuite) TestANativeTurnRunsNoMoreToolRoundsThanItsLimit() {
	peer, runner := s.joinNativeLookingUp(openairealtime.OpenAI, 2)

	choices := s.chainNativeCalls(peer, 1, 4)

	s.Equal([]string{"1", "2"}, ordersLookedUp(runner), "the model chained more tool rounds than max_tool_rounds allows")
	s.Equal([]string{"", "none", "none", "none"}, choices,
		"the reply after the last allowed round was still offered tools")
	s.Equal([]string{"call3", "call4"}, s.refusedAsSpent(4))
}

func (s *AgentSuite) TestANativeTurnUnderItsToolRoundLimitKeepsItsTools() {
	// The expected values are what the base, with no limit on a native turn, does.
	peer, runner := s.joinNativeLookingUp(openairealtime.OpenAI, 0)

	choices := s.chainNativeCalls(peer, 1, 2)

	s.Equal([]string{"1", "2"}, ordersLookedUp(runner))
	s.Equal([]string{"", ""}, choices)
	s.Empty(s.refusedAsSpent(2))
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
	both := s.nativeAnswerChoices(peer, 2)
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
	s.Empty(s.refusedAsSpent(2))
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
	s.Equal([]string{"call3"}, s.refusedAsSpent(3))
}

func (s *AgentSuite) TestANativeModelThatCannotBeAskedForNoToolsHasItsLaterCallsRefused() {
	peer, runner := s.joinNativeLookingUp(openairealtime.XAI, 2)

	choices := s.chainNativeCalls(peer, 1, 4)

	s.Equal([]string{"1", "2"}, ordersLookedUp(runner))
	s.Equal([]string{"", "", "", ""}, choices, "xAI's realtime API documents no tool_choice")
	s.Equal([]string{"call3", "call4"}, s.refusedAsSpent(4))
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
	s.Equal([]string{"call3a", "call3b"}, s.refusedAsSpent(4))
}

func (s *AgentSuite) TestGeminiChainingCallsInOneReplyRunsNoMoreToolRoundsThanItsLimit() {
	// Gemini keeps the reply open while the model chains its calls, with no turnComplete
	// between a call and what the model does with its result.
	peer, runner := s.joinGeminiLookingUp(2)

	for n := 1; n <= 4; n++ {
		s.nativeSend(peer, geminiLookupCall(n))
		s.geminiToolResponse(peer)
	}

	s.Equal([]string{"1", "2"}, ordersLookedUp(runner))
	s.Equal([]string{"call3", "call4"}, s.refusedAsSpent(4))
}

func (s *AgentSuite) TestGeminiChainingCallsAcrossUnfinishedTurnsRunsNoMoreToolRoundsThanItsLimit() {
	// A turnComplete marked IN_PROGRESS leaves the reply open, so the next call is still of it.
	peer, runner := s.joinGeminiLookingUp(2)

	for n := 1; n <= 4; n++ {
		s.nativeSend(peer, geminiLookupCall(n))
		s.geminiToolResponse(peer)
		s.nativeSend(peer, geminiAudio())
		s.nativeSend(peer, `{"serverContent":{"turnComplete":true,"interactionStatus":"IN_PROGRESS"}}`)
	}

	s.Equal([]string{"1", "2"}, ordersLookedUp(runner))
	s.Equal([]string{"call3", "call4"}, s.refusedAsSpent(4))
}

func (s *AgentSuite) TestGPTLiveChainingBackendResponsesRunsNoMoreToolRoundsThanItsLimit() {
	// Every call of one delegation belongs to the reply that handed it over.
	peer, runner := s.joinLiveLookingUp(2)

	for n := 1; n <= 4; n++ {
		s.nativeSend(peer, fmt.Sprintf(`{"type":"response.event","delegation_id":"d1","event":{"type":"response.created","response":{"id":"b%d"}}}`, n))
		s.nativeSend(peer, liveLookupCall(fmt.Sprintf("call%d", n), fmt.Sprint(n)))
		s.nativeFrame(peer, "response.item.create")
	}

	s.Equal([]string{"1", "2"}, ordersLookedUp(runner))
	s.Equal([]string{"call3", "call4"}, s.refusedAsSpent(4))
}

func (s *AgentSuite) TestGPTLiveCallsWithNoBackendResponseAreEachAToolRound() {
	peer, runner := s.joinLiveLookingUp(2)

	for n := 1; n <= 4; n++ {
		s.nativeSend(peer, liveLookupCall(fmt.Sprintf("call%d", n), fmt.Sprint(n)))
		s.nativeFrame(peer, "response.item.create")
	}

	s.Equal([]string{"1", "2"}, ordersLookedUp(runner))
	s.Equal([]string{"call3", "call4"}, s.refusedAsSpent(4))
}

func (s *AgentSuite) TestALaterCallOfTheGPTLiveBackendResponseThatSpentTheRoundsStillRuns() {
	// The calls of one backend response are one round, though the reply that handed the
	// delegation over is another response.
	peer, runner := s.joinLiveLookingUp(1)

	s.nativeSend(peer, `{"type":"response.event","delegation_id":"d1","event":{"type":"response.created","response":{"id":"b1"}}}`)
	s.nativeSend(peer, liveLookupCall("call1a", "1a"))
	s.nativeFrame(peer, "response.item.create")
	s.nativeSend(peer, liveLookupCall("call1b", "1b"))
	s.nativeFrame(peer, "response.item.create")

	s.Equal([]string{"1a", "1b"}, ordersLookedUp(runner))
	s.Empty(s.refusedAsSpent(2))
}

func (s *AgentSuite) TestTheRefusalOfACallPastTheLimitReadsAsOneSentenceEach() {
	peer, _ := s.joinNativeLookingUp(openairealtime.XAI, 1)
	s.chainNativeCalls(peer, 1, 1)

	s.nativeSend(peer, `{"type":"response.created","response":{"id":"r2"}}`)
	s.nativeSend(peer, lookupCall("r2", "call2", "2"))
	frame := s.nativeFrame(peer, "conversation.item.create")
	var item struct {
		Output string `json:"output"`
	}
	s.Require().NoError(json.Unmarshal(frame["item"], &item))

	s.Contains(item.Output, "No more tools this turn")
	s.NotContains(item.Output, "..", "the model was told the refusal with a doubled period")
}

// joinNativeLookingUp joins a native agent on vendor's realtime socket, offered lookup_order
// and allowed rounds tool rounds per caller turn.
func (s *AgentSuite) joinNativeLookingUp(vendor openairealtime.Vendor, rounds int) (*nativePeer, *stubToolRunner) {
	runner := &stubToolRunner{result: "it ships tomorrow"}
	peer := s.joinRealtimeWith(vendor, lookingUp(runner, rounds))
	s.nativeFrame(peer, "session.update")
	return peer, runner
}

// joinGeminiLookingUp is joinNativeLookingUp on Gemini's Live socket.
func (s *AgentSuite) joinGeminiLookingUp(rounds int) (*nativePeer, *stubToolRunner) {
	handshake := func(conn *websocket.Conn, frames chan map[string]json.RawMessage) bool {
		var setup map[string]json.RawMessage
		if conn.ReadJSON(&setup) != nil {
			return false
		}
		frames <- setup
		return conn.WriteMessage(websocket.TextMessage, []byte(`{"setupComplete":{}}`)) == nil
	}
	adapter := func(url string, spec routing.Spec) (sts.STS, error) {
		return gemini.New(gemini.Options{APIKey: "test", URL: url, Model: spec.Model, Tools: spec.Tools, Instructions: spec.STS.Instructions})
	}
	runner := &stubToolRunner{result: "it ships tomorrow"}
	return s.joinNativeOver(handshake, adapter, "gemini/gemini-3.8-live", lookingUp(runner, rounds)), runner
}

// joinLiveLookingUp is joinNativeLookingUp on GPT-Live, with a reply open that handed the
// delegation d1 over.
func (s *AgentSuite) joinLiveLookingUp(rounds int) (*nativePeer, *stubToolRunner) {
	handshake := func(conn *websocket.Conn, frames chan map[string]json.RawMessage) bool {
		var start map[string]json.RawMessage
		if conn.ReadJSON(&start) != nil {
			return false
		}
		frames <- start
		return conn.WriteJSON(map[string]any{"type": "session.started", "session": map[string]any{"id": "test-live", "model": "gpt-live-1"}}) == nil
	}
	adapter := func(url string, spec routing.Spec) (sts.STS, error) {
		return openailive.New(openailive.Options{
			APIKey: "test-key", URL: url, Model: spec.Model, Tools: spec.Tools,
			Instructions: spec.STS.Instructions, ReplyGap: 50 * time.Millisecond, HandshakeTimeout: 5 * time.Second,
		})
	}
	runner := &stubToolRunner{result: "it ships tomorrow"}
	peer := s.joinNativeOver(handshake, adapter, "openai/gpt-live-1", lookingUp(runner, rounds))
	_, err := s.agent.RespondTo(s.ctx, "Where are my orders?", nil, options.LLM{})
	s.Require().NoError(err)
	s.nativeFrame(peer, "response.create")
	s.nativeSend(peer, `{"type":"session.delegation.created","delegation":{"id":"d1","type":"responses","target":"responses"}}`)
	return peer, runner
}

// lookingUp offers lookup_order, run by runner, and allows rounds tool rounds per caller turn.
func lookingUp(runner *stubToolRunner, rounds int) func(*Options) {
	return func(options *Options) {
		options.ToolRunner = runner
		options.MaxToolRounds = rounds
		options.Tools = harness.Tools{Tools: []harness.Tool{{
			Name: "lookup_order", Description: "find an order by its number",
			Parameters: map[string]any{"type": "object"},
		}}}
	}
}

// geminiLookupCall is a toolCall message of Gemini's for lookup_order with order n.
func geminiLookupCall(n int) string {
	return fmt.Sprintf(`{"toolCall":{"functionCalls":[{"id":"call%d","name":"lookup_order","args":{"order":"%d"}}]}}`, n, n)
}

// liveLookupCall is GPT-Live's backend asking, in the delegation d1, for lookup_order with
// the order given.
func liveLookupCall(callID, order string) string {
	return fmt.Sprintf(`{"type":"response.event","delegation_id":"d1","event":{"type":"response.output_item.done","item":{"type":"function_call","call_id":%q,"name":"lookup_order","arguments":"{\"order\":\"%s\"}"}}}`, callID, order)
}

// geminiToolResponse waits for the agent to answer a call on Gemini, whose frames carry no type.
func (s *AgentSuite) geminiToolResponse(peer *nativePeer) {
	for {
		select {
		case frame := <-peer.frames:
			if _, ok := frame["toolResponse"]; ok {
				return
			}
		case <-time.After(settleFor):
			s.FailNow("missing toolResponse frame")
		}
	}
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
	return s.nativeAnswerChoices(peer, 1)[0]
}

// nativeAnswerChoices waits for the agent to answer count calls and returns the tool_choice of
// each reply it asks for. The answers to calls that arrive together run side by side, so their
// frames may interleave: it reads until it has seen count results and count replies, in any order.
func (s *AgentSuite) nativeAnswerChoices(peer *nativePeer, count int) []string {
	var choices []string
	items := 0
	for items < count || len(choices) < count {
		select {
		case frame := <-peer.frames:
			switch string(frame["type"]) {
			case `"conversation.item.create"`:
				items++
			case `"response.create"`:
				var response struct {
					ToolChoice string `json:"tool_choice"`
				}
				if raw, ok := frame["response"]; ok {
					s.Require().NoError(json.Unmarshal(raw, &response))
				}
				choices = append(choices, response.ToolChoice)
			}
		case <-time.After(settleFor):
			s.FailNow("missing native answer frames", "want %d results and %d replies, got %d and %d", count, count, items, len(choices))
		}
	}
	return choices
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

// refusedAsSpent waits until the agent has reported a ToolRan for each of the calls tools
// the test made, then returns the id of each one refused because the turn's tool rounds were
// spent. The events reach the collector after the frame the test waited for.
func (s *AgentSuite) refusedAsSpent(calls int) []string {
	s.eventually(func() bool { return len(toolsRanIn(s.reported())) >= calls },
		fmt.Sprintf("the agent did not report %d tool runs", calls))
	var refused []string
	for _, ran := range toolsRanIn(s.reported()) {
		if ran.Err != nil && ran.Err.Error() == errToolRoundsSpent.Error() {
			refused = append(refused, ran.ID)
		}
	}
	return refused
}
