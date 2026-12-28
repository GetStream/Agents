package openailive

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/pion/interceptor"
	"github.com/pion/sdp/v3"
	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
	"github.com/thesyncim/gopus"

	"github.com/GetStream/Vision-Agents/acceleration/internal/audio"
	"github.com/GetStream/Vision-Agents/acceleration/internal/goroutine"
	"github.com/GetStream/Vision-Agents/acceleration/internal/keypool"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
)

// The live model sees only what comes on a WebRTC video track: over the socket it hears and
// nothing more. So a session that will send video is opened over WebRTC instead, where the
// caller's audio and the model's go as Opus on one track, the frames as H.264 on another, and
// the same JSON events on a data channel. https://developers.openai.com/api/docs/guides/voice-webrtc

// eventsLabel is the data channel OpenAI read and write the session's events on.
const eventsLabel = "oai-events"

// opusFrame is how much audio one Opus packet carries, the size WebRTC sends.
const opusFrame = 20 * time.Millisecond

// opusFrameSamples is one Opus frame of the caller at SampleRate, which is the rate it is coded at.
const opusFrameSamples = SampleRate * int(opusFrame) / int(time.Second)

// maxOpusPacket is the most one Opus frame can take (RFC 6716, 3.2.1), and maxOpusSamples the
// longest packet's audio at SampleRate, 120 ms.
const (
	maxOpusPacket  = 1275
	maxOpusSamples = SampleRate * 120 / 1000
)

// answerLimit bounds what is read of the reply to an offer, which is an SDP answer of a few kB.
const answerLimit = 1 << 20

// The codecs a session offers: Opus at the RTP clock it always has, and H.264 in the profile
// the encoder writes.
var (
	opusCodec = webrtc.RTPCodecParameters{
		RTPCodecCapability: webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48_000, Channels: 2, SDPFmtpLine: "minptime=10;useinbandfec=1"},
		PayloadType:        111,
	}
	h264Codec = webrtc.RTPCodecParameters{
		RTPCodecCapability: webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeH264, ClockRate: 90_000, SDPFmtpLine: "level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42e01f"},
		PayloadType:        102,
	}
)

// wire carries the session's JSON events: the Live socket, or a WebRTC session's data channel.
type wire interface {
	write(payload []byte) error
	read() ([]byte, error)
	close()
}

type socketWire struct{ conn *websocket.Conn }

func (w socketWire) write(payload []byte) error {
	return w.conn.WriteMessage(websocket.TextMessage, payload)
}

func (w socketWire) read() ([]byte, error) {
	_, raw, err := w.conn.ReadMessage()
	return raw, err
}

func (w socketWire) close() { _ = w.conn.Close() }

// peer is a session over WebRTC.
type peer struct {
	pc     *webrtc.PeerConnection
	events *webrtc.DataChannel
	audio  *webrtc.TrackLocalStaticSample
	video  *webrtc.TrackLocalStaticSample
	// sees is whether OpenAI's answer took the video track, which a model or an account without
	// video declines.
	sees bool

	messages chan []byte
	gone     chan struct{}
	goneOnce sync.Once
	goneErr  error

	audioMu sync.Mutex
	encoder *gopus.Encoder
	// pending is the caller's audio short of a whole Opus frame.
	pending []int16
	packet  []byte

	videoMu   sync.Mutex
	pictures  uint16
	lastFrame time.Time
}

// offer is what POST /v1/live/sessions takes, and answer what it returns.
type offer struct {
	Session   *sessionConfig  `json:"session"`
	Transport webrtcTransport `json:"transport"`
}

type answer struct {
	Transport webrtcTransport `json:"transport"`
	Error     *apiError       `json:"error"`
}

type webrtcTransport struct {
	Type string `json:"type"`
	SDP  string `json:"sdp"`
}

