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
	inboundFrameSamples   = stt.SampleRate * int(opusFrameDuration) / int(time.Second)
	reorderMaxPackets     = 3
	reorderMaxWait        = 40 * time.Millisecond
)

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
	// Extended 64-bit RTP timestamp timeline avoids 32-bit wrap after ~24h 51m at 48 kHz.
	baseExtTS         int64
	lastRawTS         uint32
	lastExtTS         int64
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
			r.stream.recordFrame(frame.kind)
			return frame, nil
		}

		if len(r.reorder) > 0 {
			head := r.reorder[0]
			if head.seq == r.expectedSeq {
				n := copy(r.reorder, r.reorder[1:])
				r.reorder[n] = bufferedRTP{}
				r.reorder = r.reorder[:n]
				if len(r.reorder) == 0 {
					r.gapDeadline = time.Time{}
				}
				r.expectedSeq++
				if frame, ok := r.decodePayload(head.payload, head.timestamp, head.late); ok {
					r.stream.recordFrame(frame.kind)
					return frame, nil
				}
				continue
			}
			if !r.eof && r.readErr == nil {
				if _, ok := r.stream.source.(readDeadliner); ok {
					if frame, ok := r.waitForHole(); ok {
						r.stream.recordFrame(frame.kind)
						return frame, nil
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
			r.expectedSeq, r.haveSeq = pkt.SequenceNumber+1, true
			if frame, ok := r.decodePayload(pkt.Payload, pkt.Timestamp, !inOrder); ok {
				r.stream.recordFrame(frame.kind)
				return frame, nil
			}
			continue
		}

		if frame, ok := r.ingest(pkt, inOrder, false); ok {
			r.stream.recordFrame(frame.kind)
			return frame, nil
		}
	}
}

// ingest classifies pkt against expectedSeq. When inHole is true it buffers future packets
// for the active waitForHole loop instead of re-entering waitForHole.
func (r *opusFrameReader) ingest(pkt *rtp.Packet, inOrder, inHole bool) (inboundFrame, bool) {
	if r.hasRestartCandidate {
		if pkt.SequenceNumber == r.restartCandidate.seq+1 {
			first := r.restartCandidate
			r.restartCandidate, r.hasRestartCandidate = bufferedRTP{}, false
			clear(r.reorder)
			r.reorder, r.gapDeadline = r.reorder[:0], time.Time{}
			r.dec.Reset()
			r.resetTimeline(first.timestamp, r.lastDecodedEndPTS)
			r.expectedSeq = first.seq + 1
			r.insertReorder(pkt.SequenceNumber, pkt.Timestamp, pkt.Payload, false)
			return r.decodePayload(first.payload, first.timestamp, false)
		}
		r.restartCandidate, r.hasRestartCandidate = bufferedRTP{}, false
	}

	ahead := pkt.SequenceNumber - (r.expectedSeq - 1)
	switch {
	case restartJump(ahead):
		r.restartCandidate = bufferedRTP{
			seq:       pkt.SequenceNumber,
			timestamp: pkt.Timestamp,
			payload:   append([]byte(nil), pkt.Payload...),
		}
		r.hasRestartCandidate = true
		return inboundFrame{}, false
	case ahead == 0 || ahead >= rtpSeqHalf:
		return inboundFrame{}, false
	case ahead == 1:
		r.expectedSeq = pkt.SequenceNumber + 1
		return r.decodePayload(pkt.Payload, pkt.Timestamp, !inOrder)
	default:
		if inHole {
			r.insertReorder(pkt.SequenceNumber, pkt.Timestamp, pkt.Payload, !inOrder)
			return inboundFrame{}, false
		}
		if _, ok := r.stream.source.(readDeadliner); ok {
			r.insertReorder(pkt.SequenceNumber, pkt.Timestamp, pkt.Payload, !inOrder)
			return r.waitForHole()
		}
		// Live source without deadline support: retain immediate gap handling.
		r.concealGap(int(ahead-1), pkt.Timestamp)
		r.expectedSeq = pkt.SequenceNumber + 1
		return r.decodePayload(pkt.Payload, pkt.Timestamp, !inOrder)
	}
}

func (r *opusFrameReader) waitForHole() (inboundFrame, bool) {
	// Keep the first hole's deadline until the reorder buffer drains or the stream restarts.
	if r.gapDeadline.IsZero() {
		r.gapDeadline = r.now().Add(reorderMaxWait)
	}
	if !r.now().Before(r.gapDeadline) {
		r.resolveHeadHole()
		return inboundFrame{}, false
	}
	if err := r.stream.setReadDeadline(r.gapDeadline); err != nil {
		if !r.stream.isInterrupted() {
			r.resolveHeadHole()
		}
		return inboundFrame{}, false
	}
	defer func() { _ = r.stream.setReadDeadline(time.Time{}) }()

	// A source with queued duplicates can keep returning data past its deadline.
	for len(r.reorder) < reorderMaxPackets && r.now().Before(r.gapDeadline) {
		pkt, inOrder, err := r.stream.readInto(r.rawBuf[:], &r.pkt)
		if err != nil {
			if r.stream.isInterrupted() {
				return inboundFrame{}, false
			}
			var netErr net.Error
			switch {
			case (errors.As(err, &netErr) && netErr.Timeout()) || errors.Is(err, os.ErrDeadlineExceeded):
			case errors.Is(err, io.EOF):
				r.eof = true
			default:
				r.readErr = err
			}
			break
		}
		if frame, ok := r.ingest(pkt, inOrder, true); ok {
			return frame, true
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
	if gap := int(head.seq - r.expectedSeq); gap > 0 {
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
	r.reorder = append(r.reorder, bufferedRTP{})
	copy(r.reorder[pos+1:], r.reorder[pos:])
	r.reorder[pos] = bufferedRTP{
		seq:       seq,
		timestamp: timestamp,
		payload:   append([]byte(nil), payload...),
		late:      late,
	}
}

func (r *opusFrameReader) resetTimeline(raw uint32, offset time.Duration) {
	r.baseExtTS, r.lastRawTS, r.lastExtTS = int64(raw), raw, int64(raw)
	r.ptsOffset, r.haveLastDecodedTS = offset, false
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
		return inboundFrame{samples: r.decodeBuf[:n], pts: pts, duration: dur, kind: kind, borrowed: true}, true
	}
	owned := make([]int16, n)
	copy(owned, r.decodeBuf[:n])
	r.pending = append(r.pending, inboundFrame{samples: owned, pts: pts, duration: dur, kind: kind})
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
	return inboundFrame{samples: owned, pts: pts, duration: dur, kind: frameConcealed}, true
}

func (r *opusFrameReader) concealGap(count int, timestamp uint32) {
	frameTicks := uint32(opusFrameDuration * time.Duration(r.clockRate) / time.Second)
	if r.haveLastDecodedTS && frameTicks > 0 {
		delta := timestamp - r.lastDecodedEndTS
		if int32(delta) <= 0 {
			return
		}
		count = min(count, int(delta/frameTicks))
	}
	if count <= 0 {
		return
	}
	if count > r.maxConceal {
		count = r.maxConceal
		r.dec.Reset()
	}
	for i := count; i > 0; i-- {
		frame, ok := r.concealFrame(timestamp - uint32(i)*frameTicks)
		if !ok {
			return
		}
		r.pending = append(r.pending, frame)
	}
}

func (r *opusFrameReader) noteDecoded(timestamp uint32, pts, dur time.Duration) {
	r.lastExtTS += int64(int32(timestamp - r.lastRawTS))
	r.lastRawTS = timestamp
	r.lastDecodedEndPTS = pts + dur
	r.lastDecodedEndTS = timestamp + uint32(dur*time.Duration(r.clockRate)/time.Second)
	r.haveLastDecodedTS = true
}

func (r *opusFrameReader) ptsOf(timestamp uint32) time.Duration {
	elapsed := r.lastExtTS + int64(int32(timestamp-r.lastRawTS)) - r.baseExtTS
	return r.ptsOffset + ticksToDuration(elapsed, r.clockRate)
}

func ticksToDuration(ticks int64, clockRate uint32) time.Duration {
	rate := int64(clockRate)
	return time.Duration(ticks/rate)*time.Second + time.Duration(ticks%rate)*time.Second/time.Duration(rate)
}

func (r *opusFrameReader) Close() error {
	clear(r.reorder)
	r.pending, r.reorder, r.gapDeadline = nil, nil, time.Time{}
	r.restartCandidate, r.hasRestartCandidate, r.dec = bufferedRTP{}, false, nil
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
