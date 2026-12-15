package streamedge

import (
	"io"
	"math"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/pion/interceptor"
	"github.com/pion/rtp"
	"github.com/stretchr/testify/suite"
	"github.com/thesyncim/gopus"

	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
)

type ListenerSuite struct {
	suite.Suite
}

func TestListenerSuite(t *testing.T) {
	suite.Run(t, new(ListenerSuite))
}

type rawRTPSource struct {
	packets [][]byte
	index   int
}

func (r *rawRTPSource) Read(b []byte) (int, interceptor.Attributes, error) {
	if r.index >= len(r.packets) {
		return 0, nil, io.EOF
	}
	n := copy(b, r.packets[r.index])
	r.index++
	return n, nil, nil
}

func (r *rawRTPSource) ReadRTP() (*rtp.Packet, interceptor.Attributes, error) {
	if r.index >= len(r.packets) {
		return nil, nil, io.EOF
	}
	var pkt rtp.Packet
	if err := pkt.Unmarshal(r.packets[r.index]); err != nil {
		return nil, nil, err
	}
	r.index++
	return &pkt, nil, nil
}

func (r *rawRTPSource) SetReadDeadline(time.Time) error { return nil }

func (s *ListenerSuite) encodeOpusRTP(seq uint16, timestamp uint32, toneHz float64) []byte {
	s.T().Helper()
	enc, err := gopus.NewEncoder(gopus.EncoderConfig{
		SampleRate:  stt.SampleRate,
		Channels:    1,
		Application: gopus.ApplicationVoIP,
	})
	s.Require().NoError(err)

	pcm := make([]int16, inboundFrameSamples)
	for i := range pcm {
		pcm[i] = int16(0.3 * math.MaxInt16 * math.Sin(2*math.Pi*toneHz*float64(i)/stt.SampleRate))
	}
	payload := make([]byte, maxOpusPacketBytes)
	n, err := enc.EncodeInt16(pcm, payload)
	s.Require().NoError(err)

	pkt := rtp.Packet{
		Header: rtp.Header{
			Version:        2,
			PayloadType:    111,
			SequenceNumber: seq,
			Timestamp:      timestamp,
			SSRC:           42,
		},
		Payload: payload[:n],
	}
	raw, err := pkt.Marshal()
	s.Require().NoError(err)
	return raw
}

func (s *ListenerSuite) TestDirectOpusReaderDecodesFramesAndPreservesPTS() {
	src := &rawRTPSource{packets: [][]byte{
		s.encodeOpusRTP(10, 9600, 440),
		s.encodeOpusRTP(11, 9600+960, 440),
		s.encodeOpusRTP(12, 9600+1920, 440),
	}}
	quality := newMediaQuality()
	stream := quality.inbound(src, opusSampleRate)
	reader, err := newOpusFrameReader(stream, opusSampleRate)
	s.Require().NoError(err)
	defer reader.Close()

	var pts []time.Duration
	for {
		frame, err := reader.readFrame()
		if err == io.EOF {
			break
		}
		s.Require().NoError(err)
		s.Equal(inboundFrameSamples, len(frame.samples))
		s.Equal(opusFrameDuration, frame.duration)
		pts = append(pts, frame.pts)
	}
	s.Equal([]time.Duration{0, 20 * time.Millisecond, 40 * time.Millisecond}, pts)
}

func (s *ListenerSuite) TestDirectOpusReaderDropsDuplicateAndLatePackets() {
	p1 := s.encodeOpusRTP(100, 1000, 440)
	p2 := s.encodeOpusRTP(101, 1000+960, 440)
	late := s.encodeOpusRTP(99, 1000-960, 440)
	src := &rawRTPSource{packets: [][]byte{p1, p1, late, p2}}

	quality := newMediaQuality()
	stream := quality.inbound(src, opusSampleRate)
	reader, err := newOpusFrameReader(stream, opusSampleRate)
	s.Require().NoError(err)
	defer reader.Close()

	var pts []time.Duration
	for {
		frame, err := reader.readFrame()
		if err == io.EOF {
			break
		}
		s.Require().NoError(err)
		pts = append(pts, frame.pts)
	}
	s.Equal([]time.Duration{0, 20 * time.Millisecond}, pts)
}

