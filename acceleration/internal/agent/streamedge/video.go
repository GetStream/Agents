package streamedge

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"strings"
	"time"

	rtc "github.com/GetStream/getstream-go-webrtc"
	sfu_events "github.com/GetStream/protocol/protobuf/video/sfu/event"
	sfu_models "github.com/GetStream/protocol/protobuf/video/sfu/models"
	"github.com/GetStream/protocol/protobuf/video/sfu/signal_rpc"
	"github.com/pion/interceptor"
	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	"github.com/pion/rtp/codecs"
	"github.com/pion/webrtc/v4"
	"golang.org/x/image/draw"
	"golang.org/x/image/vp8"

	"github.com/GetStream/Vision-Agents/acceleration/internal/agent"
	"github.com/GetStream/Vision-Agents/acceleration/internal/goroutine"
	"github.com/GetStream/Vision-Agents/acceleration/internal/llm"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
)

// The agent sees a camera or a shared screen as still frames, taken at a steady rate and once
// more when the picture changes a lot, up to a number of frames per session.
//
// Only key frames are decoded. A VP8 key frame is a whole picture that golang.org/x/image/vp8
// decodes in pure Go, while the frames between them only say what changed since the one
// before, which needs a full decoder. So the edge asks the sender for a key frame (a picture
// loss indication) each time a frame is due, on the small layer it subscribes to, and judges a
// change by a jump in the size of the frames in between.

// Video is how the edge samples the cameras and shared screens in the call.
type Video struct {
	// Every is the time between two frames of one camera or screen.
	Every time.Duration
	// MaxFrames is the most frames the edge hands over in the session, for every camera and
	// screen together.
	MaxFrames int
}

const (
	// videoBuffer is how many frames may wait for the agent. A frame that finds it full is
	// dropped, since the next one is a better picture of the call than a late one.
	videoBuffer = 4
	// askAgainAfter is how long the edge waits for the key frame it asked for before it asks
	// again, since a picture loss indication can be lost or throttled on the way.
	askAgainAfter = 500 * time.Millisecond
	// changedEnough is how far, from 0 to 1, a picture must be from the last one handed over
	// to be handed over before its time: a camera that moves to something else, or a screen
	// that shows another window.
	changedEnough = 0.12
	// spikeFactor is how many times its usual size a frame between key frames must be for the
	// edge to ask for a key frame early, to see whether the picture changed.
	spikeFactor = 3
	// maxFrameWidth is the widest frame handed over. A shared screen is sent at its full size,
	// and a model sees no more in a wider picture than it is billed for.
	maxFrameWidth = 1280
	// resubscribeAfter is the first pause before a failed subscription update is sent again,
	// and maxResubscribeAfter the longest.
	resubscribeAfter    = time.Second
	maxResubscribeAfter = 30 * time.Second
	// jpegQuality is the quality frames are encoded at.
	jpegQuality = 80
)

// videoDimension is the size of the layer the edge asks the SFU for. A sender that publishes
// several layers (simulcast) forwards the one nearest it, so a key frame costs the sender a
// small picture rather than its largest.
var videoDimension = &sfu_models.VideoDimension{Width: 640, Height: 360}

// screenDimension is the layer asked for of a shared screen, whose text is unreadable on the
// small layer a camera is seen on. A frame wider than maxFrameWidth is scaled down after.
var screenDimension = &sfu_models.VideoDimension{Width: 1920, Height: 1080}

// subscribeVP8 asks the SFU for VP8 on cameras and screens, the one codec the edge decodes.
var subscribeVP8 = []*sfu_models.SubscribeOption{
	{TrackType: sfu_models.TrackType_TRACK_TYPE_VIDEO, Codecs: []*sfu_models.Codec{{Name: "vp8"}}},
	{TrackType: sfu_models.TrackType_TRACK_TYPE_SCREEN_SHARE, Codecs: []*sfu_models.Codec{{Name: "vp8"}}},
}

// Video carries still frames of the cameras and shared screens in the call, satisfying
// agent.VideoEdge. It carries none unless the edge was made with Options.Video.
func (e *Edge) Video() <-chan agent.InboundFrame { return e.frames.Events() }

