package streamedge

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"net"
	"sync"
	"sync/atomic"
	"time"

	rtc "github.com/GetStream/getstream-go-webrtc"
	"github.com/GetStream/getstream-go-webrtc/track"
	sfu_models "github.com/GetStream/protocol/protobuf/video/sfu/models"
	"github.com/pion/interceptor"
	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
	"github.com/prometheus/client_golang/prometheus"
)

// connectionUp bounds how long two connections on the loopback interface take to connect.
const connectionUp = 10 * time.Second

// loopbackPeer is a pion connection that gathers only loopback candidates, with pion's default
// interceptors, so it sends receiver reports on what it reads as the SFU does.
func (s *StreamEdgeSuite) loopbackPeer() *webrtc.PeerConnection {
	settings := webrtc.SettingEngine{}
	settings.SetIncludeLoopbackCandidate(true)
	settings.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeUDP4})
	settings.SetInterfaceFilter(func(name string) bool {
		found, err := net.InterfaceByName(name)
		return err == nil && found.Flags&net.FlagLoopback != 0
	})
	media := &webrtc.MediaEngine{}
	s.Require().NoError(media.RegisterDefaultCodecs())
	s.Require().NoError(media.RegisterCodec(webrtc.RTPCodecParameters{
		RTPCodecCapability: webrtc.RTPCodecCapability{
			MimeType:    "audio/red",
			ClockRate:   48000,
			Channels:    2,
			SDPFmtpLine: "111/111",
		},
		PayloadType: 63,
	}, webrtc.RTPCodecTypeAudio))
	registry := &interceptor.Registry{}
	s.Require().NoError(webrtc.RegisterDefaultInterceptors(media, registry))
	api := webrtc.NewAPI(webrtc.WithSettingEngine(settings), webrtc.WithMediaEngine(media),
		webrtc.WithInterceptorRegistry(registry))
	pc, err := api.NewPeerConnection(webrtc.Configuration{})
	s.Require().NoError(err)
	s.T().Cleanup(func() { _ = pc.Close() })
	return pc
}

// connect negotiates offerer with answerer and waits for both to be connected. sending is the
// track the answerer sends back, added once it has seen the offer so it rides the same
// transceiver.
func (s *StreamEdgeSuite) connect(offerer, answerer *webrtc.PeerConnection, sending webrtc.TrackLocal) {
	offer, err := offerer.CreateOffer(nil)
	s.Require().NoError(err)
	gathered := webrtc.GatheringCompletePromise(offerer)
	s.Require().NoError(offerer.SetLocalDescription(offer))
	<-gathered
	s.Require().NoError(answerer.SetRemoteDescription(*offerer.LocalDescription()))
	_, err = answerer.AddTrack(sending)
	s.Require().NoError(err)
	answer, err := answerer.CreateAnswer(nil)
	s.Require().NoError(err)
	gathered = webrtc.GatheringCompletePromise(answerer)
	s.Require().NoError(answerer.SetLocalDescription(answer))
	<-gathered
	s.Require().NoError(offerer.SetRemoteDescription(*answerer.LocalDescription()))
	s.Eventually(func() bool {
		return offerer.ConnectionState() == webrtc.PeerConnectionStateConnected &&
			answerer.ConnectionState() == webrtc.PeerConnectionStateConnected
	}, connectionUp, 10*time.Millisecond, "the two connections came up")
}