// dialWebRTC offers OpenAI audio, video and the event channel, and returns once the answer is
// applied. session.started comes on the event channel once it opens.
func (s *STS) dialWebRTC(ctx context.Context) (*peer, error) {
	engine := &webrtc.MediaEngine{}
	if err := engine.RegisterCodec(opusCodec, webrtc.RTPCodecTypeAudio); err != nil {
		return nil, stack.Wrap(fmt.Errorf("openailive: register opus: %w", err))
	}
	if err := engine.RegisterCodec(h264Codec, webrtc.RTPCodecTypeVideo); err != nil {
		return nil, stack.Wrap(fmt.Errorf("openailive: register h264: %w", err))
	}
	interceptors := &interceptor.Registry{}
	if err := webrtc.RegisterDefaultInterceptors(engine, interceptors); err != nil {
		return nil, stack.Wrap(fmt.Errorf("openailive: register interceptors: %w", err))
	}
	encoder, err := gopus.NewEncoder(gopus.EncoderConfig{SampleRate: SampleRate, Channels: 1, Application: gopus.ApplicationVoIP})
	if err != nil {
		return nil, stack.Wrap(fmt.Errorf("openailive: build opus encoder: %w", err))
	}
	pc, err := webrtc.NewAPI(webrtc.WithMediaEngine(engine), webrtc.WithInterceptorRegistry(interceptors)).
		NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		return nil, stack.Wrap(fmt.Errorf("openailive: open peer connection: %w", err))
	}
	p := &peer{
		pc:       pc,
		messages: make(chan []byte, 64),
		gone:     make(chan struct{}),
		encoder:  encoder,
		packet:   make([]byte, maxOpusPacket),
	}
	if err := s.negotiate(ctx, p); err != nil {
		p.close()
		return nil, err
	}
	return p, nil
}

// negotiate adds the tracks and the event channel, sends the offer and applies the answer.
func (s *STS) negotiate(ctx context.Context, p *peer) error {
	var err error
	var videoSender *webrtc.RTPSender
	if p.audio, err = webrtc.NewTrackLocalStaticSample(opusCodec.RTPCodecCapability, "audio", "openailive"); err != nil {
		return stack.Wrap(fmt.Errorf("openailive: make audio track: %w", err))
	}
	if p.video, err = webrtc.NewTrackLocalStaticSample(h264Codec.RTPCodecCapability, "video", "openailive"); err != nil {
		return stack.Wrap(fmt.Errorf("openailive: make video track: %w", err))
	}
	for _, track := range []*webrtc.TrackLocalStaticSample{p.audio, p.video} {
		direction := webrtc.RTPTransceiverDirectionSendrecv
		if track == p.video {
			direction = webrtc.RTPTransceiverDirectionSendonly
		}
		transceiver, err := p.pc.AddTransceiverFromTrack(track, webrtc.RTPTransceiverInit{Direction: direction})
		if err != nil {
			return stack.Wrap(fmt.Errorf("openailive: add %s track: %w", track.Kind(), err))
		}
		// The interceptors answer losses and send reports only while the sender's RTCP is read.
		sender := transceiver.Sender()
		if track == p.video {
			videoSender = sender
		}
		goroutine.Go(ctx, func() {
			buf := make([]byte, 1500)
			for {
				if _, _, err := sender.Read(buf); err != nil {
					return
				}
			}
		})
	}
	if p.events, err = p.pc.CreateDataChannel(eventsLabel, nil); err != nil {
		return stack.Wrap(fmt.Errorf("openailive: open event channel: %w", err))
	}
	p.events.OnMessage(func(message webrtc.DataChannelMessage) {
		select {
		case p.messages <- slices.Clone(message.Data):
		case <-p.gone:
		}
	})
	p.events.OnClose(func() { p.end(stack.Wrap(errors.New("openailive: the event channel closed"))) })
	p.pc.OnConnectionStateChange(func(state webrtc.PeerConnectionState) {
		if state == webrtc.PeerConnectionStateFailed {
			p.end(stack.Wrap(errors.New("openailive: the WebRTC connection failed")))
		}
	})
	p.pc.OnTrack(func(track *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		if track.Kind() == webrtc.RTPCodecTypeAudio {
			goroutine.Go(ctx, func() { s.listen(track) })
		}
	})

	local, err := p.pc.CreateOffer(nil)
	if err != nil {
		return stack.Wrap(fmt.Errorf("openailive: create offer: %w", err))
	}
	gathered := webrtc.GatheringCompletePromise(p.pc)
	if err := p.pc.SetLocalDescription(local); err != nil {
		return stack.Wrap(fmt.Errorf("openailive: set offer: %w", err))
	}
	// The offer goes once, so it carries every candidate this side has.
	timer := time.NewTimer(s.options.HandshakeTimeout)
	defer timer.Stop()
	select {
	case <-gathered:
	case <-timer.C:
		return stack.Wrap(fmt.Errorf("openailive: gather candidates: none within %s", s.options.HandshakeTimeout))
	case <-ctx.Done():
		return stack.Wrap(ctx.Err())
	}

	answered, err := s.offer(ctx, p.pc.LocalDescription().SDP)
	if err != nil {
		return err
	}
	// An answer can turn the video track down, for a model or an account without video, and the
	// track is stopped first since pion refuses an answer that leaves a live track no codec.
	p.sees = acceptsVideo(answered)
	if !p.sees {
		s.logger.Warn("the answer declined the video track, so the session hears and does not see")
		if err := p.pc.RemoveTrack(videoSender); err != nil {
			return stack.Wrap(fmt.Errorf("openailive: stop video track: %w", err))
		}
	}
	if err := p.pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: answered}); err != nil {
		return stack.Wrap(fmt.Errorf("openailive: set answer: %w", err))
	}
	return nil
}

