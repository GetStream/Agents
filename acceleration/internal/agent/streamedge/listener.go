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

type inboundFrame struct {
	samples  []int16
	pts      time.Duration
	duration time.Duration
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

	rawBuf    [inboundRTPBufferBytes]byte
	pkt       rtp.Packet
	decodeBuf [maxInboundOpusSamples]int16

	pending           []inboundFrame
	reorder           []bufferedRTP
	eof               bool
	readErr           error
	expectedSeq       uint16
	haveSeq           bool
	baseTimestamp     uint32
	ptsOffset         time.Duration
	haveBase          bool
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
	}, nil
}

func (r *opusFrameReader) readFrame() (inboundFrame, error) {
	for {
		if len(r.pending) > 0 {
			frame := r.pending[0]
			n := copy(r.pending, r.pending[1:])
			r.pending[n] = inboundFrame{}
			r.pending = r.pending[:n]
			return frame, nil
		}

		if len(r.reorder) > 0 {
			head := r.reorder[0]
			if head.seq == r.expectedSeq {
				r.popReorder()
				r.expectedSeq++
				if frame, ok := r.decodePayload(head.payload, head.timestamp, head.late); ok {
					return frame, nil
				}
				continue
			}
			if !r.eof && r.readErr == nil {
				if dl, ok := r.stream.source.(readDeadliner); ok {
					if frame, ok := r.waitForHole(dl); ok {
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
			r.baseTimestamp = pkt.Timestamp
			r.ptsOffset = 0
			r.haveBase = true
			r.expectedSeq = pkt.SequenceNumber + 1
			r.haveSeq = true
			if frame, ok := r.decodePayload(pkt.Payload, pkt.Timestamp, !inOrder); ok {
				return frame, nil
			}
			continue
		}

		ahead := pkt.SequenceNumber - (r.expectedSeq - 1)
		switch {
		case ahead == 0 || ahead >= rtpSeqHalf:
			continue // duplicate or old packet
		case ahead >= rtpMaxDropout:
			r.restartStream(pkt.SequenceNumber, pkt.Timestamp)
			if frame, ok := r.decodePayload(pkt.Payload, pkt.Timestamp, false); ok {
				return frame, nil
			}
			continue
		case ahead == 1:
			r.expectedSeq = pkt.SequenceNumber + 1
			if frame, ok := r.decodePayload(pkt.Payload, pkt.Timestamp, !inOrder); ok {
				return frame, nil
			}
			continue
		default:
			if dl, ok := r.stream.source.(readDeadliner); ok {
				r.insertReorder(pkt.SequenceNumber, pkt.Timestamp, pkt.Payload, !inOrder)
				if frame, ok := r.waitForHole(dl); ok {
					return frame, nil
				}
				continue
			}
			// Live source without deadline support: retain immediate gap handling.
			r.concealGap(int(ahead-1), pkt.Timestamp)
			r.expectedSeq = pkt.SequenceNumber + 1
			if frame, ok := r.decodePayload(pkt.Payload, pkt.Timestamp, !inOrder); ok {
				return frame, nil
			}
			continue
		}
	}
}

func (r *opusFrameReader) waitForHole(dl readDeadliner) (inboundFrame, bool) {
	deadline := time.Now().Add(reorderMaxWait)
	if err := dl.SetReadDeadline(deadline); err != nil {
		r.resolveHeadHole()
		return inboundFrame{}, false
	}
	defer func() {
		_ = dl.SetReadDeadline(time.Time{})
	}()

	for len(r.reorder) < reorderMaxPackets {
		pkt, inOrder, err := r.stream.readInto(r.rawBuf[:], &r.pkt)
		if err != nil {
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

		ahead := pkt.SequenceNumber - (r.expectedSeq - 1)
		switch {
		case ahead == 0 || ahead >= rtpSeqHalf:
			// Duplicate or already-passed packet: ignore without extending the deadline.
			continue
		case ahead >= rtpMaxDropout:
			r.restartStream(pkt.SequenceNumber, pkt.Timestamp)
			return r.decodePayload(pkt.Payload, pkt.Timestamp, false)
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
}

func (r *opusFrameReader) clearReorder() {
	clear(r.reorder)
	r.reorder = r.reorder[:0]
}

func (r *opusFrameReader) restartStream(seq uint16, timestamp uint32) {
	r.clearReorder()
	r.dec.Reset()
	r.baseTimestamp = timestamp
	r.ptsOffset = r.lastDecodedEndPTS
	r.haveBase = true
	r.haveLastDecodedTS = false
	r.expectedSeq = seq + 1
	r.haveSeq = true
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
	if late {
		r.stream.recovered()
	}
	pts := r.ptsOf(timestamp)
	dur := time.Duration(n) * time.Second / time.Duration(stt.SampleRate)
	r.noteDecoded(timestamp, pts, dur)
	if len(r.pending) == 0 {
		return inboundFrame{
			samples:  r.decodeBuf[:n],
			pts:      pts,
			duration: dur,
			borrowed: true,
		}, true
	}
	owned := make([]int16, n)
	copy(owned, r.decodeBuf[:n])
	r.pending = append(r.pending, inboundFrame{
		samples:  owned,
		pts:      pts,
		duration: dur,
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

func (r *opusFrameReader) noteDecoded(timestamp uint32, pts, dur time.Duration) {
	r.lastDecodedEndPTS = pts + dur
	r.lastDecodedEndTS = timestamp + uint32(dur*time.Duration(r.clockRate)/time.Second)
	r.haveLastDecodedTS = true
}

func (r *opusFrameReader) ptsOf(timestamp uint32) time.Duration {
	elapsed := timestamp - r.baseTimestamp
	return r.ptsOffset + time.Duration(elapsed)*time.Second/time.Duration(r.clockRate)
}

func isReadTimeout(err error) bool {
	var netErr net.Error
	return (errors.As(err, &netErr) && netErr.Timeout()) || errors.Is(err, os.ErrDeadlineExceeded)
}

func (r *opusFrameReader) Close() error {
	r.pending = nil
	r.clearReorder()
	r.reorder = nil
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
