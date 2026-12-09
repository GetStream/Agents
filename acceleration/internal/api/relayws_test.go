//go:build integration

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"runtime/pprof"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/GetStream/Vision-Agents/acceleration/internal/auth"
	"github.com/GetStream/Vision-Agents/acceleration/internal/errcode"
	"github.com/GetStream/Vision-Agents/acceleration/internal/relay"
)

// RelayedSessionSuite covers the events socket when it does not land on the node running
// the conversation, which is every socket of a deployment with more than one node.
type RelayedSessionSuite struct {
	RouterSuite

	// other is the node that is running nothing: every session a test here opens is
	// opened on the suite's own node and watched from this one.
	other *httptest.Server
}

func TestRelayedSessionSuite(t *testing.T) {
	runSuite(t, new(RelayedSessionSuite))
}

func (s *RelayedSessionSuite) SetupSuite() {
	s.RouterSuite.SetupSuite()
	s.other = s.otherNode()
}

func (s *RelayedSessionSuite) SetupTest() {
	s.useApp(s.data.createApp())
}

func (s *RelayedSessionSuite) TestASessionIsWatchedFromANodeThatIsNotRunningIt() {
	answer := s.utils.uuid()
	opened := s.inWriting(CreateSessionRequest{
		Llm: pointerTo("echo/echo-model"), ConfigId: s.data.instructedAgent(answer),
	})
	watching := s.watchFromTheOtherNode(opened.Id)

	s.respond(opened.Id, "hello")

	answered := s.await(watching, "responded")
	s.Contains(answered["text"], answer, "the conversation's own answer did not cross the relay")
	s.NotEmpty(answered["turn_id"])
}

func (s *RelayedSessionSuite) TestAToolResultSentToTheOtherNodeReachesTheModel() {
	opened := s.inWriting(CreateSessionRequest{
		Llm: pointerTo("tooling/tool-model"),
		Tools: &[]SessionTool{{
			Name: lookupOrder, Description: "find an order by its number",
			Parameters: &map[string]any{"type": "object"},
		}},
	})
	watching := s.watchFromTheOtherNode(opened.Id)
	s.respond(opened.Id, "where is my order")

	asked := s.await(watching, "tool_call")
	s.Equal(lookupOrder, asked["name"])
	s.Require().NoError(watching.WriteJSON(map[string]any{
		"type": "tool_result", "tool_call_id": asked["id"], "output": "it ships tomorrow",
	}))

	ran := s.await(watching, "tool_ran")
	s.Equal("it ships tomorrow", ran["result"],
		"the answer did not get back to the node holding the conversation")
	s.Empty(ran["error"])
}

func (s *RelayedSessionSuite) TestADeviceOnTheOtherNodeCannotMakeTheAgentSpeak() {
	opened := s.client.createSession(CreateSessionRequest{StartVoice: pointerTo(true)})
	watching := s.client.on(s.other).opens("/v1/agents/sessions/" + opened.Id + "/events")

	s.Require().NoError(watching.WriteJSON(map[string]any{"type": "say", "text": "one moment"}))

	refused := s.await(watching, "error")
	s.Equal("command", refused["context"])
	s.Contains(refused["error"], "server-side only")
}

// A guest the router minted holds a token of kind authenticated: the node running the session
// reads it as a guest only when the relay says so, or it lets it answer approvals.
func (s *RelayedSessionSuite) TestAMintedGuestOnTheOtherNodeIsRefusedAToolApproval() {
	var minted GuestUser
	s.Require().Equal(http.StatusCreated, s.anonymousClient.do(http.MethodPost, "/v1/agents/guests", nil, &minted))
	guest := s.signedIn(auth.KindAuthenticated, minted.Id, user)
	watching := guest.on(s.other).opens("/v1/agents/sessions/" + guest.createSession(CreateSessionRequest{}).Id + "/events")

	s.Require().NoError(watching.WriteJSON(map[string]any{"type": "tool_approval", "tool_call_id": "call-1", "allowed": true}))

	refused := s.await(watching, "error")
	s.Equal(errcode.PermissionDenied, refused["code"])
	s.Contains(refused["error"], `"tool.approve"`)
}

