package streamedge

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"time"

	"github.com/GetStream/getstream-go-webrtc/audio/opus"
	audiortc "github.com/GetStream/getstream-go-webrtc/audio/rtc"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
	"github.com/thesyncim/gopus"

	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
)

const (
	// inboundRTPBufferBytes fits any standard WebRTC RTP packet (default receive MTU is 1460).
	inboundRTPBufferBytes = 2048
	// maxInboundOpusSamples is the largest mono Opus frame (120 ms) at stt.SampleRate.
	maxInboundOpusSamples = stt.SampleRate * 120 / 1000
	// inboundFrameSamples is one 20 ms mono frame at stt.SampleRate, used for PLC concealment.
	inboundFrameSamples = stt.SampleRate * int(opusFrameDuration) / int(time.Second)
	// reorderMaxPackets is the maximum number of future RTP payloads held while waiting for a
	// missing sequence number before falling back to PLC.
	reorderMaxPackets = 3
	// reorderMaxWait bounds how long gap-only lookahead waits from the first observed hole.
	reorderMaxWait = 40 * time.Millisecond
)

// readDeadliner is the subset of webrtc.TrackRemote used to bound gap-only lookahead reads.
type readDeadliner interface {
	SetReadDeadline(time.Time) error
}

type bufferedRTP struct {
	seq       uint16
	timestamp uint32
	payload   []byte
	late      bool
}

type frameKind uint8

const (
	framePrimary frameKind = iota
	frameRecovered
	frameConcealed
)

type inboundFrame struct {
	samples  []int16
	pts      time.Duration
	duration time.Duration
	kind     frameKind
	// borrowed is true when samples aliases the reader's scratch decode buffer and must be
	// copied before handing off to a consumer that retains it past the next read.
	borrowed bool
}

type inboundFrameReader interface {
	readFrame() (inboundFrame, error)
	Close() error
}

// newInboundReader builds a reader for a participant's audio track. Plain Opus tracks decode
// directly into int16 with reusable RTP and PCM buffers to avoid per-packet allocations;
// RED tracks fall back to audiortc.TrackReader for redundancy unwrapping.
func newInboundReader(stream *inboundStream, codec webrtc.RTPCodecCapability) (inboundFrameReader, error) {
	if strings.EqualFold(codec.MimeType, "audio/red") {
		reader, err := audiortc.NewRTPReader(stream, codec,
			audiortc.ReaderConfig{Opus: opus.Config{SampleRate: stt.SampleRate}})
		if err != nil {
			return nil, err
		}
		return &trackReaderAdapter{reader: reader}, nil
	}
	return newOpusFrameReader(stream, codec.ClockRate)
}

// opusFrameReader reads RTP packets from stream and decodes Opus directly into int16 mono
// at stt.SampleRate without float32 intermediate buffers or per-packet RTP allocations.
type opusFrameReader struct {
	stream     *inboundStream
	dec        *gopus.Decoder
	clockRate  uint32
	maxConceal int
	now        func() time.Time

	rawBuf    [inboundRTPBufferBytes]byte
	pkt       rtp.Packet
	decodeBuf [maxInboundOpusSamples]int16

	pending             []inboundFrame
	reorder             []bufferedRTP
	gapDeadline         time.Time
	hasRestartCandidate bool
	restartCandidate    bufferedRTP
	eof                 bool
	readErr             error
	expectedSeq         uint16
	haveSeq             bool
	// Extended 64-bit RTP timestamp timeline so calls longer than 2^32 ticks (~24h 51m at
	// 48 kHz) keep a monotonic PTS without 32-bit wraparound.
	baseExtTS         int64
	lastRawTS         uint32
	lastExtTS         int64
	haveTS            bool
	ptsOffset         time.Duration
	lastDecodedEndPTS time.Duration
	lastDecodedEndTS  uint32
	haveLastDecodedTS bool
}

func newOpusFrameReader(stream *inboundStream, clockRate uint32) (*opusFrameReader, error) {
	dec, err := gopus.NewDecoder(gopus.DefaultDecoderConfig(stt.SampleRate, 1))
	if err != nil {
		return nil, fmt.Errorf("streamedge: create opus decoder: %w", err)
	}
	if clockRate == 0 {
		clockRate = opusSampleRate
	}
	return &opusFrameReader{
		stream:     stream,
		dec:        dec,
		clockRate:  clockRate,
		maxConceal: max(1, int(audiortc.DefaultMaxConceal/opusFrameDuration)),
		now:        time.Now,
	}, nil
}