// publishedTrack is one track somebody in the call publishes.
type publishedTrack struct {
	userID, sessionID string
	kind              sfu_models.TrackType
}

// subscribes reports whether the edge subscribes to tracks of kind.
func subscribes(kind sfu_models.TrackType) bool {
	switch kind {
	case sfu_models.TrackType_TRACK_TYPE_AUDIO, sfu_models.TrackType_TRACK_TYPE_VIDEO, sfu_models.TrackType_TRACK_TYPE_SCREEN_SHARE:
		return true
	}
	return false
}

// watchTracks keeps the edge subscribed to the tracks published in the call, when it sees
// video. Joining subscribes to no camera or screen, and an update names every track the SFU is
// to forward, so the audio tracks are named too.
func (e *Edge) watchTracks(ctx context.Context, state *sfu_models.CallState) {
	if e.options.Video == nil {
		return
	}
	e.mu.Lock()
	for _, participant := range state.GetParticipants() {
		for _, kind := range participant.GetPublishedTracks() {
			e.publishedLocked(participant.GetUserId(), participant.GetSessionId(), kind, true)
		}
	}
	e.mu.Unlock()
	unpublished := rtc.HandleCallEvent(e.call, func(event *sfu_events.SfuEvent_TrackUnpublished) {
		gone := event.TrackUnpublished
		e.mu.Lock()
		e.publishedLocked(gone.GetUserId(), gone.GetSessionId(), gone.GetType(), false)
		e.mu.Unlock()
	})
	e.mu.Lock()
	e.unregisters = append(e.unregisters, unpublished)
	e.mu.Unlock()

	e.resubscribe()
	goroutine.Go(ctx, func() { e.subscribe(ctx) })
}

// noteTracks notes each track published from the start of the join, when the edge sees video.
// The join's call state lists only the tracks published before it, and a subscription update
// names every track to forward, so one published while the edge joined would never be seen and,
// if it is audio, would stop being forwarded.
func (e *Edge) noteTracks(call *rtc.Call) func() {
	if e.options.Video == nil {
		return func() {}
	}
	return rtc.HandleCallEvent(call, func(event *sfu_events.SfuEvent_TrackPublished) {
		published := event.TrackPublished
		e.mu.Lock()
		e.publishedLocked(published.GetUserId(), published.GetSessionId(), published.GetType(), true)
		e.mu.Unlock()
	})
}

// publishedLocked notes a track published or unpublished. The caller holds e.mu.
func (e *Edge) publishedLocked(userID, sessionID string, kind sfu_models.TrackType, published bool) {
	if e.options.Video == nil || userID == e.options.User.ID || !subscribes(kind) {
		return
	}
	track := publishedTrack{userID: userID, sessionID: sessionID, kind: kind}
	if _, known := e.tracks[track]; known == published {
		return
	}
	if published {
		e.tracks[track] = struct{}{}
	} else {
		delete(e.tracks, track)
	}
	e.resubscribe()
}

// departedLocked forgets the tracks of a session that left. The caller holds e.mu.
func (e *Edge) departedLocked(sessionID string) {
	for track := range e.tracks {
		if track.sessionID == sessionID {
			e.publishedLocked(track.userID, track.sessionID, track.kind, false)
		}
	}
}

// resubscribe has the subscriptions sent again. A change while one is on its way is sent once
// after it.
func (e *Edge) resubscribe() {
	select {
	case e.subscriptions <- struct{}{}:
	default:
	}
}

// subscribe sends the SFU the tracks to forward each time they change, until the edge leaves.
// It runs apart from the SFU's events, since an update is a round trip and the events wait on
// their handlers.
func (e *Edge) subscribe(ctx context.Context) {
	// A refused or lost update leaves the SFU on the tracks of the one before, so it is sent
	// again after a pause that doubles each time, unless a change sends it sooner.
	var pause time.Duration
	var again <-chan time.Time
	for {
		select {
		case <-e.subscriptions:
		case <-again:
		case <-e.leftDone:
			return
		case <-ctx.Done():
			return
		}
		again = nil
		if err := e.call.SubscribeToTracks(ctx, e.subscribed()...); err != nil {
			if pause == 0 {
				e.logger.Warn("could not subscribe to the cameras and screens in the call", "error", err)
			}
			pause = min(max(2*pause, resubscribeAfter), maxResubscribeAfter)
			again = time.After(pause)
			continue
		}
		pause = 0
	}
}