// The refusal of a frame from the other node goes back over the relay to that socket alone, as it does
// for a socket on the node that runs the session.
func (s *RelayedSessionSuite) TestARefusedFrameFromTheOtherNodeIsAnsweredOnlyToTheSocketThatSentIt() {
	s.refusedOnlyToTheSender(s.guestClient.on(s.other))
}

func (s *RelayedSessionSuite) TestAVerbatimUpdateFromADeviceOnTheOtherNodeIsTakenAsNotVerbatim() {
	opened := s.client.createSession(CreateSessionRequest{
		Incognito: pointerTo(true), ConfigId: pointerTo(s.orderConfig(s.serverClient)),
		Tools: &[]SessionTool{{
			Name: lookupOrder, Description: "find an order by its number",
			Parameters: &map[string]any{"type": "object"},
		}},
	})
	watching := s.client.on(s.other).opens("/v1/agents/sessions/" + opened.Id + "/events")
	s.Require().NoError(watching.WriteJSON(map[string]any{"type": "respond", "text": "where is my order"}))
	asked := s.await(watching, "tool_call")

	s.Require().NoError(watching.WriteJSON(map[string]any{
		"type": "tool_update", "tool_call_id": asked["id"], "text": "as written", "verbatim": true,
	}))

	s.Equal(false, s.await(watching, "tool_updated")["verbatim"])
}

func (s *RelayedSessionSuite) TestAWatcherOnTheOtherNodeRunsOnlyWhatItSaidItRuns() {
	opened := s.inWriting(CreateSessionRequest{
		Llm: pointerTo("tooling/tool-model"),
		Tools: &[]SessionTool{{
			Name: lookupOrder, Description: "find an order by its number",
			Parameters: &map[string]any{"type": "object"},
		}},
	})
	elsewhere := s.serverClient.on(s.other).opens("/v1/agents/sessions/" + opened.Id + "/events?tools=")
	holder := s.serverClient.opens("/v1/agents/sessions/" + opened.Id + "/events")
	s.respond(opened.Id, "where is my order")

	asked := s.await(elsewhere, "tool_call")
	s.Equal(false, asked["run"], "what it said it runs did not cross the relay")
	s.Require().NoError(elsewhere.WriteJSON(map[string]any{
		"type": "tool_result", "tool_call_id": asked["id"], "error": "nothing is registered as lookup_order",
	}))
	s.Equal(true, s.await(holder, "tool_call")["run"])
	s.Require().NoError(holder.WriteJSON(map[string]any{
		"type": "tool_result", "tool_call_id": asked["id"], "output": "it ships tomorrow",
	}))
	s.Equal("it ships tomorrow", s.await(holder, "tool_ran")["result"])
}

func (s *RelayedSessionSuite) TestClosingTheSocketOnTheOtherNodeEndsTheConversation() {
	opened := s.inWriting(CreateSessionRequest{})
	watching := s.watchFromTheOtherNode(opened.Id)

	s.Require().NoError(watching.WriteJSON(map[string]any{"type": "close"}))

	s.Require().Eventually(func() bool {
		status, _ := s.serverClient.call(http.MethodGet, "/v1/agents/sessions/"+opened.Id, nil)
		return status == http.StatusNotFound
	}, settleFor, 10*time.Millisecond, "the conversation outlived the socket that closed it")
}

func (s *RelayedSessionSuite) TestTheSocketClosesWhenTheSessionEndsOnTheOtherNode() {
	opened := s.inWriting(CreateSessionRequest{})
	watching := s.watchFromTheOtherNode(opened.Id)

	s.serverClient.stopSession(opened.Id)

	s.Require().NoError(watching.SetReadDeadline(time.Now().Add(settleFor)))
	for {
		if _, _, err := watching.ReadMessage(); err != nil {
			s.True(websocket.IsCloseError(err, websocket.CloseNormalClosure),
				"a watcher is told the session ended rather than left on a dead socket: %v", err)
			return
		}
	}
}

