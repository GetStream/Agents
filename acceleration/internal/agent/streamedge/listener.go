package streamedge

import (
	"errors"
	"fmt"
	"io"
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
)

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

	pending       []inboundFrame
	expectedSeq   uint16
	haveSeq       bool
	baseTimestamp uint32
	haveBase      bool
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

		pkt, err := r.stream.readInto(r.rawBuf[:], &r.pkt)
		if err != nil {
			return inboundFrame{}, err
		}

		if !r.haveBase {
			r.baseTimestamp, r.haveBase = pkt.Timestamp, true
		}
		if r.haveSeq {
			gap := pkt.SequenceNumber - r.expectedSeq
			if gap > 0x8000 {
				continue // duplicate or late packet
			}
			if gap > 0 {
				r.concealGap(int(gap), pkt.Timestamp)
			}
		}
		r.expectedSeq = pkt.SequenceNumber + 1
		r.haveSeq = true

		n, err := r.dec.DecodeInt16(pkt.Payload, r.decodeBuf[:])
		if err != nil {
			// A malformed packet is a transport problem, not a reason to tear the stream down.
			r.concealGap(1, pkt.Timestamp)
			continue
		}
		if n == 0 {
			continue
		}

		pts := r.ptsOf(pkt.Timestamp)
		dur := time.Duration(n) * time.Second / time.Duration(stt.SampleRate)
		if len(r.pending) == 0 {
			return inboundFrame{
				samples:  r.decodeBuf[:n],
				pts:      pts,
				duration: dur,
				borrowed: true,
			}, nil
		}
		owned := make([]int16, n)
		copy(owned, r.decodeBuf[:n])
		r.pending = append(r.pending, inboundFrame{
			samples:  owned,
			pts:      pts,
			duration: dur,
		})
	}
}

func (r *opusFrameReader) concealGap(count int, timestamp uint32) {
	if count > r.maxConceal {
		count = r.maxConceal
		r.dec.Reset()
	}
	frameTicks := uint32(opusFrameDuration * time.Duration(r.clockRate) / time.Second)
	for i := count; i > 0; i-- {
		n, err := r.dec.DecodeInt16(nil, r.decodeBuf[:inboundFrameSamples])
		if err != nil || n == 0 {
			return
		}
		owned := make([]int16, n)
		copy(owned, r.decodeBuf[:n])
		r.pending = append(r.pending, inboundFrame{
			samples:  owned,
			pts:      r.ptsOf(timestamp - uint32(i)*frameTicks),
			duration: time.Duration(n) * time.Second / time.Duration(stt.SampleRate),
		})
	}
}

func (r *opusFrameReader) ptsOf(timestamp uint32) time.Duration {
	elapsed := timestamp - r.baseTimestamp
	return time.Duration(elapsed) * time.Second / time.Duration(r.clockRate)
}

func (r *opusFrameReader) Close() error {
	r.pending = nil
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
