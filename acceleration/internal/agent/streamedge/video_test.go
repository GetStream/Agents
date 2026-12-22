package streamedge

import (
	"bytes"
	"encoding/hex"
	"image/jpeg"
	"io"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	rtc "github.com/GetStream/getstream-go-webrtc"
	sfu_events "github.com/GetStream/protocol/protobuf/video/sfu/event"
	sfu_models "github.com/GetStream/protocol/protobuf/video/sfu/models"
	"github.com/pion/interceptor"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"

	"github.com/GetStream/Vision-Agents/acceleration/internal/agent"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
)

// The key frames are 64x36 pictures encoded by cwebp -q 80, taken out of the WebP file: one
// dark on the left and light on the right, the other the other way round.
var (
	darkLeft  = mustHex("7003009d012a400024003e6d329447242322212aa800800d8969000051a0a3d90eb17e4000fef7e1d3f49c000000")
	lightLeft = mustHex("7003009d012a400024003e6d329447242322212aa800800d8969000051a0a3d90eb17e4000fef78d7ff243000000")
)

func mustHex(text string) []byte {
	data, err := hex.DecodeString(text)
	if err != nil {
		panic(err)
	}
	return data
}

// delta is a frame between key frames of size bytes.
func delta(size int) []byte {
	frame := make([]byte, size)
	frame[0] = 1
	return frame
}

// filmedTrack is a camera's packets, as the SFU forwards them, and the key frames asked of it.
type filmedTrack struct {
	packets chan *rtp.Packet
	seq     uint16
	stamp   uint32

	mu    sync.Mutex
	asked int
}

func newFilmedTrack() *filmedTrack { return &filmedTrack{packets: make(chan *rtp.Packet, 64)} }

func (t *filmedTrack) ReadRTP() (*rtp.Packet, interceptor.Attributes, error) {
	packet, ok := <-t.packets
	if !ok {
		return nil, nil, io.EOF
	}
	return packet, nil, nil
}

func (t *filmedTrack) askKeyFrame() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.asked++
}

func (t *filmedTrack) keyFramesAsked() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.asked
}

// sends sends a frame in packets of 16 bytes, leaving out the packet numbered lose, counted
// from 1, when it is 1 or more.
func (t *filmedTrack) sends(frame []byte, lose int) {
	t.stamp += 3000
	for index, start := 0, 0; start < len(frame); index, start = index+1, start+16 {
		end := min(start+16, len(frame))
		descriptor := byte(0)
		if start == 0 {
			descriptor = 0x10
		}
		t.seq++
		if index+1 == lose {
			continue
		}
		t.packets <- &rtp.Packet{
			Header:  rtp.Header{SequenceNumber: t.seq, Timestamp: t.stamp, Marker: end == len(frame)},
			Payload: append([]byte{descriptor}, frame[start:end]...),
		}
	}
}

// watching is an edge that sees video, with a frame every second and max frames a session.
func (s *StreamEdgeSuite) watching(max int) *Edge {
	edge, err := New(Options{CallID: "call-1", User: User{ID: "agent"}, APIKey: "key", APISecret: "secret",
		Video: &Video{Every: time.Second, MaxFrames: max}})
	s.Require().NoError(err)
	return edge
}

var filmed = stt.Participant{ID: "person-1", UserID: "person", Name: "Person"}

// watch has edge see track until the test ends.
func (s *StreamEdgeSuite) watch(t *testing.T, edge *Edge, track *filmedTrack, screen bool) {
	stop := make(chan struct{})
	go edge.see(track, track.askKeyFrame, filmed, screen, stop)
	t.Cleanup(func() {
		close(stop)
		close(track.packets)
	})
}

// seenFrames is every frame the edge has handed over so far.
func seenFrames(edge *Edge) []agent.InboundFrame {
	var seen []agent.InboundFrame
	for {
		select {
		case frame := <-edge.Video():
			seen = append(seen, frame)
		default:
			return seen
		}
	}
}