func (r *opusFrameReader) recordFrame(frame inboundFrame) inboundFrame {
	switch frame.kind {
	case frameRecovered:
		r.stream.recoveredPrimary()
	case frameConcealed:
		r.stream.concealedFrame()
	default:
		r.stream.decodedPrimary()
	}
	return frame
}

func (r *opusFrameReader) readFrame() (inboundFrame, error) {
	for {
		if r.stream.isInterrupted() {
			return inboundFrame{}, io.EOF
		}
		if len(r.pending) > 0 {
			frame := r.pending[0]
			n := copy(r.pending, r.pending[1:])
			r.pending[n] = inboundFrame{}
			r.pending = r.pending[:n]
			return r.recordFrame(frame), nil
		}

		if len(r.reorder) > 0 {
			head := r.reorder[0]
			if head.seq == r.expectedSeq {
				r.popReorder()
				r.expectedSeq++
				if frame, ok := r.decodePayload(head.payload, head.timestamp, head.late); ok {
					return r.recordFrame(frame), nil
				}
				continue
			}
			if !r.eof && r.readErr == nil {
				if _, ok := r.stream.source.(readDeadliner); ok {
					if frame, ok := r.waitForHole(); ok {
						return r.recordFrame(frame), nil
					}
					continue
				}
			}
			r.resolveHeadHole()
			continue
		}

		if r.eof {
			return inboundFrame{}, io.EOF
		}
		if r.readErr != nil {
			err := r.readErr
			r.readErr = nil
			return inboundFrame{}, err
		}

		pkt, inOrder, err := r.stream.readInto(r.rawBuf[:], &r.pkt)
		if err != nil {
			return inboundFrame{}, err
		}

		if !r.haveSeq {
			r.resetTimeline(pkt.Timestamp, 0)
			r.expectedSeq = pkt.SequenceNumber + 1
			r.haveSeq = true
			if frame, ok := r.decodePayload(pkt.Payload, pkt.Timestamp, !inOrder); ok {
				return r.recordFrame(frame), nil
			}
			continue
		}

		if r.hasRestartCandidate {
			if pkt.SequenceNumber == r.restartCandidate.seq+1 {
				if frame, ok := r.confirmRestart(pkt); ok {
					return r.recordFrame(frame), nil
				}
				continue
			}
			r.clearRestartCandidate()
		}

		ahead := pkt.SequenceNumber - (r.expectedSeq - 1)
		switch {
		case ahead == 0 || ahead >= rtpSeqHalf:
			continue // duplicate or old packet
		case ahead >= rtpMaxDropout:
			// Hold candidate until a second consecutive packet confirms a stream restart.
			r.setRestartCandidate(pkt.SequenceNumber, pkt.Timestamp, pkt.Payload)
			continue
		case ahead == 1:
			r.expectedSeq = pkt.SequenceNumber + 1
			if frame, ok := r.decodePayload(pkt.Payload, pkt.Timestamp, !inOrder); ok {
				return r.recordFrame(frame), nil
			}
			continue
		default:
			if _, ok := r.stream.source.(readDeadliner); ok {
				r.insertReorder(pkt.SequenceNumber, pkt.Timestamp, pkt.Payload, !inOrder)
				if frame, ok := r.waitForHole(); ok {
					return r.recordFrame(frame), nil
				}
				continue
			}
			// Live source without deadline support: retain immediate gap handling.
			r.concealGap(int(ahead-1), pkt.Timestamp)
			r.expectedSeq = pkt.SequenceNumber + 1
			if frame, ok := r.decodePayload(pkt.Payload, pkt.Timestamp, !inOrder); ok {
				return r.recordFrame(frame), nil
			}
			continue
		}
	}
}

func (r *opusFrameReader) waitForHole() (inboundFrame, bool) {
	// Carry the deadline of the first observed hole until the reorder buffer drains or restarts.
	if r.gapDeadline.IsZero() {
		r.gapDeadline = r.now().Add(reorderMaxWait)
	}
	if !r.now().Before(r.gapDeadline) {
		r.resolveHeadHole()
		return inboundFrame{}, false
	}
	if err := r.stream.setReadDeadline(r.gapDeadline); err != nil {
		if r.stream.isInterrupted() {
			return inboundFrame{}, false
		}
		r.resolveHeadHole()
		return inboundFrame{}, false
	}
	defer func() {
		_ = r.stream.setReadDeadline(time.Time{})
	}()

	for len(r.reorder) < reorderMaxPackets {
		pkt, inOrder, err := r.stream.readInto(r.rawBuf[:], &r.pkt)
		if err != nil {
			if r.stream.isInterrupted() {
				return inboundFrame{}, false
			}
			if isReadTimeout(err) {
				break
			}
			if errors.Is(err, io.EOF) {
				r.eof = true
				break
			}
			r.readErr = err
			break
		}

		if r.hasRestartCandidate {
			if pkt.SequenceNumber == r.restartCandidate.seq+1 {
				return r.confirmRestart(pkt)
			}
			r.clearRestartCandidate()
		}

		ahead := pkt.SequenceNumber - (r.expectedSeq - 1)
		switch {
		case ahead == 0 || ahead >= rtpSeqHalf:
			// Duplicate or already-passed packet: ignore without extending the deadline.
			continue
		case ahead >= rtpMaxDropout:
			r.setRestartCandidate(pkt.SequenceNumber, pkt.Timestamp, pkt.Payload)
			continue
		case ahead == 1:
			r.expectedSeq = pkt.SequenceNumber + 1
			return r.decodePayload(pkt.Payload, pkt.Timestamp, !inOrder)
		default:
			r.insertReorder(pkt.SequenceNumber, pkt.Timestamp, pkt.Payload, !inOrder)
		}
	}

	r.resolveHeadHole()
	return inboundFrame{}, false
}

