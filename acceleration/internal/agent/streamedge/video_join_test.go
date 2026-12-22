package streamedge

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"time"

	rtc "github.com/GetStream/getstream-go-webrtc"
	"github.com/GetStream/getstream-go-webrtc/coordinator"
	"github.com/GetStream/getstream-go-webrtc/coordinator/models"
	sfu_events "github.com/GetStream/protocol/protobuf/video/sfu/event"
	sfu_models "github.com/GetStream/protocol/protobuf/video/sfu/models"
	"github.com/GetStream/protocol/protobuf/video/sfu/signal_rpc"
	"github.com/gorilla/websocket"
	"google.golang.org/protobuf/proto"

	"github.com/GetStream/Vision-Agents/acceleration/internal/agent"
)

// joinableCall is Stream's coordinator and SFU as far as a fast join needs them. The FastJoin
// answers with the people of atJoin. The websocket attaches after it, and is answered with the
// people of atAttach, as the SFU answers with who is in the call by then. The SFU the call
// moves to answers with the people of atMove.
type joinableCall struct {
	server                   *httptest.Server
	atJoin, atAttach, atMove []*sfu_models.Participant
	// refusals is how many subscription updates the SFU refuses before it takes one.
	refusals int

	mu sync.Mutex
	// forwarding is the tracks the SFU forwards, by session, as the last update it took says.
	forwarding map[string][]sfu_models.TrackType
	// attached is the websocket of the SFU the edge is on, and moved whether it is the second.
	attached *websocket.Conn
	moved    bool
}

func (s *StreamEdgeSuite) newJoinableCall(call *joinableCall) *joinableCall {
	call.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/fast_join"):
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(models.FastJoinCallResponse{Candidates: []models.SFUCandidate{{
				Server: models.SFUResponse{EdgeName: "sfu", URL: call.server.URL,
					WsEndpoint: "ws" + strings.TrimPrefix(call.server.URL, "http") + "/ws"},
				Token: "sfu-token",
			}}})
		case strings.HasSuffix(r.URL.Path, "/join"):
			// Only an edge that is moved to another SFU asks for this one.
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(models.JoinCallResponse{Credentials: models.Credentials{
				Server: models.SFUResponse{EdgeName: "sfu-2", URL: call.server.URL,
					WsEndpoint: "ws" + strings.TrimPrefix(call.server.URL, "http") + "/ws-2"},
				Token: "sfu-2-token",
			}})
		case r.URL.Path == "/ws":
			call.attach(w, r, call.atAttach, false)
		case r.URL.Path == "/ws-2":
			call.attach(w, r, call.atMove, true)
		case strings.HasSuffix(r.URL.Path, "/FastJoin"):
			answerRPC(w, &signal_rpc.FastJoinResponse{CallState: &sfu_models.CallState{Participants: call.atJoin}})
		case strings.HasSuffix(r.URL.Path, "/UpdateSubscriptions"):
			answerRPC(w, call.update(r))
		case strings.Contains(r.URL.Path, "SignalServer/"):
			// Every other call to the SFU is taken, with an empty answer.
			answerRPC(w, &signal_rpc.SendStatsResponse{})
		default:
			http.NotFound(w, r)
		}
	}))
	s.T().Cleanup(call.server.Close)
	return call
}

func answerRPC(w http.ResponseWriter, answer proto.Message) {
	body, _ := proto.Marshal(answer)
	w.Header().Set("Content-Type", "application/protobuf")
	_, _ = w.Write(body)
}

// attach answers the websocket's JoinRequest with people, and holds the websocket until the edge
// leaves or moves.
func (c *joinableCall) attach(w http.ResponseWriter, r *http.Request, people []*sfu_models.Participant, moved bool) {
	conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	for {
		_, body, err := conn.ReadMessage()
		if err != nil {
			return
		}
		var request sfu_events.SfuRequest
		if proto.Unmarshal(body, &request) != nil || request.GetJoinRequest() == nil {
			continue
		}
		c.mu.Lock()
		c.attached, c.moved = conn, moved
		c.mu.Unlock()
		if c.send(&sfu_events.SfuEvent{EventPayload: &sfu_events.SfuEvent_JoinResponse{
			JoinResponse: &sfu_events.JoinResponse{CallState: &sfu_models.CallState{Participants: people}}}}) != nil {
			return
		}
	}
}