func (s *RelayedSessionSuite) TestTheOtherNodeWaitsForTheAnswerToItsClose() {
	opened := s.inWriting(CreateSessionRequest{})
	watching := s.watchFromTheOtherNode(opened.Id)

	s.serverClient.stopSession(opened.Id)

	closed, held := s.unanswered(watching)
	s.Equal(websocket.CloseNormalClosure, closed.Code)
	s.Equal("the session ended", closed.Text)
	s.heldUntilAnswered(held)
}

// A frame the socket cannot read ends it on either node, whichever is running the session.
func (s *RelayedSessionSuite) TestAFrameThatIsNotJSONIsRefusedWithPolicyViolation() {
	watching := s.watchFromTheOtherNode(s.inWriting(CreateSessionRequest{}).Id)
	s.Require().NoError(watching.WriteMessage(websocket.TextMessage, []byte("not json")))

	s.refusedAsUnreadable(watching)
}

func (s *RelayedSessionSuite) TestJSONThatIsNotACommandIsRefusedWithPolicyViolation() {
	watching := s.watchFromTheOtherNode(s.inWriting(CreateSessionRequest{}).Id)
	s.Require().NoError(watching.WriteMessage(websocket.TextMessage, []byte("[1]")))

	s.refusedAsUnreadable(watching)
}

func (s *RelayedSessionSuite) TestABinaryFrameThatIsNotJSONIsRefusedWithPolicyViolation() {
	watching := s.watchFromTheOtherNode(s.inWriting(CreateSessionRequest{}).Id)
	s.Require().NoError(watching.WriteMessage(websocket.BinaryMessage, []byte("not json")))

	s.refusedAsUnreadable(watching)
}

// The control: a command of a type the router does not know is reported and the socket
// stays open, as on base 8705bbaf9.
func (s *RelayedSessionSuite) TestACommandOfAnUnknownTypeIsReportedAndTheSocketStaysOpen() {
	watching := s.watchFromTheOtherNode(s.inWriting(CreateSessionRequest{}).Id)

	s.unknownCommandLeavesTheSocketOpen(watching, websocket.TextMessage, `{"type":"nope"}`, `unknown command "nope"`)
}

// A command in a binary frame is read as one in a text frame.
func (s *RelayedSessionSuite) TestACommandInABinaryFrameIsReportedAndTheSocketStaysOpen() {
	watching := s.watchFromTheOtherNode(s.inWriting(CreateSessionRequest{}).Id)

	s.unknownCommandLeavesTheSocketOpen(watching, websocket.BinaryMessage, `{"type":"nope"}`, `unknown command "nope"`)
}

// An object with no type is a command of no type: reported, not refused.
func (s *RelayedSessionSuite) TestAnObjectWithNoTypeIsReportedAndTheSocketStaysOpen() {
	watching := s.watchFromTheOtherNode(s.inWriting(CreateSessionRequest{}).Id)

	s.unknownCommandLeavesTheSocketOpen(watching, websocket.TextMessage, `{}`, `unknown command ""`)
}

// An object whose type is not a string cannot be read as a command and is refused.
func (s *RelayedSessionSuite) TestACommandWhoseTypeIsNotAStringIsRefusedWithPolicyViolation() {
	watching := s.watchFromTheOtherNode(s.inWriting(CreateSessionRequest{}).Id)
	s.Require().NoError(watching.WriteMessage(websocket.TextMessage, []byte(`{"type":1}`)))

	s.refusedAsUnreadable(watching)
}

// The control: a caller that closes first is answered with its own close, as on base
// 8705bbaf9.
func (s *RelayedSessionSuite) TestACallerThatClosesTheSocketIsAnsweredWithItsOwnClose() {
	watching := s.watchFromTheOtherNode(s.inWriting(CreateSessionRequest{}).Id)
	s.Require().NoError(watching.WriteMessage(websocket.CloseMessage,
		websocket.FormatCloseMessage(websocket.CloseGoingAway, "")))

	read, ended := s.socketEnd(watching)

	s.Empty(afterJoined(read))
	s.closedWith(ended, websocket.CloseGoingAway)
}