func (s *ListenerSuite) TestDirectOpusReaderConcealsPacketLossGap() {
	src := &rawRTPSource{packets: [][]byte{
		s.encodeOpusRTP(1, 0, 440),
		// seq 2 and 3 lost
		s.encodeOpusRTP(4, 3*960, 440),
	}}
	quality := newMediaQuality()
	stream := quality.inbound(src, opusSampleRate)
	reader, err := newOpusFrameReader(stream, opusSampleRate)
	s.Require().NoError(err)
	defer reader.Close()

	var pts []time.Duration
	for {
		frame, err := reader.readFrame()
		if err == io.EOF {
			break
		}
		s.Require().NoError(err)
		s.Equal(inboundFrameSamples, len(frame.samples))
		pts = append(pts, frame.pts)
	}
	s.Equal([]time.Duration{
		0,
		20 * time.Millisecond,
		40 * time.Millisecond,
		60 * time.Millisecond,
	}, pts)
}

// encodeOpusStream encodes count contiguous 20 ms frames using one stateful encoder so an
// independent decode can be compared sample-for-sample against opusFrameReader.
func (s *ListenerSuite) encodeOpusStream(startSeq uint16, startTS uint32, count int) [][]byte {
	s.T().Helper()
	enc, err := gopus.NewEncoder(gopus.EncoderConfig{
		SampleRate:  stt.SampleRate,
		Channels:    1,
		Application: gopus.ApplicationVoIP,
	})
	s.Require().NoError(err)

	packets := make([][]byte, 0, count)
	pcm := make([]int16, inboundFrameSamples)
	payload := make([]byte, maxOpusPacketBytes)
	for i := range count {
		freq := 300.0 + float64(i)*15.0
		for j := range pcm {
			pcm[j] = int16(0.3 * math.MaxInt16 * math.Sin(2*math.Pi*freq*float64(j)/stt.SampleRate))
		}
		n, err := enc.EncodeInt16(pcm, payload)
		s.Require().NoError(err)
		pkt := rtp.Packet{
			Header: rtp.Header{
				Version:        2,
				PayloadType:    111,
				SequenceNumber: startSeq + uint16(i),
				Timestamp:      startTS + uint32(i)*960,
				SSRC:           42,
			},
			Payload: append([]byte(nil), payload[:n]...),
		}
		raw, err := pkt.Marshal()
		s.Require().NoError(err)
		packets = append(packets, raw)
	}
	return packets
}

func (s *ListenerSuite) decodeIndependent(packets [][]byte) [][]int16 {
	s.T().Helper()
	dec, err := gopus.NewDecoder(gopus.DefaultDecoderConfig(stt.SampleRate, 1))
	s.Require().NoError(err)
	buf := make([]int16, maxInboundOpusSamples)
	out := make([][]int16, 0, len(packets))
	for _, raw := range packets {
		var pkt rtp.Packet
		s.Require().NoError(pkt.Unmarshal(raw))
		n, err := dec.DecodeInt16(pkt.Payload, buf)
		s.Require().NoError(err)
		frame := make([]int16, n)
		copy(frame, buf[:n])
		out = append(out, frame)
	}
	return out
}

func (s *ListenerSuite) drainOpusReader(src *rawRTPSource) ([][]int16, []time.Duration) {
	s.T().Helper()
	quality := newMediaQuality()
	stream := quality.inbound(src, opusSampleRate)
	reader, err := newOpusFrameReader(stream, opusSampleRate)
	s.Require().NoError(err)
	defer reader.Close()

	var frames [][]int16
	var pts []time.Duration
	for {
		frame, err := reader.readFrame()
		if err == io.EOF {
			break
		}
		s.Require().NoError(err)
		copied := make([]int16, len(frame.samples))
		copy(copied, frame.samples)
		frames = append(frames, copied)
		pts = append(pts, frame.pts)
	}
	return frames, pts
}