func (s *StreamEdgeSuite) TestAKeyFrameIsHandedOverAsAJPEGOfWhatTheCameraShows() {
	t := s.T()
	edge := s.watching(10)
	track := newFilmedTrack()
	s.watch(t, edge, track, false)

	track.sends(darkLeft, 0)

	var frame agent.InboundFrame
	select {
	case frame = <-edge.Video():
	case <-time.After(time.Second):
		s.FailNow("no frame was handed over")
	}
	s.Equal(filmed, frame.Participant)
	s.False(frame.ScreenShare)
	s.Equal("image/jpeg", frame.Image.MIME)
	s.True(frame.Image.Video)
	picture, err := jpeg.Decode(bytes.NewReader(frame.Image.Data))
	s.Require().NoError(err)
	s.Equal(64, picture.Bounds().Dx())
	s.Equal(36, picture.Bounds().Dy())
	left, _, _, _ := picture.At(8, 18).RGBA()
	right, _, _, _ := picture.At(56, 18).RGBA()
	s.Less(left>>8, uint32(80), "the left of the picture is dark")
	s.Greater(right>>8, uint32(180), "the right of the picture is light")
	s.Equal(1, track.keyFramesAsked(), "the first frame is due at once")
}

func (s *StreamEdgeSuite) TestAKeyFrameWithAPacketLostIsNotHandedOver() {
	synctest.Test(s.T(), func(t *testing.T) {
		edge := s.watching(10)
		track := newFilmedTrack()
		s.watch(t, edge, track, false)

		track.sends(darkLeft, 2)
		synctest.Wait()

		s.Empty(seenFrames(edge))
	})
}

func (s *StreamEdgeSuite) TestKeyFramesComeAtTheRateNotAsOftenAsTheyArrive() {
	synctest.Test(s.T(), func(t *testing.T) {
		edge := s.watching(100)
		track := newFilmedTrack()
		s.watch(t, edge, track, false)

		var seen []agent.InboundFrame
		for range 31 {
			track.sends(darkLeft, 0)
			synctest.Wait()
			seen = append(seen, seenFrames(edge)...)
			time.Sleep(100 * time.Millisecond)
		}

		s.Len(seen, 4, "a key frame every 100 ms for 3 s is four frames at one a second")
	})
}

func (s *StreamEdgeSuite) TestABigChangeIsHandedOverAtOnceButOnlyOnceAnInterval() {
	synctest.Test(s.T(), func(t *testing.T) {
		edge := s.watching(100)
		track := newFilmedTrack()
		s.watch(t, edge, track, false)
		at := func(picture []byte, wait time.Duration) []agent.InboundFrame {
			time.Sleep(wait)
			track.sends(picture, 0)
			synctest.Wait()
			return seenFrames(edge)
		}

		s.Len(at(darkLeft, 0), 1)
		s.Len(at(lightLeft, 300*time.Millisecond), 1, "a picture that changed a lot is not kept waiting")
		s.Empty(at(darkLeft, 300*time.Millisecond), "an interval has one frame for a change")
		s.Len(at(darkLeft, time.Second), 1, "the next frame comes in its time")
	})
}

func (s *StreamEdgeSuite) TestAPictureThatDidNotChangeWaitsForItsTime() {
	synctest.Test(s.T(), func(t *testing.T) {
		edge := s.watching(100)
		track := newFilmedTrack()
		s.watch(t, edge, track, false)

		track.sends(darkLeft, 0)
		synctest.Wait()
		s.Len(seenFrames(edge), 1)
		time.Sleep(300 * time.Millisecond)
		track.sends(darkLeft, 0)
		synctest.Wait()

		s.Empty(seenFrames(edge))
	})
}