func (s *StreamEdgeSuite) TestACallsMediaQualityIsObservedOnceWhenTheAgentLeaves() {
	// Catches the edge's own wiring: the participant's packets not counted on the way to the
	// decoder, the SFU's receiver reports on the agent's track not read, or the session not
	// observed when the agent leaves. The connections stand in for the agent's and the SFU's.
	edge, err := New(Options{CallID: "call-1", User: User{ID: "agent"}, APIKey: "key", UserToken: "token"})
	s.Require().NoError(err)
	agentPC, sfuPC := s.loopbackPeer(), s.loopbackPeer()

	voice, err := edge.voiceTrack(&sfu_models.TrackInfo{TrackId: "agent-voice",
		TrackType: sfu_models.TrackType_TRACK_TYPE_AUDIO})
	s.Require().NoError(err)
	_, err = agentPC.AddTrack(voice)
	s.Require().NoError(err)
	agentPC.OnTrack(func(remote *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		edge.listen(rtc.OnTrackReceived{Track: remote, TrackType: sfu_models.TrackType_TRACK_TYPE_AUDIO,
			ParticipantID: rtc.ParticipantID{UserID: "caller", SessionID: "caller-session"}})
	})
	// Read, as the SFU reads, since pion reports only on the packets read.
	sfuPC.OnTrack(func(remote *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		for {
			if _, _, err := remote.ReadRTP(); err != nil {
				return
			}
		}
	})
	caller, err := webrtc.NewTrackLocalStaticRTP(
		webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: opusSampleRate, Channels: 2},
		"caller-voice", "caller")
	s.Require().NoError(err)
	s.connect(agentPC, sfuPC, caller)

	// Heard as the agent hears, while the packets come: the decoder reads a packet only once
	// the buffer before it is taken.
	var heard atomic.Int64
	go func() {
		for range edge.Audio() {
			heard.Add(1)
		}
	}()
	s.Require().NoError(edge.PublishAudio(speech(16_000, 4_000)))
	frame, err := silentOpusFrame()
	s.Require().NoError(err)
	// A hundred packets 20 ms apart, the SFU never forwarding 40 to 49.
	ticker := time.NewTicker(opusFrameDuration)
	defer ticker.Stop()
	for seq := range uint16(100) {
		<-ticker.C
		if seq >= 40 && seq < 50 {
			continue
		}
		s.Require().NoError(caller.WriteRTP(&rtp.Packet{Header: rtp.Header{Version: 2,
			SequenceNumber: seq, Timestamp: uint32(seq) * 960}, Payload: frame}))
	}
	s.Eventually(func() bool { return heard.Load() == 100 }, connectionUp, 10*time.Millisecond,
		"the agent heard every buffer the decoder made")
	s.Eventually(func() bool { return edge.quality.summary(nil).outboundLoss != nil }, connectionUp,
		50*time.Millisecond, "the SFU side reported twice on the agent's audio")

	before := mediaSeries()
	s.Require().NoError(edge.Leave())
	s.Require().NoError(edge.Leave())
	after := mediaSeries()

	inboundLoss := "router_agent_media_packet_loss_ratio/inbound"
	s.Equal(before[inboundLoss].count+1, after[inboundLoss].count, "one session, observed once")
	s.InDelta(0.1, after[inboundLoss].sum-before[inboundLoss].sum, 1e-9, "ten of a hundred never came")
	inboundJitter := "router_agent_media_jitter_seconds/inbound"
	s.Less(after[inboundJitter].sum-before[inboundJitter].sum, 0.02,
		"packets sent at 20 ms steps and read as they came are not 40 ms of jitter, as with the Opus clock taken as 16 kHz")
	concealed := "router_agent_media_concealed_ratio/"
	s.InDelta(0.1, after[concealed].sum-before[concealed].sum, 1e-9, "ten of a hundred buffers were made up")
	for _, series := range []string{"router_agent_media_jitter_seconds/inbound",
		"router_agent_media_packet_loss_ratio/outbound", "router_agent_media_jitter_seconds/outbound"} {
		s.Equal(before[series].count+1, after[series].count, series)
	}
	outboundLoss := "router_agent_media_packet_loss_ratio/outbound"
	s.InDelta(0, after[outboundLoss].sum-before[outboundLoss].sum, 1e-9, "the loopback loses nothing")

	rtt := iceRoundTrip(agentPC)
	s.Require().NotNil(rtt, "the connection's checks came back")
	s.Greater(*rtt, 0.0)
	s.Less(*rtt, 0.1, "a loopback round trip is well under 100 ms")

	// The track ends with the connection, and its counts fold into the session's.
	s.Require().NoError(agentPC.Close())
	s.Eventually(func() bool {
		edge.quality.mu.Lock()
		defer edge.quality.mu.Unlock()
		return len(edge.quality.live) == 0
	}, connectionUp, 10*time.Millisecond, "a track that ended is no longer held")
}