func (r *opusFrameReader) resolveHeadHole() {
	if len(r.reorder) == 0 {
		r.gapDeadline = time.Time{}
		return
	}
	head := r.reorder[0]
	gap := int(head.seq - r.expectedSeq)
	if gap > 0 {
		r.concealGap(gap, head.timestamp)
		r.expectedSeq = head.seq
	}
}

func (r *opusFrameReader) insertReorder(seq uint16, timestamp uint32, payload []byte, late bool) {
	dist := seq - r.expectedSeq
	pos := len(r.reorder)
	for i, existing := range r.reorder {
		if existing.seq == seq {
			return
		}
		if dist < existing.seq-r.expectedSeq {
			pos = i
			break
		}
	}
	owned := make([]byte, len(payload))
	copy(owned, payload)
	r.reorder = append(r.reorder, bufferedRTP{})
	copy(r.reorder[pos+1:], r.reorder[pos:])
	r.reorder[pos] = bufferedRTP{
		seq:       seq,
		timestamp: timestamp,
		payload:   owned,
		late:      late,
	}
}

func (r *opusFrameReader) popReorder() {
	n := copy(r.reorder, r.reorder[1:])
	r.reorder[n] = bufferedRTP{}
	r.reorder = r.reorder[:n]
	if len(r.reorder) == 0 {
		r.gapDeadline = time.Time{}
	}
}

func (r *opusFrameReader) clearReorder() {
	clear(r.reorder)
	r.reorder = r.reorder[:0]
	r.gapDeadline = time.Time{}
}

func (r *opusFrameReader) setRestartCandidate(seq uint16, timestamp uint32, payload []byte) {
	owned := make([]byte, len(payload))
	copy(owned, payload)
	r.restartCandidate = bufferedRTP{
		seq:       seq,
		timestamp: timestamp,
		payload:   owned,
	}
	r.hasRestartCandidate = true
}

func (r *opusFrameReader) clearRestartCandidate() {
	r.restartCandidate = bufferedRTP{}
	r.hasRestartCandidate = false
}

func (r *opusFrameReader) confirmRestart(second *rtp.Packet) (inboundFrame, bool) {
	first := r.restartCandidate
	r.clearRestartCandidate()
	r.restartStream(first.seq, first.timestamp)
	// Buffer the confirming packet so it drains on the next readFrame without blocking.
	r.insertReorder(second.SequenceNumber, second.Timestamp, second.Payload, false)
	return r.decodePayload(first.payload, first.timestamp, false)
}

func (r *opusFrameReader) restartStream(seq uint16, timestamp uint32) {
	r.clearReorder()
	r.dec.Reset()
	r.resetTimeline(timestamp, r.lastDecodedEndPTS)
	r.expectedSeq = seq + 1
	r.haveSeq = true
}

func (r *opusFrameReader) resetTimeline(raw uint32, offset time.Duration) {
	r.baseExtTS = int64(raw)
	r.lastRawTS = raw
	r.lastExtTS = int64(raw)
	r.haveTS = true
	r.ptsOffset = offset
	r.haveLastDecodedTS = false
}