func (s *StreamEdgeSuite) TestAJumpInFrameSizeAsksForAKeyFrameBeforeOneIsDue() {
	synctest.Test(s.T(), func(t *testing.T) {
		edge := s.watching(100)
		track := newFilmedTrack()
		s.watch(t, edge, track, false)
		track.sends(darkLeft, 0)
		synctest.Wait()
		s.Len(seenFrames(edge), 1)
		// Past the time a key frame asked for is waited for, so only the size can ask for one.
		for range 10 {
			time.Sleep(60 * time.Millisecond)
			track.sends(delta(100), 0)
		}
		synctest.Wait()
		s.Equal(1, track.keyFramesAsked(), "frames of their usual size ask for nothing before one is due")

		track.sends(delta(1000), 0)
		synctest.Wait()

		s.Equal(2, track.keyFramesAsked())
	})
}

func (s *StreamEdgeSuite) TestTheSessionsFramesAreCappedForEveryCameraAndScreenTogether() {
	synctest.Test(s.T(), func(t *testing.T) {
		edge := s.watching(3)
		camera, screen := newFilmedTrack(), newFilmedTrack()
		s.watch(t, edge, camera, false)
		s.watch(t, edge, screen, true)

		var seen []agent.InboundFrame
		for range 5 {
			camera.sends(darkLeft, 0)
			screen.sends(lightLeft, 0)
			synctest.Wait()
			seen = append(seen, seenFrames(edge)...)
			time.Sleep(time.Second)
		}

		s.Len(seen, 3)
		var screens int
		for _, frame := range seen {
			if frame.ScreenShare {
				screens++
			}
		}
		s.NotZero(screens, "the screen's frames count towards the cap")
		s.Less(screens, 3, "the camera's frames count towards the cap")
	})
}

func (s *StreamEdgeSuite) TestTheEdgeSubscribesToCamerasAndScreensWithTheAudio() {
	edge := s.watching(10)

	for _, kind := range []sfu_models.TrackType{sfu_models.TrackType_TRACK_TYPE_AUDIO, sfu_models.TrackType_TRACK_TYPE_VIDEO, sfu_models.TrackType_TRACK_TYPE_SCREEN_SHARE} {
		edge.trackPublished(&sfu_events.TrackPublished{UserId: person.UserId, SessionId: person.SessionId, Type: kind})
	}

	subscribed := map[sfu_models.TrackType]*sfu_models.VideoDimension{}
	for _, track := range edge.subscribed() {
		s.Equal(person.SessionId, track.SessionId)
		subscribed[track.TrackType] = track.Dimension
	}
	s.Len(subscribed, 3)
	s.Nil(subscribed[sfu_models.TrackType_TRACK_TYPE_AUDIO])
	s.Equal(videoDimension, subscribed[sfu_models.TrackType_TRACK_TYPE_VIDEO])
	s.GreaterOrEqual(int(subscribed[sfu_models.TrackType_TRACK_TYPE_SCREEN_SHARE].GetWidth()), maxFrameWidth,
		"a screen is asked for on a layer as wide as the frames handed over, so its text can be read")
}

func (s *StreamEdgeSuite) TestAnAudioTrackPublishedWhileTheEdgeJoinedStaysSubscribed() {
	// No TrackPublished reaches the edge for a track published while it joined, so the edge
	// learns of it only as the SFU forwards it; an update of its own that left the track out
	// would stop the SFU forwarding it.
	edge := s.watching(10)
	agentPC, sfuPC := s.loopbackPeer(), s.loopbackPeer()
	agentPC.OnTrack(func(remote *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		edge.listen(rtc.OnTrackReceived{Track: remote, TrackType: sfu_models.TrackType_TRACK_TYPE_AUDIO,
			ParticipantID: rtc.ParticipantID{UserID: rtc.UserID(person.UserId), SessionID: rtc.SessionID(person.SessionId)}})
	})
	_, err := agentPC.AddTransceiverFromKind(webrtc.RTPCodecTypeAudio, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionRecvonly})
	s.Require().NoError(err)
	caller, err := webrtc.NewTrackLocalStaticRTP(
		webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: opusSampleRate, Channels: 2},
		"caller-voice", "caller")
	s.Require().NoError(err)
	s.connect(agentPC, sfuPC, caller)
	s.T().Cleanup(func() { _ = agentPC.Close(); _ = sfuPC.Close(); _ = edge.Leave() })
	frame, err := silentOpusFrame()
	s.Require().NoError(err)

	s.Eventually(func() bool {
		_ = caller.WriteRTP(&rtp.Packet{Header: rtp.Header{Version: 2, PayloadType: 111}, Payload: frame})
		for _, track := range edge.subscribed() {
			if track.TrackType == sfu_models.TrackType_TRACK_TYPE_AUDIO && track.SessionId == person.SessionId {
				return true
			}
		}
		return false
	}, connectionUp, 20*time.Millisecond, "the audio the SFU forwards is named in the next update")
}

