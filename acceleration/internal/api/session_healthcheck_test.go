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

// checkEvery is the suite's healthcheck interval, short enough that a test sees several.
const checkEvery = 50 * time.Millisecond

// SessionHealthcheckSuite covers the healthcheck frame an events socket is sent when it asks for
// one, on the node running the session and on one relaying it.
type SessionHealthcheckSuite struct {
	RouterSuite

	// interval is the router's own, before the suite shortened it.
	interval time.Duration
	// other is a node running nothing, whose sockets are relayed to the suite's node.
	other *httptest.Server
}

func TestSessionHealthcheckSuite(t *testing.T) {
	runSuite(t, new(SessionHealthcheckSuite))
}

func (s *SessionHealthcheckSuite) SetupSuite() {
	s.RouterSuite.SetupSuite()
	s.interval = s.router.healthcheckEvery
	s.router.healthcheckEvery = checkEvery
	other, server := s.otherRouter(nil)
	server.healthcheckEvery = checkEvery
	s.other = other
}

func (s *SessionHealthcheckSuite) SetupTest() {
	s.useApp(s.data.createApp())
}

func (s *SessionHealthcheckSuite) TestTheRouterChecksEveryTenSeconds() {
	s.Equal(10*time.Second, s.interval, "the spec tells clients 10000 ms")
}

func (s *SessionHealthcheckSuite) TestASocketThatAsksForHealthchecksIsSentThemWhileTheSessionIsQuiet() {
	watching := s.serverClient.opens(s.events(s.inWriting().Id, "healthcheck=true"))

	first := s.await(watching, "healthcheck")
	s.await(watching, "healthcheck")

	s.Equal(float64(checkEvery.Milliseconds()), first["interval_ms"], "the healthcheck names the router's interval")
}

func (s *SessionHealthcheckSuite) TestASocketThatDoesNotAskForHealthchecksIsSentNone() {
	watching := s.serverClient.opens(s.events(s.inWriting().Id, ""))

	s.NotContains(s.typesWithin(watching, 5*checkEvery), "healthcheck")
}

func (s *SessionHealthcheckSuite) TestAHealthcheckCarriesNoCursor() {
	watching := s.serverClient.opens(s.events(s.inWriting().Id, "resumable=true&healthcheck=true"))
	s.await(watching, "resumed")

	s.NotContains(s.await(watching, "healthcheck"), "cursor")
}

func (s *SessionHealthcheckSuite) TestASocketThatComesBackIsNotSentTheHealthchecksItMissed() {
	opened := s.inWriting()
	watching := s.serverClient.opens(s.events(opened.Id, "resumable=true&healthcheck=true"))
	last := s.await(watching, "resumed")["cursor"].(string)
	s.await(watching, "healthcheck")
	s.Require().NoError(watching.Close())

	again := s.serverClient.opens(s.events(opened.Id, "cursor="+url.QueryEscape(last)))

	sent := s.typesWithin(again, 5*checkEvery)
	s.Require().NotEmpty(sent)
	s.Equal("resumed", sent[0])
	s.NotContains(sent, "healthcheck")
}

func (s *SessionHealthcheckSuite) TestASocketOnANodeNotRunningTheSessionIsSentHealthchecks() {
	opened := s.inWriting()

	watching := s.serverClient.on(s.other).opens(s.events(opened.Id, "healthcheck=true"))

	s.Equal(float64(checkEvery.Milliseconds()), s.await(watching, "healthcheck")["interval_ms"])
}

// inWriting opens a conversation that keeps no transcript, the cheapest session with an
// events socket.
func (s *SessionHealthcheckSuite) inWriting() Session {
	return s.serverClient.createSession(CreateSessionRequest{Incognito: pointerTo(true), Llm: pointerTo("llm-flow")})
}

func (s *SessionHealthcheckSuite) events(id, query string) string {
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