// offer sends the SDP offer with the session's configuration and returns OpenAI's answer.
func (s *STS) offer(ctx context.Context, sdpOffer string) (string, error) {
	body, err := json.Marshal(offer{Session: s.session(), Transport: webrtcTransport{Type: "webrtc", SDP: sdpOffer}})
	if err != nil {
		return "", stack.Wrap(err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, offerURL(s.options.URL), bytes.NewReader(body))
	if err != nil {
		return "", stack.Wrap(fmt.Errorf("openailive: offer: %w", err))
	}
	request.Header.Set("Content-Type", "application/json")
	// The pool puts its key in place of this one, and sends a request with none as it is.
	request.Header.Set("Authorization", "Bearer "+s.options.APIKey)
	client := s.keys.WrapClient(&http.Client{Timeout: s.options.HandshakeTimeout}, keypool.Bearer)
	response, err := client.Do(request)
	if err != nil {
		return "", stack.Wrap(fmt.Errorf("openailive: offer: %w", err))
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, answerLimit))
	if err != nil {
		return "", stack.Wrap(fmt.Errorf("openailive: read answer: %w", err))
	}
	var reply answer
	decodeErr := json.Unmarshal(raw, &reply)
	if response.StatusCode/100 != 2 {
		if decodeErr == nil && reply.Error != nil {
			return "", stack.Wrap(fmt.Errorf("openailive: session rejected (http %d): %w", response.StatusCode, reply.Error))
		}
		return "", stack.Wrap(fmt.Errorf("openailive: session rejected (http %d): %s", response.StatusCode, strings.TrimSpace(string(raw[:min(len(raw), 512)]))))
	}
	if decodeErr != nil {
		return "", stack.Wrap(fmt.Errorf("openailive: decode answer: %w", decodeErr))
	}
	if reply.Transport.SDP == "" {
		return "", stack.Wrap(errors.New("openailive: the answer has no SDP"))
	}
	return reply.Transport.SDP, nil
}

// offerURL is where the Live API takes a WebRTC offer: the address its socket is served at,
// over HTTP.
func offerURL(socket string) string {
	if rest, ok := strings.CutPrefix(socket, "wss://"); ok {
		return "https://" + rest
	}
	return "http://" + strings.TrimPrefix(socket, "ws://")
}