func (s *RelayedSessionSuite) TestASessionNoNodeIsRunningIsNotFound() {
	_, status := s.serverClient.on(s.other).watch(
		"/v1/agents/sessions/" + s.utils.uuid() + "/events")

	s.Equal(http.StatusNotFound, status)
}

// Who may watch is decided by the node holding the session, so this is the test that the
// node holding the socket is not the one trusted to have asked.
func (s *RelayedSessionSuite) TestAnotherAppCannotWatchASessionFromAnotherNode() {
	opened := s.inWriting(CreateSessionRequest{})

	_, status := s.data.backendOfAnotherApp().on(s.other).watch(
		"/v1/agents/sessions/" + opened.Id + "/events")

	s.Equal(http.StatusNotFound, status, "a stranger is not told the id is real")
}

func (s *RelayedSessionSuite) TestASocketOnTheOtherNodeResumesWhereItLeftOff() {
	opened := s.inWriting(CreateSessionRequest{})
	path := "/v1/agents/sessions/" + opened.Id + "/events"
	watching := s.serverClient.on(s.other).opens(path + "?resumable=true")
	last := s.await(watching, "resumed")["cursor"].(string)
	s.Require().NoError(watching.Close())
	bystander := s.serverClient.opens(path)
	s.respond(opened.Id, "hello")
	s.await(bystander, "responded")

	again := s.serverClient.on(s.other).opens(path + "?cursor=" + url.QueryEscape(last))

	s.Equal(true, s.await(again, "resumed")["complete"])
	s.NotEmpty(s.await(again, "responded")["cursor"], "what was said while it was gone crossed the relay again")
}

func (s *RelayedSessionSuite) TestClosingANodeEndsItsRelaySubscriptionsAndItsWatcherExpiry() {
	// Labelled, so its goroutines are told from those of the nodes other suites run beside it.
	label := s.utils.uuid()
	var node *Server
	pprof.Do(context.Background(), pprof.Labels("node", label), func(context.Context) {
		// A shard of its own, so no other node's watcher is answered by this one.
		node = s.newNode(s.utils.uuid(), slog.Default(), Options{Routers: s.modalities, Logger: slog.Default(), Permissions: testPermissions})
	})
	// Two subscriptions and the watcher expiry, once their goroutines have started.
	s.Require().Eventually(func() bool { return s.relayGoroutines(label) >= 3 }, 5*time.Second, 10*time.Millisecond,
		"the node runs no subscription or watcher expiry")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s.Require().NoError(node.Close(ctx))

	s.Zero(s.relayGoroutines(label), "the node's background work outlived Close")
}

// An attach the node running the session cannot answer leaves nothing of it there, though the
// node that asked may be gone before it says it gave up.
func (s *RelayedSessionSuite) TestAnAttachThatCannotBeAnsweredLeavesNothingPending() {
	opened := s.inWriting(CreateSessionRequest{})
	bus, unanswerable, answered := s.router.relayed.bus, s.utils.uuid(), s.utils.uuid()
	asking := func(watcher, cursor string) relay.Request {
		return relay.Request{
			Type: relay.Attach, Node: "gone-" + s.utils.uuid(), Session: opened.Id, Watcher: watcher,
			Owner:     relay.Owner{CustomerID: s.customerID(), Kind: string(auth.KindServer)},
			Resumable: cursor != "", Cursor: cursor,
		}
	}

	s.Require().NoError(bus.Publish(s.T().Context(), bus.CommandChannel(), asking(unanswerable, "not-a-cursor")))
	s.Require().NoError(bus.Publish(s.T().Context(), bus.CommandChannel(), asking(answered, "")))

	// Taken in order on the one subscription: once the second is held, the first was answered.
	s.Require().Eventually(func() bool {
		s.router.relayed.mu.Lock()
		defer s.router.relayed.mu.Unlock()
		_, held := s.router.relayed.proxies[answered]
		return held
	}, settleFor, 10*time.Millisecond, "the second attach was never held")
	s.router.relayed.mu.Lock()
	_, pending := s.router.relayed.pending[unanswerable]
	s.router.relayed.mu.Unlock()
	s.False(pending, "the attach it could not answer is still pending")
	s.router.relayed.dropProxy(answered)
}