func (s *StreamEdgeSuite) TestTheTracksOfSomebodyWhoLeftAreNoLongerSubscribed() {
	edge := s.watching(10)
	edge.trackPublished(&sfu_events.TrackPublished{UserId: person.UserId, SessionId: person.SessionId, Type: sfu_models.TrackType_TRACK_TYPE_VIDEO, Participant: person})

	edge.report(person, false)

	s.Empty(edge.subscribed())
}

func (s *StreamEdgeSuite) TestAnUnpublishedScreenIsNoLongerSubscribed() {
	edge := s.watching(10)
	edge.trackPublished(&sfu_events.TrackPublished{UserId: person.UserId, SessionId: person.SessionId, Type: sfu_models.TrackType_TRACK_TYPE_SCREEN_SHARE})

	edge.mu.Lock()
	edge.publishedLocked(person.UserId, person.SessionId, sfu_models.TrackType_TRACK_TYPE_SCREEN_SHARE, false)
	edge.mu.Unlock()

	s.Empty(edge.subscribed())
}

func (s *StreamEdgeSuite) TestASessionWithAllItsFramesSubscribesOnlyToAudio() {
	edge := s.watching(1)
	for _, kind := range []sfu_models.TrackType{sfu_models.TrackType_TRACK_TYPE_AUDIO, sfu_models.TrackType_TRACK_TYPE_VIDEO} {
		edge.trackPublished(&sfu_events.TrackPublished{UserId: person.UserId, SessionId: person.SessionId, Type: kind})
	}

	edge.handOver(agent.InboundFrame{Participant: filmed})

	subscribed := edge.subscribed()
	s.Require().Len(subscribed, 1)
	s.Equal(sfu_models.TrackType_TRACK_TYPE_AUDIO, subscribed[0].TrackType)
}

func (s *StreamEdgeSuite) TestTheLastFrameHandedBackAsksForVideoAgain() {
	edge := s.watching(videoBuffer + 1)
	for range videoBuffer {
		edge.handOver(agent.InboundFrame{Participant: filmed})
	}
	s.Require().Empty(edge.subscriptions)

	// Nobody has read a frame, so there is no room for this one and it is not spent.
	edge.handOver(agent.InboundFrame{Participant: filmed})

	s.Len(edge.subscriptions, 1, "an update sent while the last frame was out had no video")
}

func (s *StreamEdgeSuite) TestAnEdgeThatSeesNoVideoSubscribesToNothing() {
	// Audio reaches an edge without a subscription, and an update of its own would take the
	// SFU's choice of audio away.
	edge := s.attending()

	edge.trackPublished(&sfu_events.TrackPublished{UserId: person.UserId, SessionId: person.SessionId, Type: sfu_models.TrackType_TRACK_TYPE_VIDEO})

	s.Empty(edge.subscribed())
}

func (s *StreamEdgeSuite) TestVideoWithoutARateOrACapIsRefused() {
	_, err := New(Options{CallID: "call-1", User: User{ID: "agent"}, APIKey: "key", APISecret: "secret",
		Video: &Video{Every: time.Second}})

	s.ErrorContains(err, "video")
}