// subscribed is every track to forward. Once the session has had all its frames, it is only
// the audio.
func (e *Edge) subscribed() []*signal_rpc.TrackSubscriptionDetails {
	sees := e.framesLeft.Load() > 0
	e.mu.Lock()
	defer e.mu.Unlock()
	var details []*signal_rpc.TrackSubscriptionDetails
	for track := range e.tracks {
		subscription := &signal_rpc.TrackSubscriptionDetails{UserId: track.userID, SessionId: track.sessionID, TrackType: track.kind}
		if track.kind != sfu_models.TrackType_TRACK_TYPE_AUDIO {
			if !sees {
				continue
			}
			subscription.Dimension = videoDimension
			if track.kind == sfu_models.TrackType_TRACK_TYPE_SCREEN_SHARE {
				subscription.Dimension = screenDimension
			}
		}
		details = append(details, subscription)
	}
	return details
}

// rtpSource is a track's packets, as a webrtc.TrackRemote gives them.
type rtpSource interface {
	ReadRTP() (*rtp.Packet, interceptor.Attributes, error)
}

// watch hands still frames of one participant's camera or screen to the agent.
func (e *Edge) watch(remote rtc.OnTrackReceived) {
	if e.options.Video == nil {
		return
	}
	screen := remote.TrackType == sfu_models.TrackType_TRACK_TYPE_SCREEN_SHARE
	if !screen && remote.TrackType != sfu_models.TrackType_TRACK_TYPE_VIDEO {
		return
	}
	participant := participantOf(remote)
	if participant.UserID == e.options.User.ID {
		return
	}
	if codec := remote.Track.Codec().MimeType; !strings.EqualFold(codec, webrtc.MimeTypeVP8) {
		e.logger.Warn("could not see a participant's video: its codec is not VP8",
			"participant", participant.UserID, "codec", codec)
		return
	}
	ssrc := uint32(remote.Track.SSRC())
	askKeyFrame := func() {
		if err := remote.WriteRTCP([]rtcp.Packet{&rtcp.PictureLossIndication{MediaSSRC: ssrc}}); err != nil {
			e.logger.Debug("could not ask for a key frame", "participant", participant.UserID, "error", err)
		}
	}
	stop, ok := e.track(remote.Track.ID())
	if !ok {
		return
	}
	e.logger.Debug("watching a participant", "participant", participant.UserID, "screen_share", screen)
	goroutine.Go(e.ctx, func() {
		defer e.untrack(remote.Track.ID(), stop)
		e.see(remote.Track, askKeyFrame, participant, screen, stop)
	})
}

// see hands the agent frames of one track until it ends, stop is closed or the session has had
// all its frames.
func (e *Edge) see(track rtpSource, askKeyFrame func(), participant stt.Participant, screen bool, stop <-chan struct{}) {
	sampling := newSampler(e.options.Video.Every)
	var frames vp8Frames
	for {
		packet, _, err := track.ReadRTP()
		if err != nil {
			return
		}
		select {
		case <-stop:
			return
		default:
		}
		if e.framesLeft.Load() <= 0 {
			return
		}
		now := time.Now()
		if sampling.due(now) {
			askKeyFrame()
		}
		frame, complete := frames.add(packet)
		if !complete {
			continue
		}
		if !keyFrame(frame) {
			if sampling.spike(len(frame), now) {
				askKeyFrame()
			}
			continue
		}
		picture, err := decodeVP8(frame)
		if err != nil {
			e.logger.Debug("could not decode a key frame", "participant", participant.UserID, "error", err)
			continue
		}
		if !sampling.take(picture, now) {
			continue
		}
		encoded, err := encodeJPEG(picture)
		if err != nil {
			e.logger.Debug("could not encode a frame", "participant", participant.UserID, "error", err)
			continue
		}
		e.handOver(agent.InboundFrame{
			Participant: participant,
			ScreenShare: screen,
			Image:       llm.ImagePart{MIME: "image/jpeg", Data: encoded, Video: true},
			Expires:     now.Add(staleAfter(e.options.Video.Every)),
		})
	}
}