func (s *RelayedSessionSuite) TestTheRouterAsksAHolderEveryThirtySecondsAndWaitsNinety() {
	s.Equal(30*time.Second, s.router.relayRefreshEvery, "the spec says the holder is asked every 30 seconds")
	s.Equal(90*time.Second, s.router.relayQuietWait, "the spec says a holder unheard from for 90 seconds is gone")
}

func (s *RelayedSessionSuite) TestASocketWhoseHolderWentQuietIsClosedSoItCanResume() {
	s.checkHoldersQuickly()
	holding, holder, _ := s.otherNodeHolding(nil, s.sealer, slog.New(slog.DiscardHandler))
	opened := s.serverClient.on(holding).createSession(CreateSessionRequest{Incognito: pointerTo(true), Llm: pointerTo("llm-flow")})
	watching := s.serverClient.opens("/v1/agents/sessions/" + opened.Id + "/events?resumable=true")
	s.await(watching, "resumed")

	// Its subscriptions end while its sessions go on, as a node that crashed or lost Redis does:
	// it sends no Closed.
	ctx, cancel := context.WithTimeout(s.T().Context(), 5*time.Second)
	defer cancel()
	s.Require().NoError(holder.Close(ctx))

	s.Require().NoError(watching.SetReadDeadline(time.Now().Add(settleFor)))
	for {
		var received map[string]any
		if err := watching.ReadJSON(&received); err != nil {
			s.True(websocket.IsCloseError(err, websocket.CloseInternalServerErr), "the socket is told the relay ended: %v", err)
			return
		}
	}
}

func (s *RelayedSessionSuite) TestASocketWhoseHolderIsStillThereOutlastsTheQuietWait() {
	s.checkHoldersQuickly()
	holding, _, _ := s.otherNodeHolding(nil, s.sealer, slog.New(slog.DiscardHandler))
	opened := s.serverClient.on(holding).createSession(CreateSessionRequest{Incognito: pointerTo(true), Llm: pointerTo("llm-flow")})
	watching := s.serverClient.opens("/v1/agents/sessions/" + opened.Id + "/events?resumable=true")
	defer watching.Close()

	s.typesWithin(watching, 3*s.router.relayQuietWait)
}

func (s *RelayedSessionSuite) TestASocketWhoseHolderNeverAnswersRefreshesIsNotTakenForGone() {
	s.checkHoldersQuickly()
	s.olderHolder()

	watching := s.serverClient.opens("/v1/agents/sessions/" + s.utils.uuid() + "/events")
	defer watching.Close()

	s.typesWithin(watching, 3*s.router.relayQuietWait)
}

func (s *RelayedSessionSuite) TestOnlyARefreshThatAsksForAnAnswerIsAnswered() {
	opened := s.inWriting(CreateSessionRequest{})
	bus, watcher := s.router.relayed.bus, s.utils.uuid()
	answers := make(chan relay.Response, 4)
	_, err := bus.Subscribe(s.T().Context(), bus.EventChannel(), func(payload []byte) {
		var response relay.Response
		if json.Unmarshal(payload, &response) == nil && response.Watcher == watcher && response.Type != relay.Frame {
			answers <- response
		}
	})
	s.Require().NoError(err)
	request := relay.Request{Node: "edge-" + s.utils.uuid(), Session: opened.Id, Watcher: watcher,
		Owner: relay.Owner{CustomerID: s.customerID(), Kind: string(auth.KindServer)}}
	attach := request
	attach.Type = relay.Attach
	s.Require().NoError(bus.Publish(s.T().Context(), bus.CommandChannel(), attach))
	s.Require().True((<-answers).AnswersRefresh, "the holder says it answers refreshes")
	defer s.router.relayed.dropProxy(watcher)

	silent, asking := request, request
	silent.Type, asking.Type, asking.AnswerRefresh = relay.Refresh, relay.Refresh, true
	s.Require().NoError(bus.Publish(s.T().Context(), bus.CommandChannel(), silent))
	s.Require().NoError(bus.Publish(s.T().Context(), bus.CommandChannel(), asking))

	// Taken in order on one subscription and answered in order, so the first answer is to the
	// first refresh that got one.
	select {
	case answer := <-answers:
		s.Equal(relay.Refreshed, answer.Type)
	case <-time.After(settleFor):
		s.Fail("the refresh that asked for an answer got none")
	}
	s.Never(func() bool { return len(answers) > 0 }, 200*time.Millisecond, 10*time.Millisecond,
		"a refresh that asked for nothing was answered, which a node from before Refreshed would pass to its client")
}