func (s *StreamEdgeSuite) connectVoiceEdge(callID string, onTrack func(*webrtc.TrackRemote, *webrtc.RTPReceiver)) (*Edge, *webrtc.PeerConnection, *track.Local) {
	s.T().Helper()
	edge, err := New(Options{CallID: callID, User: User{ID: "agent"}, APIKey: "key", UserToken: "token"})
	s.Require().NoError(err)
	s.T().Cleanup(func() { _ = edge.Leave() })

	agentPC, sfuPC := s.loopbackPeer(), s.loopbackPeer()
	voice, err := edge.voiceTrack(&sfu_models.TrackInfo{TrackId: "agent-voice", TrackType: sfu_models.TrackType_TRACK_TYPE_AUDIO})
	s.Require().NoError(err)
	_, err = agentPC.AddTrack(voice)
	s.Require().NoError(err)
	sfuPC.OnTrack(onTrack)

	caller, err := webrtc.NewTrackLocalStaticRTP(
		webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: opusSampleRate, Channels: 2},
		"caller-voice", "caller")
	s.Require().NoError(err)
	s.connect(agentPC, sfuPC, caller)

	edge.mu.Lock()
	edge.publishedVoice, edge.rtcpOut = voice, agentPC
	edge.mu.Unlock()
	return edge, agentPC, voice
}

func (s *StreamEdgeSuite) TestDropSpeechPublishesScopedCancel() {
	wire, err := (&rtcp.ApplicationDefined{
		SubType: agentCancelSubtype, SSRC: 0x12345678, Name: agentCancelName,
		Data: binary.BigEndian.AppendUint32(nil, 1),
	}).Marshal()
	s.Require().NoError(err)
	s.Equal("80cc0003123456785141433100000001", hex.EncodeToString(wire))

	// Unbound edge still drops local speech cleanly.
	unbound, err := New(Options{CallID: "unbound", User: User{ID: "agent"}, APIKey: "key", UserToken: "token"})
	s.Require().NoError(err)
	s.T().Cleanup(func() { _ = unbound.Leave() })
	s.Require().NoError(unbound.PublishAudio(speech(opusSampleRate, 100)))
	unbound.DropSpeech()
	s.False(unbound.SpeechPending())

	apps := make(chan *rtcp.ApplicationDefined, 8)
	var audioPackets atomic.Int64
	edge, agentPC, voice := s.connectVoiceEdge("call-cancel", func(remote *webrtc.TrackRemote, receiver *webrtc.RTPReceiver) {
		go func() {
			for {
				pkts, _, err := receiver.ReadRTCP()
				if err != nil {
					return
				}
				for _, pkt := range pkts {
					if app, ok := pkt.(*rtcp.ApplicationDefined); ok {
						apps <- app
					}
				}
			}
		}()
		for {
			if _, _, err := remote.ReadRTP(); err != nil {
				return
			}
			audioPackets.Add(1)
		}
	})

	s.Require().NoError(edge.PublishAudio(speech(opusSampleRate, 300)))
	s.Require().Eventually(func() bool { return audioPackets.Load() > 0 && voice.SSRC() != 0 }, connectionUp, 10*time.Millisecond)

	// PauseSpeech/ResumeSpeech must not emit any APP cancel packet.
	edge.PauseSpeech()
	edge.ResumeSpeech()
	select {
	case unexpected := <-apps:
		s.FailNow("PauseSpeech/ResumeSpeech emitted RTCP APP", "%+v", unexpected)
	case <-time.After(50 * time.Millisecond):
	}

	wantSSRC := uint32(voice.SSRC())
	expectCancel := func(wantSerial uint32) {
		select {
		case app := <-apps:
			s.EqualValues(agentCancelSubtype, app.SubType)
			s.Equal(wantSSRC, app.SSRC)
			s.Equal(agentCancelName, app.Name)
			s.Equal(binary.BigEndian.AppendUint32(nil, wantSerial), app.Data)
		case <-time.After(connectionUp):
			s.FailNow("missing RTCP APP cancel", "serial %d", wantSerial)
		}
	}

	edge.DropSpeech()
	s.False(edge.SpeechPending())
	expectCancel(1)

	beforeSecond := audioPackets.Load()
	s.Require().NoError(edge.PublishAudio(speech(opusSampleRate, 300)))
	s.Require().Eventually(func() bool { return audioPackets.Load() > beforeSecond }, connectionUp, 10*time.Millisecond)
	edge.DropSpeech()
	expectCancel(2)

	// Closing the publisher PC must not affect local queue drop.
	s.Require().NoError(agentPC.Close())
	s.Require().NoError(edge.PublishAudio(speech(opusSampleRate, 100)))
	edge.DropSpeech()
	s.False(edge.SpeechPending())
}

