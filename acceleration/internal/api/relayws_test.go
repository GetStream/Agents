//go:build integration

package api

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/GetStream/Vision-Agents/acceleration/internal/node"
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
	s.Contains(answered["text"], answer, "the conversation's own answer did not reach the proxied socket")
	s.NotEmpty(answered["turn_id"])
}

// Defect: streamed response_delta frames arriving out of order across nodes, or overtaken by
// the trailing responded frame.
func (s *RelayedSessionSuite) TestStreamedDeltasArriveInOrderAcrossNodes() {
	opened := s.inWriting(CreateSessionRequest{Llm: pointerTo("streamed/streamed-model")})
	watching := s.watchFromTheOtherNode(opened.Id)

	s.respond(opened.Id, "count")

	want := make([]string, 100)
	for i := range want {
		want[i] = fmt.Sprintf("[%03d]", i)
	}
	var got []string
	s.Require().NoError(watching.SetReadDeadline(time.Now().Add(settleFor)))
	for {
		var received frame
		s.Require().NoError(watching.ReadJSON(&received))
		switch received["type"] {
		case "response_delta":
			got = append(got, received["text"].(string))
		case "responded":
			s.Equal(want, got, "streamed deltas arrived out of order across nodes")
			s.Equal(strings.Join(want, ""), received["text"])
			return
		}
	}
}

// Defect: proxying a socket duplicates outer middleware headers (CORS, request id, timing)
// because both the entry node and the owning node set them.
func (s *RelayedSessionSuite) TestAProxiedSocketDoesNotDuplicateResponseHeaders() {
	opened := s.inWriting(CreateSessionRequest{})
	path := "/v1/agents/sessions/" + opened.Id + "/events"

	withOrigin := func(client *testClient) *testClient {
		copy := *client
		copy.header = client.header.Clone()
		copy.header.Set("Origin", "https://app.example.com")
		return &copy
	}

	connection, response, err := withOrigin(s.serverClient.on(s.other)).dial(path)
	s.Require().NoError(err)
	s.T().Cleanup(func() { _ = connection.Close() })
	s.Equal([]string{"https://app.example.com"}, response.Header.Values("Access-Control-Allow-Origin"))
	s.Len(response.Header.Values(RequestIDHeader), 1)
	s.Empty(response.Header.Values("Server-Timing"))

	_, refused, err := withOrigin(s.data.backendOfAnotherApp().on(s.other)).dial(path)
	s.Require().Error(err)
	s.Require().NotNil(refused)
	s.Equal(http.StatusNotFound, refused.StatusCode)
	s.Equal([]string{"https://app.example.com"}, refused.Header.Values("Access-Control-Allow-Origin"))
	s.Len(refused.Header.Values(RequestIDHeader), 1)
	s.Len(refused.Header.Values("Server-Timing"), 1)
}

// Defect: a session whose owning node cannot be reached fails to report unavailable on its
// events socket, or falls back to pretending the session does not exist.
func (s *RelayedSessionSuite) TestAnUnreachableOwningNodeIsAnsweredUnavailable() {
	closed, err := net.Listen("tcp", "127.0.0.1:0")
	s.Require().NoError(err)
	deadAddr := closed.Addr().String()
	s.Require().NoError(closed.Close())

	ghost, err := node.NewDirectory(node.DirectoryOptions{
		Redis:   s.live.Redis(),
		Address: deadAddr,
		Prefix:  s.relayPrefix,
	})
	s.Require().NoError(err)
	s.T().Cleanup(ghost.Close)

	id := s.utils.uuid()
	ghost.Hold(context.Background(), id, "", "")
	s.T().Cleanup(func() { ghost.Release(context.Background(), id) })

	status, message := s.serverClient.on(s.other).refusal("/v1/agents/sessions/" + id + "/events")
	s.Equal(http.StatusServiceUnavailable, status)
	s.Equal(unreachableNode, message)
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
	s.Equal(false, asked["run"], "what it said it runs did not reach the owning node")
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

	s.Empty(read)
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
	s.NotEmpty(s.await(again, "responded")["cursor"], "what was said while it was gone reached the resumed socket")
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