// checkHoldersQuickly has the suite's node refresh its relayed sockets' holders every 50 ms and
// close a socket whose holder has not answered for 500 ms, for this test.
func (s *RelayedSessionSuite) checkHoldersQuickly() {
	every, wait := s.router.relayRefreshEvery, s.router.relayQuietWait
	s.router.relayRefreshEvery, s.router.relayQuietWait = 50*time.Millisecond, 500*time.Millisecond
	s.T().Cleanup(func() { s.router.relayRefreshEvery, s.router.relayQuietWait = every, wait })
}

// olderHolder answers every attach on the suite's bus as a node from before Refreshed does: it
// says nothing of refreshes, and never answers one.
func (s *RelayedSessionSuite) olderHolder() {
	bus := s.router.relayed.bus
	_, err := bus.Subscribe(s.T().Context(), bus.CommandChannel(), func(payload []byte) {
		var request relay.Request
		if json.Unmarshal(payload, &request) != nil || request.Type != relay.Attach {
			return
		}
		_ = bus.Publish(context.WithoutCancel(s.T().Context()), bus.EventChannel(), relay.Response{
			Type: relay.Attached, Node: "older-" + request.Node, Watcher: request.Watcher,
			Owner: relay.Owner{CustomerID: request.Owner.CustomerID, UserID: request.Owner.UserID}.Key(),
		})
	})
	s.Require().NoError(err)
}

// relayGoroutines counts the goroutines labelled node=label that run the api or relay
// package's code.
func (s *RelayedSessionSuite) relayGoroutines(label string) int {
	var dump bytes.Buffer
	s.Require().NoError(pprof.Lookup("goroutine").WriteTo(&dump, 1))
	total := 0
	for _, stack := range strings.Split(dump.String(), "\n\n") {
		if !strings.Contains(stack, `"node":"`+label+`"`) ||
			!strings.Contains(stack, "acceleration/internal/api.") && !strings.Contains(stack, "acceleration/internal/relay.") {
			continue
		}
		var count int
		_, err := fmt.Sscanf(stack, "%d @", &count)
		s.Require().NoError(err)
		total += count
	}
	return total
}

// inWriting opens a conversation on the suite's own node that keeps no transcript, which
// is the cheapest session with an events socket.
func (s *RelayedSessionSuite) inWriting(request CreateSessionRequest) Session {
	request.Incognito = pointerTo(true)
	if request.Llm == nil {
		request.Llm = pointerTo("llm-flow")
	}
	return s.serverClient.createSession(request)
}

// watchFromTheOtherNode opens the events socket on the node that is running nothing.
func (s *RelayedSessionSuite) watchFromTheOtherNode(id string) *websocket.Conn {
	return s.serverClient.on(s.other).opens("/v1/agents/sessions/" + id + "/events")
}

func (s *RelayedSessionSuite) respond(id, text string) {
	s.Require().Equal(http.StatusNoContent, s.serverClient.do(http.MethodPost,
		"/v1/agents/sessions/"+id+"/respond", SayRequest{Text: text}, nil))
}