type blockingRTCPWriter struct {
	started, release chan struct{}
	once             sync.Once
	mu               sync.Mutex
	serials          []uint32
	fail             error
}

func (w *blockingRTCPWriter) WriteRTCP(pkts []rtcp.Packet) error {
	w.once.Do(func() { close(w.started); <-w.release })
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, p := range pkts {
		if app, ok := p.(*rtcp.ApplicationDefined); ok && len(app.Data) == 4 {
			w.serials = append(w.serials, binary.BigEndian.Uint32(app.Data))
		}
	}
	return w.fail
}

func speechCancelFailureCount() float64 {
	families, _ := prometheus.DefaultGatherer.Gather()
	for _, f := range families {
		if f.GetName() == "router_agent_speech_cancel_write_failures_total" {
			return f.GetMetric()[0].GetCounter().GetValue()
		}
	}
	return 0
}

func (s *StreamEdgeSuite) TestDropSpeechCoalescesNonBlockingAndSkipsZeroSerial() {
	edge, _, voice := s.connectVoiceEdge("call-coalesce", func(remote *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		for {
			if _, _, err := remote.ReadRTP(); err != nil {
				return
			}
		}
	})
	s.Require().Eventually(func() bool { return voice.SSRC() != 0 }, connectionUp, 10*time.Millisecond)

	writer := &blockingRTCPWriter{started: make(chan struct{}), release: make(chan struct{}), fail: errors.New("stalled")}
	edge.mu.Lock()
	edge.rtcpOut, edge.cancelSerial = writer, ^uint32(0)-1
	edge.mu.Unlock()

	beforeFailures := speechCancelFailureCount()
	edge.DropSpeech() // 0xFFFFFFFF (blocks in WriteRTCP)
	select {
	case <-writer.started:
	case <-time.After(2 * time.Second):
		s.FailNow("cancel sender did not start first write")
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		edge.DropSpeech() // wraps 0xFFFFFFFF -> 0 -> skipped to 1
		edge.DropSpeech() // 2
		edge.DropSpeech() // 3 (coalesced)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		s.FailNow("DropSpeech blocked while RTCP write was stalled")
	}

	close(writer.release)
	s.Require().Eventually(func() bool {
		writer.mu.Lock()
		defer writer.mu.Unlock()
		return len(writer.serials) == 2
	}, 2*time.Second, 5*time.Millisecond)

	writer.mu.Lock()
	s.Equal([]uint32{^uint32(0), 3}, writer.serials)
	writer.mu.Unlock()
	s.GreaterOrEqual(speechCancelFailureCount()-beforeFailures, 2.0)
}

func (s *StreamEdgeSuite) TestLeaveDropsTheCoalescedCancelAndWaitsForTheWriter() {
	edge, _, voice := s.connectVoiceEdge("call-cancel-leave", func(*webrtc.TrackRemote, *webrtc.RTPReceiver) {})
	s.Require().Eventually(func() bool { return voice.SSRC() != 0 }, connectionUp, 10*time.Millisecond)
	writer := &blockingRTCPWriter{started: make(chan struct{}), release: make(chan struct{})}
	edge.mu.Lock()
	edge.rtcpOut = writer
	edge.mu.Unlock()
	edge.DropSpeech()
	select {
	case <-writer.started:
	case <-time.After(connectionUp):
		close(writer.release)
		s.FailNow("cancel writer never started")
	}
	edge.DropSpeech()
	done := make(chan error, 1)
	go func() { done <- edge.Leave() }()
	select {
	case <-edge.leftDone:
	case <-time.After(connectionUp):
		close(writer.release)
		s.FailNow("leave never started")
	}
	edge.DropSpeech()
	close(writer.release)
	select {
	case err := <-done:
		s.NoError(err)
	case <-time.After(connectionUp):
		s.FailNow("leave did not release the writer")
	}
	writer.mu.Lock()
	defer writer.mu.Unlock()
	s.Equal([]uint32{1}, writer.serials)
}