func (s *ListenerSuite) TestRecoveredBurstPreservesEveryFrame() {
	packets := s.encodeOpusStream(100, 9600, 40)
	want := s.decodeIndependent(packets)

	got, pts := s.drainOpusReader(&rawRTPSource{packets: packets})
	s.Require().Len(got, 40)
	for i := range 40 {
		s.Equal(time.Duration(i)*opusFrameDuration, pts[i])
		s.Equal(want[i], got[i], "frame %d must match paced independent decode", i)
	}
}

func (s *ListenerSuite) TestReorderedBurstBeforePLC() {
	ordered := s.encodeOpusStream(100, 9600, 4)
	want := s.decodeIndependent(ordered)
	reordered := [][]byte{ordered[0], ordered[2], ordered[1], ordered[3]}

	got, pts := s.drainOpusReader(&rawRTPSource{packets: reordered})
	s.Require().Len(got, 4)
	s.Equal([]time.Duration{
		0,
		20 * time.Millisecond,
		40 * time.Millisecond,
		60 * time.Millisecond,
	}, pts)
	for i := range 4 {
		s.Equal(want[i], got[i], "reordered frame %d must decode in sequence without PLC", i)
	}
}

type deadlineRTPSource struct {
	mu       sync.Mutex
	ch       chan []byte
	deadline time.Time
	cleared  bool
}

func (d *deadlineRTPSource) SetReadDeadline(t time.Time) error {
	d.mu.Lock()
	d.deadline = t
	if t.IsZero() {
		d.cleared = true
	}
	d.mu.Unlock()
	return nil
}

func (d *deadlineRTPSource) Read(b []byte) (int, interceptor.Attributes, error) {
	d.mu.Lock()
	dl := d.deadline
	d.mu.Unlock()

	if dl.IsZero() {
		raw, ok := <-d.ch
		if !ok {
			return 0, nil, io.EOF
		}
		return copy(b, raw), nil, nil
	}
	wait := time.Until(dl)
	if wait <= 0 {
		return 0, nil, os.ErrDeadlineExceeded
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case raw, ok := <-d.ch:
		if !ok {
			return 0, nil, io.EOF
		}
		return copy(b, raw), nil, nil
	case <-timer.C:
		return 0, nil, os.ErrDeadlineExceeded
	}
}

func (d *deadlineRTPSource) ReadRTP() (*rtp.Packet, interceptor.Attributes, error) {
	buf := make([]byte, inboundRTPBufferBytes)
	n, attr, err := d.Read(buf)
	if err != nil {
		return nil, attr, err
	}
	var pkt rtp.Packet
	if err := pkt.Unmarshal(buf[:n]); err != nil {
		return nil, nil, err
	}
	return &pkt, attr, nil
}

func (s *ListenerSuite) TestTrueGapDrainsBeforeEOF() {
	ordered := s.encodeOpusStream(100, 9600, 4)
	// seq 101 genuinely lost; 102 and 103 must drain before EOF.
	src := &rawRTPSource{packets: [][]byte{ordered[0], ordered[2], ordered[3]}}
	got, pts := s.drainOpusReader(src)
	s.Require().Len(got, 4)
	s.Equal([]time.Duration{
		0,
		20 * time.Millisecond,
		40 * time.Millisecond,
		60 * time.Millisecond,
	}, pts)

	// On a live source with deadline support, a missing packet times out after ~40 ms and clears the deadline.
	live := &deadlineRTPSource{ch: make(chan []byte, 4)}
	live.ch <- ordered[0]
	live.ch <- ordered[2]
	quality := newMediaQuality()
	stream := quality.inbound(live, opusSampleRate)
	reader, err := newOpusFrameReader(stream, opusSampleRate)
	s.Require().NoError(err)
	defer reader.Close()

	f0, err := reader.readFrame()
	s.Require().NoError(err)
	s.Equal(time.Duration(0), f0.pts)

	f1, err := reader.readFrame()
	s.Require().NoError(err)
	s.Equal(20*time.Millisecond, f1.pts)

	f2, err := reader.readFrame()
	s.Require().NoError(err)
	s.Equal(40*time.Millisecond, f2.pts)

	live.mu.Lock()
	s.True(live.cleared, "lookahead must clear read deadline on exit")
	live.mu.Unlock()
	close(live.ch)
}

