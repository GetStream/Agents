package streamedge

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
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
)

// joinableCall is Stream's coordinator and SFU as far as a fast join needs them. The FastJoin
// answers with the people of atJoin. The websocket attaches after it, and is answered with the
// people of atAttach, as the SFU answers with who is in the call by then.
type joinableCall struct {
	server           *httptest.Server
	atJoin, atAttach []*sfu_models.Participant
	// refusals is how many subscription updates the SFU refuses before it takes one.
	refusals int

	mu sync.Mutex
	// forwarding is the tracks the SFU forwards, by session, as the last update it took says.
	forwarding map[string][]sfu_models.TrackType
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
		case r.URL.Path == "/ws":
			call.attach(w, r)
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

// attach answers the websocket's JoinRequest, and holds the websocket until the edge leaves.
func (c *joinableCall) attach(w http.ResponseWriter, r *http.Request) {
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
		answer, _ := proto.Marshal(&sfu_events.SfuEvent{EventPayload: &sfu_events.SfuEvent_JoinResponse{
			JoinResponse: &sfu_events.JoinResponse{CallState: &sfu_models.CallState{Participants: c.atAttach}}}})
		if conn.WriteMessage(websocket.BinaryMessage, answer) != nil {
			return
		}
	}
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
func (s *StreamEdgeSuite) joinSeeing(call *joinableCall) {
	edge, err := New(Options{CallID: "call-1", User: User{ID: "agent"}, APIKey: "key", UserToken: "token",
		Video: &Video{Every: time.Second, MaxFrames: 10},
		clientOptions: []rtc.Option{rtc.WithoutCoordinatorWS(),
			rtc.WithCoordinatorOptions(coordinator.ApiURL(call.server.URL))}})
	s.Require().NoError(err)
	s.Require().NoError(edge.Join(s.ctx))
	s.T().Cleanup(func() { _ = edge.Leave() })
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
