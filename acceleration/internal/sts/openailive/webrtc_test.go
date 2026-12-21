package openailive

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pion/interceptor"
	"github.com/pion/rtp/codecs"
	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
	"github.com/stretchr/testify/suite"
	"github.com/thesyncim/gopus"

	"github.com/GetStream/Vision-Agents/acceleration/internal/audio"
	"github.com/GetStream/Vision-Agents/acceleration/internal/llm"
	"github.com/GetStream/Vision-Agents/acceleration/internal/sts"
)

// OpenAILiveWebRTCSuite opens sessions over loopback WebRTC against a Live API answered by
// pion, which decodes what the provider sends on each track and speaks back on the audio one.
type OpenAILiveWebRTCSuite struct {
	suite.Suite
}

func TestOpenAILiveWebRTCSuite(t *testing.T) {
	suite.Run(t, new(OpenAILiveWebRTCSuite))
}

// offered is one POST /v1/live/sessions as the fake read it.
type offered struct {
	auth    string
	session map[string]any
	sdp     string
}

// fakeWebRTCLive answers one WebRTC offer the way the Live API does: it sends session.started
// once the event channel opens, keeps the events it receives, the pictures on the video track
// and the audio on the audio track, and speaks when told to.
type fakeWebRTCLive struct {
	t            *testing.T
	server       *httptest.Server
	declineVideo bool
	refuse       string

	offers   chan offered
	events   chan map[string]any
	channels chan *webrtc.DataChannel
	pictures chan []byte
	heard    chan []int16
	voice    *webrtc.TrackLocalStaticSample

	mu  sync.Mutex
	pcs []*webrtc.PeerConnection
}

func newFakeWebRTCLive(t *testing.T, declineVideo bool, refuse string) *fakeWebRTCLive {
	voice, err := webrtc.NewTrackLocalStaticSample(opusCodec.RTPCodecCapability, "voice", "model")
	if err != nil {
		t.Fatal(err)
	}
	fake := &fakeWebRTCLive{
		t:            t,
		declineVideo: declineVideo,
		refuse:       refuse,
		offers:       make(chan offered, 1),
		events:       make(chan map[string]any, 256),
		channels:     make(chan *webrtc.DataChannel, 1),
		pictures:     make(chan []byte, 8),
		heard:        make(chan []int16, 1024),
		voice:        voice,
	}
	fake.server = httptest.NewServer(http.HandlerFunc(fake.answer))
	t.Cleanup(fake.close)
	return fake
}

func (f *fakeWebRTCLive) endpoint() string {
	return "ws://" + strings.TrimPrefix(f.server.URL, "http://") + "/v1/live/sessions"
}

func (f *fakeWebRTCLive) close() {
	f.server.Close()
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, pc := range f.pcs {
		_ = pc.Close()
	}
}