func (s *ListenerSuite) TestSequenceAndTimestampWrap() {
	startSeq := uint16(65534)
	startTS := uint32(0xFFFFF880) // wraps across 0 on the 3rd packet
	packets := s.encodeOpusStream(startSeq, startTS, 4)
	want := s.decodeIndependent(packets)

	got, pts := s.drainOpusReader(&rawRTPSource{packets: packets})
	s.Require().Len(got, 4)
	s.Equal([]time.Duration{
		0,
		20 * time.Millisecond,
		40 * time.Millisecond,
		60 * time.Millisecond,
	}, pts)
	for i := range 4 {
		s.Equal(want[i], got[i])
	}
}

func (s *ListenerSuite) TestRestartDoesNotConcealThousands() {
	before := s.encodeOpusStream(10, 9600, 3)
	// Jump ahead by rtpMaxDropout (3000) with a completely unrelated timestamp origin.
	after := s.encodeOpusStream(12+rtpMaxDropout, 0x80000000, 2)
	packets := append(before, after...)

	got, pts := s.drainOpusReader(&rawRTPSource{packets: packets})
	s.Require().Len(got, 5, "restart must reset without synthesizing thousands of PLC frames")
	s.Equal([]time.Duration{
		0,
		20 * time.Millisecond,
		40 * time.Millisecond,
		60 * time.Millisecond,
		80 * time.Millisecond,
	}, pts, "PTS must rebase at the end of the last decoded frame")
}

func (s *ListenerSuite) TestDTXDoesNotInsertPLC() {
	p1 := s.encodeOpusRTP(1, 0, 440)
	// Contiguous seq 2 after 1 second of DTX silence (48000 ticks + 960).
	p2 := s.encodeOpusRTP(2, 48000+960, 440)
	p3 := s.encodeOpusRTP(3, 48000+1920, 440)

	got, pts := s.drainOpusReader(&rawRTPSource{packets: [][]byte{p1, p2, p3}})
	s.Require().Len(got, 3, "DTX timestamp jump with contiguous seq must not insert PLC")
	s.Equal([]time.Duration{
		0,
		1020 * time.Millisecond,
		1040 * time.Millisecond,
	}, pts)
}

func (s *ListenerSuite) TestMalformedFrameUsesItsOwnPTS() {
	p1 := s.encodeOpusRTP(1, 0, 440)
	badPkt := rtp.Packet{
		Header: rtp.Header{
			Version:        2,
			PayloadType:    111,
			SequenceNumber: 2,
			Timestamp:      960,
			SSRC:           42,
		},
		Payload: []byte{0x03, 0xff},
	}
	p2, err := badPkt.Marshal()
	s.Require().NoError(err)
	p3 := s.encodeOpusRTP(3, 1920, 440)

	got, pts := s.drainOpusReader(&rawRTPSource{packets: [][]byte{p1, p2, p3}})
	s.Require().Len(got, 3)
	s.Equal([]time.Duration{
		0,
		20 * time.Millisecond,
		40 * time.Millisecond,
	}, pts, "malformed packet PLC must use its own slot PTS")
}

// scriptedDeadlineSource delivers packets and advances a deterministic clock, recording every
// non-zero read deadline requested by opusFrameReader.
type scriptedDeadlineSource struct {
	now       *time.Time
	steps     []func() ([]byte, error)
	index     int
	deadlines []time.Time
	deadline  time.Time
}