// send sends event from the SFU the edge is on.
func (c *joinableCall) send(event *sfu_events.SfuEvent) error {
	body, _ := proto.Marshal(event)
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.attached.WriteMessage(websocket.BinaryMessage, body)
}

func (c *joinableCall) onSFU(moved bool) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.attached != nil && c.moved == moved
}

func (c *joinableCall) update(r *http.Request) *signal_rpc.UpdateSubscriptionsResponse {
	body, _ := io.ReadAll(r.Body)
	var request signal_rpc.UpdateSubscriptionsRequest
	_ = proto.Unmarshal(body, &request)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.refusals > 0 {
		c.refusals--
		return &signal_rpc.UpdateSubscriptionsResponse{Error: &sfu_models.Error{Message: "try again"}}
	}
	// An update replaces the one before.
	c.forwarding = map[string][]sfu_models.TrackType{}
	for _, track := range request.GetTracks() {
		c.forwarding[track.GetSessionId()] = append(c.forwarding[track.GetSessionId()], track.GetTrackType())
	}
	return &signal_rpc.UpdateSubscriptionsResponse{}
}

func (c *joinableCall) forwards(sessionID string) []sfu_models.TrackType {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]sfu_models.TrackType(nil), c.forwarding[sessionID]...)
}

// joinSeeing joins call with an edge that sees video.
func (s *StreamEdgeSuite) joinSeeing(call *joinableCall) *Edge {
	return s.joining(call, &Video{Every: time.Second, MaxFrames: 10})
}

func (s *StreamEdgeSuite) joining(call *joinableCall, video *Video) *Edge {
	edge, err := New(Options{CallID: "call-1", User: User{ID: "agent"}, APIKey: "key", UserToken: "token",
		Video: video,
		clientOptions: []rtc.Option{rtc.WithoutCoordinatorWS(),
			rtc.WithCoordinatorOptions(coordinator.ApiURL(call.server.URL))}})
	s.Require().NoError(err)
	s.Require().NoError(edge.Join(s.ctx))
	s.T().Cleanup(func() { _ = edge.Leave() })
	return edge
}

// move has the SFU send the edge away, as one that is being shut down does, and waits for the
// edge to join the next.
func (s *StreamEdgeSuite) move(call *joinableCall) {
	s.Require().Eventually(func() bool { return call.onSFU(false) }, connectionUp, 10*time.Millisecond)
	s.Require().NoError(call.send(&sfu_events.SfuEvent{EventPayload: &sfu_events.SfuEvent_GoAway{GoAway: &sfu_events.GoAway{}}}))
	s.Require().Eventually(func() bool { return call.onSFU(true) }, connectionUp, 10*time.Millisecond,
		"the edge never joined the second SFU")
}

// arrival is the next word of who comes and goes.
func (s *StreamEdgeSuite) arrival(edge *Edge) agent.Attendance {
	select {
	case attendance := <-edge.Attendance():
		return attendance
	case <-time.After(connectionUp):
		s.FailNow("nobody was reported")
		return agent.Attendance{}
	}
}

func (s *StreamEdgeSuite) TestATrackPublishedWhileTheEdgeJoinedIsForwarded() {
	// Bob publishes between the FastJoin and the websocket attaching to it, so no event says so.
	audio, video := sfu_models.TrackType_TRACK_TYPE_AUDIO, sfu_models.TrackType_TRACK_TYPE_VIDEO
	alice := &sfu_models.Participant{UserId: "alice", SessionId: "alice-1", PublishedTracks: []sfu_models.TrackType{audio}}
	call := s.newJoinableCall(&joinableCall{
		atJoin: []*sfu_models.Participant{alice, {UserId: "bob", SessionId: "bob-1"}},
		atAttach: []*sfu_models.Participant{alice,
			{UserId: "bob", SessionId: "bob-1", PublishedTracks: []sfu_models.TrackType{audio, video}}},
	})

	s.joinSeeing(call)

	s.Eventually(func() bool { return len(call.forwards("bob-1")) == 2 }, connectionUp, 10*time.Millisecond,
		"the SFU was never asked for what bob published")
	s.ElementsMatch([]sfu_models.TrackType{audio, video}, call.forwards("bob-1"))
	s.Equal([]sfu_models.TrackType{audio}, call.forwards("alice-1"), "who was there before is still forwarded")
}