func (r *opusFrameReader) decodePayload(payload []byte, timestamp uint32, late bool) (inboundFrame, bool) {
	n, err := r.dec.DecodeInt16(payload, r.decodeBuf[:])
	if err != nil {
		// A malformed packet is a transport problem, not a reason to tear the stream down.
		if frame, ok := r.concealFrame(timestamp); ok {
			if len(r.pending) == 0 {
				return frame, true
			}
			r.pending = append(r.pending, frame)
		}
		return inboundFrame{}, false
	}
	if n == 0 {
		return inboundFrame{}, false
	}
	kind := framePrimary
	if late {
		kind = frameRecovered
	}
	pts := r.ptsOf(timestamp)
	dur := time.Duration(n) * time.Second / time.Duration(stt.SampleRate)
	r.noteDecoded(timestamp, pts, dur)
	if len(r.pending) == 0 {
		return inboundFrame{
			samples:  r.decodeBuf[:n],
			pts:      pts,
			duration: dur,
			kind:     kind,
			borrowed: true,
		}, true
	}
	owned := make([]int16, n)
	copy(owned, r.decodeBuf[:n])
	r.pending = append(r.pending, inboundFrame{
		samples:  owned,
		pts:      pts,
		duration: dur,
		kind:     kind,
	})
	return inboundFrame{}, false
}

func (r *opusFrameReader) concealFrame(timestamp uint32) (inboundFrame, bool) {
	n, err := r.dec.DecodeInt16(nil, r.decodeBuf[:inboundFrameSamples])
	if err != nil || n == 0 {
		return inboundFrame{}, false
	}
	pts := r.ptsOf(timestamp)
	dur := time.Duration(n) * time.Second / time.Duration(stt.SampleRate)
	r.noteDecoded(timestamp, pts, dur)
	owned := make([]int16, n)
	copy(owned, r.decodeBuf[:n])
	return inboundFrame{
		samples:  owned,
		pts:      pts,
		duration: dur,
		kind:     frameConcealed,
	}, true
}

func (r *opusFrameReader) concealGap(count int, timestamp uint32) {
	frameTicks := uint32(opusFrameDuration * time.Duration(r.clockRate) / time.Second)
	if r.haveLastDecodedTS && frameTicks > 0 {
		delta := timestamp - r.lastDecodedEndTS
		if int32(delta) <= 0 {
			return
		}
		tsFrames := int(delta / frameTicks)
		if tsFrames < count {
			count = tsFrames
		}
	}
	if count <= 0 {
		return
	}
	if count > r.maxConceal {
		count = r.maxConceal
		r.dec.Reset()
	}
	for i := count; i > 0; i-- {
		slotTS := timestamp - uint32(i)*frameTicks
		frame, ok := r.concealFrame(slotTS)
		if !ok {
			return
		}
		r.pending = append(r.pending, frame)
	}
}

func (r *opusFrameReader) extendTS(raw uint32) int64 {
	if !r.haveTS {
		return int64(raw)
	}
	return r.lastExtTS + int64(int32(raw-r.lastRawTS))
}

func (r *opusFrameReader) noteDecoded(timestamp uint32, pts, dur time.Duration) {
	ext := r.extendTS(timestamp)
	r.lastRawTS = timestamp
	r.lastExtTS = ext
	r.haveTS = true
	r.lastDecodedEndPTS = pts + dur
	r.lastDecodedEndTS = timestamp + uint32(dur*time.Duration(r.clockRate)/time.Second)
	r.haveLastDecodedTS = true
}

func (r *opusFrameReader) ptsOf(timestamp uint32) time.Duration {
	elapsed := r.extendTS(timestamp) - r.baseExtTS
	return r.ptsOffset + ticksToDuration(elapsed, r.clockRate)
}

func ticksToDuration(ticks int64, clockRate uint32) time.Duration {
	rate := int64(clockRate)
	secs := ticks / rate
	rem := ticks % rate
	return time.Duration(secs)*time.Second + time.Duration(rem)*time.Second/time.Duration(rate)
}

func isReadTimeout(err error) bool {
	var netErr net.Error
	return (errors.As(err, &netErr) && netErr.Timeout()) || errors.Is(err, os.ErrDeadlineExceeded)
}

func (r *opusFrameReader) Close() error {
	r.pending = nil
	r.clearReorder()
	r.reorder = nil
	r.clearRestartCandidate()
	r.dec = nil
	return nil
}

// trackReaderAdapter adapts audiortc.TrackReader to inboundFrameReader for RED tracks and
// existing test fixtures.
type trackReaderAdapter struct {
	reader *audiortc.TrackReader
}

func (a *trackReaderAdapter) readFrame() (inboundFrame, error) {
	pcm, err := a.reader.Read()
	if err != nil {
		if errors.Is(err, io.EOF) {
			return inboundFrame{}, io.EOF
		}
		return inboundFrame{}, err
	}
	return inboundFrame{
		samples:  pcm.ToInt16().Int16(),
		pts:      pcm.PTS,
		duration: pcm.Duration(),
	}, nil
}

func (a *trackReaderAdapter) Close() error {
	return a.reader.Close()
}