func (s *scriptedDeadlineSource) SetReadDeadline(t time.Time) error {
	s.deadline = t
	if !t.IsZero() {
		s.deadlines = append(s.deadlines, t)
	}
	return nil
}

func (s *scriptedDeadlineSource) Read(b []byte) (int, interceptor.Attributes, error) {
	if s.index >= len(s.steps) {
		return 0, nil, io.EOF
	}
	raw, err := s.steps[s.index]()
	s.index++
	if err != nil {
		return 0, nil, err
	}
	return copy(b, raw), nil, nil
}

func (s *scriptedDeadlineSource) ReadRTP() (*rtp.Packet, interceptor.Attributes, error) {
	buf := make([]byte, inboundRTPBufferBytes)
	n, attr, err := s.Read(buf)
	if err != nil {
		return nil, attr, err
	}
	var pkt rtp.Packet
	if err := pkt.Unmarshal(buf[:n]); err != nil {
		return nil, nil, err
	}
	return &pkt, attr, nil
}

func (s *ListenerSuite) TestGapDeadlineDoesNotRestartOnPartialRecovery() {
	ordered := s.encodeOpusStream(100, 9600, 4) // 100, 101, 102, 103
	t0 := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	now := t0

	src := &scriptedDeadlineSource{now: &now}
	src.steps = []func() ([]byte, error){
		func() ([]byte, error) { return ordered[0], nil }, // seq 100 at t0
		func() ([]byte, error) { return ordered[3], nil }, // seq 103 at t0 -> opens gap, deadline = t0+40ms
		func() ([]byte, error) {
			now = now.Add(28 * time.Millisecond) // partial fill at t0+28ms: seq 101 arrives, 102 still missing
			return ordered[1], nil
		},
		func() ([]byte, error) {
			now = t0.Add(reorderMaxWait) // original 40ms deadline expires
			return nil, os.ErrDeadlineExceeded
		},
	}

	quality := newMediaQuality()
	stream := quality.inbound(src, opusSampleRate)
	reader, err := newOpusFrameReader(stream, opusSampleRate)
	s.Require().NoError(err)
	reader.now = func() time.Time { return now }
	defer reader.Close()

	var pts []time.Duration
	for range 4 {
		frame, err := reader.readFrame()
		s.Require().NoError(err)
		pts = append(pts, frame.pts)
	}
	s.Equal([]time.Duration{
		0,
		20 * time.Millisecond,
		40 * time.Millisecond,
		60 * time.Millisecond,
	}, pts)
	s.Require().Len(src.deadlines, 2, "second wait must reuse the original hole deadline")
	wantDeadline := t0.Add(reorderMaxWait)
	s.Equal(wantDeadline, src.deadlines[0])
	s.Equal(wantDeadline, src.deadlines[1], "partial recovery must not restart the 40 ms gap deadline")
}

func (s *ListenerSuite) TestSingleStrayJumpDoesNotRebaseStream() {
	ordinary := s.encodeOpusStream(10, 9600, 8) // seq 10..17
	want := s.decodeIndependent(ordinary)
	stray := s.encodeOpusRTP(5000, 0x40000000, 880)

	packets := make([][]byte, 0, 9)
	packets = append(packets, ordinary[:4]...)
	packets = append(packets, stray)
	packets = append(packets, ordinary[4:]...)

	quality := newMediaQuality()
	stream := quality.inbound(&rawRTPSource{packets: packets}, opusSampleRate)
	quality.listening(stream)
	reader, err := newOpusFrameReader(stream, opusSampleRate)
	s.Require().NoError(err)
	defer reader.Close()

	var got [][]int16
	var pts []time.Duration
	for {
		frame, err := reader.readFrame()
		if err == io.EOF {
			break
		}
		s.Require().NoError(err)
		stream.decoded()
		copied := make([]int16, len(frame.samples))
		copy(copied, frame.samples)
		got = append(got, copied)
		pts = append(pts, frame.pts)
	}
	quality.stopped(stream)

	s.Require().Len(got, 8, "a single stray sequence discontinuity must not discard ordinary frames")
	for i := range 8 {
		s.Equal(time.Duration(i)*opusFrameDuration, pts[i])
		s.Equal(want[i], got[i])
	}
	summary := quality.summary(nil)
	s.InDelta(0, *summary.inboundLoss, 1e-9)
	s.InDelta(0, *summary.concealed, 1e-9)
}