func (s *StreamEdgeSuite) TestARefusedSubscriptionUpdateIsSentAgain() {
	camera := []sfu_models.TrackType{sfu_models.TrackType_TRACK_TYPE_VIDEO}
	there := []*sfu_models.Participant{{UserId: "alice", SessionId: "alice-1", PublishedTracks: camera}}
	call := s.newJoinableCall(&joinableCall{atJoin: there, atAttach: there, refusals: 1})

	s.joinSeeing(call)

	s.Eventually(func() bool { return len(call.forwards("alice-1")) == 1 }, connectionUp, 10*time.Millisecond,
		"nothing else changed in the call, so only a second try forwards the camera")
}

func (s *StreamEdgeSuite) TestACameraTurnedOnAfterTheCallMovedToAnotherSFUIsForwarded() {
	camera := sfu_models.TrackType_TRACK_TYPE_VIDEO
	there := []*sfu_models.Participant{{UserId: "alice", SessionId: "alice-1"}}
	call := s.newJoinableCall(&joinableCall{atJoin: there, atAttach: there, atMove: there})
	s.joinSeeing(call)
	s.move(call)

	s.Require().NoError(call.send(&sfu_events.SfuEvent{EventPayload: &sfu_events.SfuEvent_TrackPublished{
		TrackPublished: &sfu_events.TrackPublished{UserId: "alice", SessionId: "alice-1", Type: camera}}}))

	s.Eventually(func() bool { return slices.Contains(call.forwards("alice-1"), camera) }, connectionUp, 10*time.Millisecond,
		"the second SFU was never asked for the camera")
}

func (s *StreamEdgeSuite) TestWhoCameWhileTheCallMovedToAnotherSFUIsSeen() {
	// No event reaches the edge while it moves, so only the second SFU's call state names bob.
	camera := sfu_models.TrackType_TRACK_TYPE_VIDEO
	alice := &sfu_models.Participant{UserId: "alice", SessionId: "alice-1"}
	there := []*sfu_models.Participant{alice}
	call := s.newJoinableCall(&joinableCall{atJoin: there, atAttach: there, atMove: []*sfu_models.Participant{alice,
		{UserId: "bob", SessionId: "bob-1", PublishedTracks: []sfu_models.TrackType{camera}}}})
	edge := s.joinSeeing(call)
	s.Require().Equal("alice", s.arrival(edge).Participant.UserID)

	s.move(call)

	s.Equal("bob", s.arrival(edge).Participant.UserID, "alice was here before, so she does not arrive again")
	s.Eventually(func() bool { return slices.Contains(call.forwards("bob-1"), camera) }, connectionUp, 10*time.Millisecond,
		"the second SFU was never asked for bob's camera")
}

func (s *StreamEdgeSuite) TestWhoLeavesAfterTheCallMovedToAnotherSFUIsReported() {
	// An agent that sees no video needs this too, since it ends the call when it is alone.
	alice := &sfu_models.Participant{UserId: "alice", SessionId: "alice-1"}
	there := []*sfu_models.Participant{alice}
	call := s.newJoinableCall(&joinableCall{atJoin: there, atAttach: there, atMove: there})
	edge := s.joining(call, nil)
	s.Require().True(s.arrival(edge).Joined)
	s.move(call)

	s.Require().NoError(call.send(&sfu_events.SfuEvent{EventPayload: &sfu_events.SfuEvent_ParticipantLeft{
		ParticipantLeft: &sfu_events.ParticipantLeft{Participant: alice}}}))

	left := s.arrival(edge)
	s.Equal("alice", left.Participant.UserID)
	s.False(left.Joined)
}