// acceptsVideo reports whether an answer takes H.264 on its video section.
func acceptsVideo(answered string) bool {
	var parsed sdp.SessionDescription
	if err := parsed.UnmarshalString(answered); err != nil {
		return false
	}
	for _, section := range parsed.MediaDescriptions {
		if section.MediaName.Media != "video" || section.MediaName.Port.Value == 0 {
			continue
		}
		if _, inactive := section.Attribute(sdp.AttrKeyInactive); inactive {
			continue
		}
		if _, sending := section.Attribute(sdp.AttrKeySendOnly); sending {
			continue
		}
		for _, attribute := range section.Attributes {
			if attribute.Key == "rtpmap" && strings.Contains(strings.ToUpper(attribute.Value), "H264/") {
				return true
			}
		}
	}
	return false
}

// listen forwards the model's speech, which comes as Opus on the audio track, until the track
// ends with the connection.
func (s *STS) listen(track *webrtc.TrackRemote) {
	decoder, err := gopus.NewDecoder(gopus.DefaultDecoderConfig(SampleRate, 1))
	if err != nil {
		s.logger.Warn("could not decode the model's speech", "error", err)
		return
	}
	samples := make([]int16, maxOpusSamples)
	for {
		packet, _, err := track.ReadRTP()
		if err != nil {
			return
		}
		// Padding a sender probes the bandwidth with carries no media, and Opus decodes an empty
		// packet as a lost one, which would play concealment as the model's speech.
		if len(packet.Payload) == 0 {
			continue
		}
		n, err := decoder.DecodeInt16(packet.Payload, samples)
		if err != nil {
			s.logger.Debug("undecodable audio", "error", err)
			continue
		}
		if n > 0 {
			s.spoke(audio.PcmData{Samples: slices.Clone(samples[:n]), SampleRate: SampleRate, Channels: 1})
		}
	}
}

func (p *peer) write(payload []byte) error { return p.events.SendText(string(payload)) }

// read returns the next event, and the events already received before the reason the channel
// ended, so a session.closed sent just before it closed is still read.
func (p *peer) read() ([]byte, error) {
	select {
	case message := <-p.messages:
		return message, nil
	case <-p.gone:
		select {
		case message := <-p.messages:
			return message, nil
		default:
			return nil, p.goneErr
		}
	}
}

func (p *peer) close() {
	p.end(stack.Wrap(errors.New("openailive: session closed")))
	_ = p.pc.Close()
}

// end records why the event channel ended, the first time it does.
func (p *peer) end(err error) {
	p.goneOnce.Do(func() {
		p.goneErr = err
		close(p.gone)
	})
}

// writeAudio sends the caller's audio at SampleRate as whole Opus frames, keeping what is short
// of one for the next call.
func (p *peer) writeAudio(samples []int16) error {
	p.audioMu.Lock()
	defer p.audioMu.Unlock()
	p.pending = append(p.pending, samples...)
	sent := 0
	for len(p.pending)-sent >= opusFrameSamples {
		n, err := p.encoder.EncodeInt16(p.pending[sent:sent+opusFrameSamples], p.packet)
		if err != nil {
			return stack.Wrap(fmt.Errorf("openailive: encode audio: %w", err))
		}
		sent += opusFrameSamples
		if err := p.audio.WriteSample(media.Sample{Data: slices.Clone(p.packet[:n]), Duration: opusFrame}); err != nil {
			return stack.Wrap(fmt.Errorf("openailive: write audio: %w", err))
		}
	}
	p.pending = p.pending[:copy(p.pending, p.pending[sent:])]
	return nil
}

// writePicture sends a picture as one IDR frame. Its timestamp moves on by the time since the
// picture before, so the model's clock follows the call's at the rate frames come.
func (p *peer) writePicture(pic *picture) error {
	p.videoMu.Lock()
	defer p.videoMu.Unlock()
	now := time.Now()
	gap := time.Second
	if !p.lastFrame.IsZero() {
		gap = now.Sub(p.lastFrame)
	}
	p.lastFrame = now
	frame := pic.keyframe(p.pictures)
	p.pictures++
	if err := p.video.WriteSample(media.Sample{Data: frame, Duration: gap}); err != nil {
		return stack.Wrap(fmt.Errorf("openailive: write video: %w", err))
	}
	return nil
}