// staleAfter is how long a frame shows its track without a newer one: a few intervals, and at
// least a few seconds, since each frame waits on a key frame asked for over the network. A
// track still sending has a newer frame by then, so a frame older than this is of a camera or
// screen turned off.
func staleAfter(every time.Duration) time.Duration {
	return max(3*every, 3*time.Second)
}

// handOver puts a frame on Video, within the frames the session is allowed.
func (e *Edge) handOver(frame agent.InboundFrame) {
	var left int64
	for {
		left = e.framesLeft.Load()
		if left <= 0 {
			return
		}
		if e.framesLeft.CompareAndSwap(left, left-1) {
			break
		}
	}
	if !e.frames.SendWithin(frame, 0) {
		e.framesLeft.Add(1)
		return
	}
	if left == 1 {
		e.logger.Info("handed over every frame the session allows", "frames", e.options.Video.MaxFrames)
		e.resubscribe()
	}
}

// track registers a track being read, so leaving stops it. It is false once the edge has left.
func (e *Edge) track(trackID string) (chan struct{}, bool) {
	stop := make(chan struct{})
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.left {
		return nil, false
	}
	if previous, ok := e.listening[trackID]; ok {
		close(previous)
	}
	e.listening[trackID] = stop
	return stop, true
}

// untrack forgets a track that is no longer read, unless another reading replaced it.
func (e *Edge) untrack(trackID string, stop chan struct{}) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.listening[trackID] == stop {
		delete(e.listening, trackID)
	}
}

// sampler decides which key frames of one track are handed over: one each interval, and one
// more in an interval when the picture changed a lot since the last.
type sampler struct {
	every time.Duration
	// sent is when the last frame was handed over, and last a thumbnail of it.
	sent time.Time
	last []uint8
	// extra is whether the interval since sent has had its frame for a change.
	extra bool
	// asked is when a key frame was last asked for.
	asked time.Time
	// usual is the running mean size of the frames between key frames.
	usual float64
}

func newSampler(every time.Duration) *sampler { return &sampler{every: every} }

// due reports whether to ask for a key frame now, for the frame that is due.
func (s *sampler) due(now time.Time) bool {
	if now.Sub(s.sent) < s.every || now.Sub(s.asked) < askAgainAfter {
		return false
	}
	s.asked = now
	return true
}

// spike reports whether a frame between key frames of size bytes is large enough to ask for a
// key frame early, to see whether the picture changed.
func (s *sampler) spike(size int, now time.Time) bool {
	usual := s.usual
	if usual == 0 {
		s.usual = float64(size)
		return false
	}
	s.usual += (float64(size) - s.usual) / 8
	if s.sent.IsZero() || s.extra || float64(size) < spikeFactor*usual ||
		now.Sub(s.asked) < askAgainAfter {
		return false
	}
	s.asked = now
	return true
}

// take reports whether to hand over picture, and notes it if so.
func (s *sampler) take(picture *image.YCbCr, now time.Time) bool {
	thumb := thumbnail(picture)
	switch {
	case s.sent.IsZero() || now.Sub(s.sent) >= s.every:
		s.extra = false
	case !s.extra && difference(thumb, s.last) >= changedEnough:
		s.extra = true
	default:
		return false
	}
	s.sent, s.last = now, thumb
	return true
}

// thumbWidth and thumbHeight are the grid a picture is compared on: coarse enough that noise
// and a moving mouth average out, fine enough that a new object or window does not.
const thumbWidth, thumbHeight = 16, 9

