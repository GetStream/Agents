//go:build integration

package api

import (
	"errors"
	"net"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// beatEvery is the suite's heartbeat interval, short enough that a test sees several.
const beatEvery = 50 * time.Millisecond

// SessionHeartbeatSuite covers the heartbeat frame an events socket is sent when it asks for
// one, on the node running the session and on one relaying it.
type SessionHeartbeatSuite struct {
	RouterSuite

	// interval is the router's own, before the suite shortened it.
	interval time.Duration
	// other is a node running nothing, whose sockets are relayed to the suite's node.
	other *httptest.Server
}

func TestSessionHeartbeatSuite(t *testing.T) {
	runSuite(t, new(SessionHeartbeatSuite))
}

func (s *SessionHeartbeatSuite) SetupSuite() {
	s.RouterSuite.SetupSuite()
	s.interval = s.router.heartbeatEvery
	s.router.heartbeatEvery = beatEvery
	other, server := s.otherRouter(nil)
	server.heartbeatEvery = beatEvery
	s.other = other
}

func (s *SessionHeartbeatSuite) SetupTest() {
	s.useApp(s.data.createApp())
}

func (s *SessionHeartbeatSuite) TestTheRouterBeatsEveryTenSeconds() {
	s.Equal(10*time.Second, s.interval, "the spec tells clients 10000 ms")
}

func (s *SessionHeartbeatSuite) TestASocketThatAsksForHeartbeatsIsSentThemWhileTheSessionIsQuiet() {
	watching := s.serverClient.opens(s.events(s.inWriting().Id, "heartbeat=true"))

	first := s.await(watching, "heartbeat")
	s.await(watching, "heartbeat")

	s.Equal(float64(beatEvery.Milliseconds()), first["interval_ms"], "the heartbeat names the router's interval")
}

func (s *SessionHeartbeatSuite) TestASocketThatDoesNotAskForHeartbeatsIsSentNone() {
	watching := s.serverClient.opens(s.events(s.inWriting().Id, ""))

	s.NotContains(s.typesWithin(watching, 5*beatEvery), "heartbeat")
}

func (s *SessionHeartbeatSuite) TestAHeartbeatCarriesNoCursor() {
	watching := s.serverClient.opens(s.events(s.inWriting().Id, "resumable=true&heartbeat=true"))
	s.await(watching, "resumed")

	s.NotContains(s.await(watching, "heartbeat"), "cursor")
}

func (s *SessionHeartbeatSuite) TestASocketThatComesBackIsNotSentTheHeartbeatsItMissed() {
	opened := s.inWriting()
	watching := s.serverClient.opens(s.events(opened.Id, "resumable=true&heartbeat=true"))
	last := s.await(watching, "resumed")["cursor"].(string)
	s.await(watching, "heartbeat")
	s.Require().NoError(watching.Close())

	again := s.serverClient.opens(s.events(opened.Id, "cursor="+url.QueryEscape(last)))

	sent := s.typesWithin(again, 5*beatEvery)
	s.Require().NotEmpty(sent)
	s.Equal("resumed", sent[0])
	s.NotContains(sent, "heartbeat")
}

func (s *SessionHeartbeatSuite) TestASocketOnANodeNotRunningTheSessionIsSentHeartbeats() {
	opened := s.inWriting()

	watching := s.serverClient.on(s.other).opens(s.events(opened.Id, "heartbeat=true"))

	s.Equal(float64(beatEvery.Milliseconds()), s.await(watching, "heartbeat")["interval_ms"])
}

// inWriting opens a conversation that keeps no transcript, the cheapest session with an
// events socket.
func (s *SessionHeartbeatSuite) inWriting() Session {
	return s.serverClient.createSession(CreateSessionRequest{Incognito: pointerTo(true), Llm: pointerTo("llm-flow")})
}

func (s *SessionHeartbeatSuite) events(id, query string) string {
	path := "/v1/agents/sessions/" + id + "/events"
	if query != "" {
		path += "?" + query
	}
	return path
}

// typesWithin reads what the socket is sent for wait and says the type of each frame. The
// socket must stay open throughout.
func (s *RouterSuite) typesWithin(connection *websocket.Conn, wait time.Duration) []string {
	s.Require().NoError(connection.SetReadDeadline(time.Now().Add(wait)))
	var types []string
	for {
		var received map[string]any
		if err := connection.ReadJSON(&received); err != nil {
			var timeout net.Error
			s.Require().True(errors.As(err, &timeout) && timeout.Timeout(), "the socket closed: %v", err)
			return types
		}
		kind, _ := received["type"].(string)
		types = append(types, kind)
	}
}