func (s *ListenerSuite) TestExtendedTimestampTimelineSurvives24hWrap() {
	// Step 0x40000000 ticks (~6h 12m 49.6s at 48 kHz) four times to cross 2^32 (~24h 51m 18.5s),
	// then one more 20 ms frame (960 ticks).
	const quarterWrap = uint32(0x40000000)
	packets := [][]byte{
		s.encodeOpusRTP(1, 0, 440),
		s.encodeOpusRTP(2, quarterWrap, 440),
		s.encodeOpusRTP(3, 2*quarterWrap, 440),
		s.encodeOpusRTP(4, 3*quarterWrap, 440),
		s.encodeOpusRTP(5, 0, 440), // wrapped past 2^32
		s.encodeOpusRTP(6, 960, 440),
	}

	_, pts := s.drainOpusReader(&rawRTPSource{packets: packets})
	s.Require().Len(pts, 6)
	fullWrap := ticksToDuration(1<<32, opusSampleRate)
	s.Equal(time.Duration(0), pts[0])
	s.Equal(fullWrap, pts[4], "PTS after 2^32 ticks must not wrap back to 0")
	s.Equal(fullWrap+opusFrameDuration, pts[5])
}

func BenchmarkOpusFrameReader(b *testing.B) {
	enc, err := gopus.NewEncoder(gopus.EncoderConfig{
		SampleRate:  stt.SampleRate,
		Channels:    1,
		Application: gopus.ApplicationVoIP,
	})
	if err != nil {
		b.Fatal(err)
	}
	pcm := make([]int16, inboundFrameSamples)
	for i := range pcm {
		pcm[i] = int16(0.3 * math.MaxInt16 * math.Sin(2*math.Pi*440*float64(i)/stt.SampleRate))
	}
	payload := make([]byte, maxOpusPacketBytes)
	n, err := enc.EncodeInt16(pcm, payload)
	if err != nil {
		b.Fatal(err)
	}
	pkt := rtp.Packet{
		Header:  rtp.Header{Version: 2, PayloadType: 111, SequenceNumber: 1, Timestamp: 960, SSRC: 1},
		Payload: payload[:n],
	}
	raw, err := pkt.Marshal()
	if err != nil {
		b.Fatal(err)
	}

	var seq uint16
	src := &seqLoopingRTPSource{raw: raw, seq: &seq}
	quality := newMediaQuality()
	stream := quality.inbound(src, opusSampleRate)
	reader, err := newOpusFrameReader(stream, opusSampleRate)
	if err != nil {
		b.Fatal(err)
	}
	defer reader.Close()

	b.ReportAllocs()
	for b.Loop() {
		if _, err := reader.readFrame(); err != nil {
			b.Fatal(err)
		}
	}
}

type seqLoopingRTPSource struct {
	raw []byte
	seq *uint16
}

func (l *seqLoopingRTPSource) Read(b []byte) (int, interceptor.Attributes, error) {
	n := copy(b, l.raw)
	*l.seq++
	b[2] = byte(*l.seq >> 8)
	b[3] = byte(*l.seq)
	return n, nil, nil
}

func (l *seqLoopingRTPSource) ReadRTP() (*rtp.Packet, interceptor.Attributes, error) {
	b := make([]byte, 1460)
	n, attr, err := l.Read(b)
	if err != nil {
		return nil, nil, err
	}
	pkt := &rtp.Packet{}
	if err := pkt.Unmarshal(b[:n]); err != nil {
		return nil, nil, err
	}
	return pkt, attr, nil
}