// thumbnail is the mean brightness of each cell of a grid over picture.
func thumbnail(picture *image.YCbCr) []uint8 {
	bounds := picture.Bounds()
	thumb := make([]uint8, thumbWidth*thumbHeight)
	for row := range thumbHeight {
		for column := range thumbWidth {
			x0 := bounds.Min.X + column*bounds.Dx()/thumbWidth
			x1 := bounds.Min.X + (column+1)*bounds.Dx()/thumbWidth
			y0 := bounds.Min.Y + row*bounds.Dy()/thumbHeight
			y1 := bounds.Min.Y + (row+1)*bounds.Dy()/thumbHeight
			var sum, count int
			for y := y0; y < y1; y++ {
				for x := x0; x < x1; x++ {
					sum += int(picture.Y[picture.YOffset(x, y)])
					count++
				}
			}
			if count > 0 {
				thumb[row*thumbWidth+column] = uint8(sum / count)
			}
		}
	}
	return thumb
}

// difference is how far apart two thumbnails are, from 0 for the same to 1 for black and white.
func difference(a, b []uint8) float64 {
	if len(a) != len(b) {
		return 1
	}
	var sum int
	for i := range a {
		sum += max(int(a[i])-int(b[i]), int(b[i])-int(a[i]))
	}
	return float64(sum) / float64(255*len(a))
}

// vp8Frames puts the packets of a VP8 track back together into frames (RFC 7741).
type vp8Frames struct {
	frame     []byte
	timestamp uint32
	next      uint16
	// building is whether frame holds the start of a frame whose packets have all come so far.
	building bool
}

// add takes the next packet. It returns a whole frame, valid until the next call, when the
// packet ends one with none of its packets lost.
func (f *vp8Frames) add(packet *rtp.Packet) ([]byte, bool) {
	if len(packet.Payload) == 0 {
		// Padding a sender probes the bandwidth with takes a sequence number and carries no
		// media.
		f.next = packet.SequenceNumber + 1
		return nil, false
	}
	var header codecs.VP8Packet
	payload, err := header.Unmarshal(packet.Payload)
	switch {
	case err != nil || len(payload) == 0:
		f.building = false
	case header.S == 1 && header.PID == 0:
		f.frame = append(f.frame[:0], payload...)
		f.timestamp, f.building = packet.Timestamp, true
	case f.building && packet.Timestamp == f.timestamp && packet.SequenceNumber == f.next:
		f.frame = append(f.frame, payload...)
	default:
		f.building = false
	}
	f.next = packet.SequenceNumber + 1
	if !f.building || !packet.Marker {
		return nil, false
	}
	f.building = false
	return f.frame, true
}

// keyFrame reports whether a VP8 frame is a key frame: the low bit of its first byte is 0
// (RFC 6386, section 9.1).
func keyFrame(frame []byte) bool { return len(frame) > 0 && frame[0]&1 == 0 }

// decodeVP8 decodes a VP8 key frame.
func decodeVP8(frame []byte) (*image.YCbCr, error) {
	decoder := vp8.NewDecoder()
	decoder.Init(bytes.NewReader(frame), len(frame))
	if _, err := decoder.DecodeFrameHeader(); err != nil {
		return nil, fmt.Errorf("streamedge: vp8 frame header: %w", err)
	}
	picture, err := decoder.DecodeFrame()
	if err != nil {
		return nil, fmt.Errorf("streamedge: vp8 frame: %w", err)
	}
	return picture, nil
}

// encodeJPEG encodes picture as a JPEG no wider than maxFrameWidth.
func encodeJPEG(picture *image.YCbCr) ([]byte, error) {
	var out image.Image = picture
	if bounds := picture.Bounds(); bounds.Dx() > maxFrameWidth {
		scaled := image.NewRGBA(image.Rect(0, 0, maxFrameWidth, bounds.Dy()*maxFrameWidth/bounds.Dx()))
		draw.ApproxBiLinear.Scale(scaled, scaled.Bounds(), picture, bounds, draw.Src, nil)
		out = scaled
	}
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, out, &jpeg.Options{Quality: jpegQuality}); err != nil {
		return nil, fmt.Errorf("streamedge: encode a frame: %w", err)
	}
	return encoded.Bytes(), nil
}