func (f *fakeWebRTCLive) answer(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || r.URL.Path != "/v1/live/sessions" {
		http.NotFound(w, r)
		return
	}
	var request struct {
		Session   map[string]any  `json:"session"`
		Transport webrtcTransport `json:"transport"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.Transport.Type != "webrtc" {
		http.Error(w, "bad offer", http.StatusBadRequest)
		return
	}
	f.offers <- offered{auth: r.Header.Get("Authorization"), session: request.Session, sdp: request.Transport.SDP}
	if f.refuse != "" {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, f.refuse)
		return
	}

	engine := &webrtc.MediaEngine{}
	if err := engine.RegisterCodec(opusCodec, webrtc.RTPCodecTypeAudio); err != nil {
		f.t.Error(err)
		return
	}
	if !f.declineVideo {
		if err := engine.RegisterCodec(h264Codec, webrtc.RTPCodecTypeVideo); err != nil {
			f.t.Error(err)
			return
		}
	}
	interceptors := &interceptor.Registry{}
	if err := webrtc.RegisterDefaultInterceptors(engine, interceptors); err != nil {
		f.t.Error(err)
		return
	}
	pc, err := webrtc.NewAPI(webrtc.WithMediaEngine(engine), webrtc.WithInterceptorRegistry(interceptors)).NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		f.t.Error(err)
		return
	}
	f.mu.Lock()
	f.pcs = append(f.pcs, pc)
	f.mu.Unlock()

	pc.OnDataChannel(func(channel *webrtc.DataChannel) {
		if channel.Label() != eventsLabel {
			return
		}
		channel.OnOpen(func() {
			_ = channel.SendText(`{"type":"session.started","session":{"id":"live_123","model":"gpt-live-1.2"}}`)
			f.channels <- channel
		})
		channel.OnMessage(func(message webrtc.DataChannelMessage) {
			var event map[string]any
			if json.Unmarshal(message.Data, &event) == nil {
				f.events <- event
			}
		})
	})
	pc.OnTrack(func(track *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		if track.Kind() == webrtc.RTPCodecTypeVideo {
			go f.watch(track)
			return
		}
		go f.listen(track)
	})

	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: request.Transport.SDP}); err != nil {
		f.t.Error(err)
		return
	}
	if _, err := pc.AddTrack(f.voice); err != nil {
		f.t.Error(err)
		return
	}
	local, err := pc.CreateAnswer(nil)
	if err != nil {
		f.t.Error(err)
		return
	}
	gathered := webrtc.GatheringCompletePromise(pc)
	if err := pc.SetLocalDescription(local); err != nil {
		f.t.Error(err)
		return
	}
	<-gathered
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"session":   map[string]any{"id": "live_123"},
		"transport": map[string]any{"type": "webrtc", "sdp": pc.LocalDescription().SDP},
	})
}

// watch reassembles each picture on the video track from its RTP packets.
func (f *fakeWebRTCLive) watch(track *webrtc.TrackRemote) {
	var depacketizer codecs.H264Packet
	var picture []byte
	for {
		packet, _, err := track.ReadRTP()
		if err != nil {
			return
		}
		unit, err := depacketizer.Unmarshal(packet.Payload)
		if err != nil {
			continue
		}
		picture = append(picture, unit...)
		if packet.Marker {
			f.pictures <- picture
			picture = nil
		}
	}
}

// listen decodes the caller's audio as OpenAI would hear it.
func (f *fakeWebRTCLive) listen(track *webrtc.TrackRemote) {
	decoder, err := gopus.NewDecoder(gopus.DefaultDecoderConfig(SampleRate, 1))
	if err != nil {
		return
	}
	samples := make([]int16, maxOpusSamples)
	for {
		packet, _, err := track.ReadRTP()
		if err != nil {
			return
		}
		if n, err := decoder.DecodeInt16(packet.Payload, samples); err == nil && n > 0 {
			select {
			case f.heard <- append([]int16(nil), samples[:n]...):
			default:
			}
		}
	}
}

// speak sends a 440 Hz tone at full scale as the model's voice, in 20 ms Opus packets.
func (f *fakeWebRTCLive) speak(d time.Duration) error {
	encoder, err := gopus.NewEncoder(gopus.EncoderConfig{SampleRate: SampleRate, Channels: 1, Application: gopus.ApplicationVoIP})
	if err != nil {
		return err
	}
	packet := make([]byte, maxOpusPacket)
	for frame := range int(d / opusFrame) {
		pcm := tone(opusFrameSamples, frame*opusFrameSamples)
		n, err := encoder.EncodeInt16(pcm, packet)
		if err != nil {
			return err
		}
		if err := f.voice.WriteSample(media.Sample{Data: append([]byte(nil), packet[:n]...), Duration: opusFrame}); err != nil {
			return err
		}
		time.Sleep(opusFrame)
	}
	return nil
}

func tone(samples, offset int) []int16 {
	pcm := make([]int16, samples)
	for i := range pcm {
		pcm[i] = int16(12000 * math.Sin(2*math.Pi*440*float64(offset+i)/SampleRate))
	}
	return pcm
}

// connect starts a provider that sends video against the fake.
func (s *OpenAILiveWebRTCSuite) connect(fake *fakeWebRTCLive, settings Options) (*STS, *webrtc.DataChannel) {
	settings.URL = fake.endpoint()
	settings.APIKey = "test-key"
	settings.Video = true
	settings.HandshakeTimeout = 10 * time.Second
	provider, err := New(settings)
	s.Require().NoError(err)
	s.T().Cleanup(func() { _ = provider.Close() })

	ctx, cancel := context.WithTimeout(s.T().Context(), 10*time.Second)
	defer cancel()
	s.Require().NoError(provider.Start(ctx))
	select {
	case channel := <-fake.channels:
		return provider, channel
	case <-time.After(10 * time.Second):
		s.FailNow("the event channel never opened")
		return nil, nil
	}
}

// nextEvent is the next event the provider sent on the event channel.
func (s *OpenAILiveWebRTCSuite) nextEvent(fake *fakeWebRTCLive) map[string]any {
	select {
	case event := <-fake.events:
		return event
	case <-time.After(5 * time.Second):
		s.FailNow("no event came on the event channel")
		return nil
	}
}

func (s *OpenAILiveWebRTCSuite) nextPicture(fake *fakeWebRTCLive) decodedPicture {
	select {
	case stream := <-fake.pictures:
		decoded, err := decodeIPCM(stream)
		s.Require().NoError(err)
		return decoded
	case <-time.After(5 * time.Second):
		s.FailNow("no picture came on the video track")
		return decodedPicture{}
	}
}

// awaitEvent reads the provider's events until one matches.
func (s *OpenAILiveWebRTCSuite) awaitEvent(provider *STS, matches func(sts.Event) bool) {
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case event := <-provider.Events():
			if matches(event) {
				return
			}
		case <-timer.C:
			s.FailNow("the event never came")
		}
	}
}

func squares() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 64, 48))
	for y := range 48 {
		for x := range 64 {
			if x < 32 {
				img.Set(x, y, image.White)
			} else {
				img.Set(x, y, image.Black)
			}
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		panic(err)
	}
	return out.Bytes()
}

func (s *OpenAILiveWebRTCSuite) TestTheOfferCarriesTheSessionAndLeavesTheAudioFormatToSDP() {
	fake := newFakeWebRTCLive(s.T(), false, "")
	_, _ = s.connect(fake, Options{Voice: "quartz", Instructions: "Be brief."})

	offer := <-fake.offers
	s.Equal("Bearer test-key", offer.auth)
	s.Equal("gpt-live-1.2", offer.session["model"])
	s.Equal("Be brief.", offer.session["instructions"])
	s.Equal(map[string]any{"output": map[string]any{"voice": "quartz"}}, offer.session["audio"], "WebRTC negotiates the format, so none is named")
	s.Equal("responses", offer.session["delegation"].(map[string]any)["type"])
	s.Contains(offer.sdp, "m=audio")
	s.Contains(offer.sdp, "opus/48000/2")
	s.Contains(offer.sdp, "m=video")
	s.Contains(offer.sdp, "H264/90000")
	s.Contains(offer.sdp, "profile-level-id=42e01f")
	s.Contains(offer.sdp, "m=application", "the events go on a data channel")
}

// A frame reaches OpenAI as a picture on the video track that decodes to what the caller
// showed, and from then on the session's seconds are billed with video.
func (s *OpenAILiveWebRTCSuite) TestAFrameReachesTheModelOnTheVideoTrackAndBillsVideo() {
	fake := newFakeWebRTCLive(s.T(), false, "")
	provider, channel := s.connect(fake, Options{})

	s.Require().NoError(channel.SendText(`{"type":"session.usage.updated","usage":{"seconds":2.0}}`))
	var before sts.SessionUsage
	s.awaitEvent(provider, func(event sts.Event) bool {
		typed, ok := event.(sts.SessionUsage)
		before = typed
		return ok
	})
	s.False(before.Video, "no frame has gone up yet")

	s.Require().NoError(provider.SendFrame(llm.ImagePart{MIME: "image/png", Data: squares()}))
	first := s.nextPicture(fake)
	s.Equal(64, first.width)
	s.Equal(48, first.height)
	s.Equal(byte(235), first.y[10*64+5], "white on the left")
	s.Equal(byte(16), first.y[10*64+50], "black on the right")

	s.Require().NoError(provider.SendFrame(llm.ImagePart{MIME: "image/png", Data: squares()}))
	second := s.nextPicture(fake)
	s.NotEqual(first.idrPicID, second.idrPicID, "two IDR pictures in a row must differ in idr_pic_id")

	s.Require().NoError(channel.SendText(`{"type":"session.usage.updated","usage":{"seconds":4.0}}`))
	var after sts.SessionUsage
	s.awaitEvent(provider, func(event sts.Event) bool {
		typed, ok := event.(sts.SessionUsage)
		after = typed
		return ok
	})
	s.True(after.Video, "the seconds after a frame are video seconds")
}

func (s *OpenAILiveWebRTCSuite) TestTheCallersAudioGoesUpAsOpusAndTheModelsComesBack() {
	fake := newFakeWebRTCLive(s.T(), false, "")
	provider, _ := s.connect(fake, Options{})

	// A second of the caller at 16 kHz, in the 20 ms chunks a call carries.
	for frame := range 50 {
		pcm := make([]int16, 320)
		for i := range pcm {
			pcm[i] = int16(12000 * math.Sin(2*math.Pi*440*float64(frame*320+i)/sts.InputSampleRate))
		}
		s.Require().NoError(provider.ProcessAudio(sts.PcmData{Samples: pcm, SampleRate: sts.InputSampleRate, Channels: 1}, sts.Participant{ID: "alice"}))
		time.Sleep(opusFrame)
	}
	var loud bool
	deadline := time.After(5 * time.Second)
	for !loud {
		select {
		case samples := <-fake.heard:
			loud = audio.Audible(samples)
		case <-deadline:
			s.FailNow("OpenAI never heard the caller")
		}
	}

	s.Require().NoError(fake.speak(time.Second))
	var chunk sts.AudioChunk
	s.awaitEvent(provider, func(event sts.Event) bool {
		typed, ok := event.(sts.AudioChunk)
		chunk = typed
		return ok && audio.Audible(typed.Audio.Samples)
	})
	s.Equal(SampleRate, chunk.Audio.SampleRate, "the model's speech comes out at the session rate")
}

func (s *OpenAILiveWebRTCSuite) TestATypedTurnGoesOnTheEventChannel() {
	fake := newFakeWebRTCLive(s.T(), false, "")
	provider, _ := s.connect(fake, Options{})

	s.Require().NoError(provider.SendText("What do you see?", sts.Participant{ID: "alice"}))
	event := s.nextEvent(fake)
	s.Equal("response.item.create", event["type"])
}

// OpenAI can answer without taking the video track. The session then hears and does not see,
// and a frame is refused rather than billed as video nobody saw.
func (s *OpenAILiveWebRTCSuite) TestAnAnswerWithoutVideoRefusesFrames() {
	fake := newFakeWebRTCLive(s.T(), true, "")
	provider, _ := s.connect(fake, Options{})

	s.ErrorIs(provider.SendFrame(llm.ImagePart{MIME: "image/png", Data: squares()}), sts.ErrNoImages)
}

func (s *OpenAILiveWebRTCSuite) TestARefusedOfferFailsStart() {
	fake := newFakeWebRTCLive(s.T(), false, `{"error":{"type":"invalid_request_error","code":"model_not_found","message":"No such model."}}`)
	provider, err := New(Options{APIKey: "test-key", URL: fake.endpoint(), Video: true, HandshakeTimeout: 5 * time.Second})
	s.Require().NoError(err)

	err = provider.Start(s.T().Context())
	s.ErrorContains(err, "session rejected (http 400)")
	s.ErrorContains(err, "model_not_found")
}
