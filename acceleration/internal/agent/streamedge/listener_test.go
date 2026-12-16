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
	s.Equal([]time.Duration{0, 20 * time.Millisecond, 40 * time.Millisecond, 60 * time.Millisecond}, pts)
}

func readRTPFrom(read func([]byte) (int, interceptor.Attributes, error)) (*rtp.Packet, interceptor.Attributes, error) {
	buf := make([]byte, inboundRTPBufferBytes)
	n, attr, err := read(buf)
	if err != nil {
		return nil, attr, err
	}
	var pkt rtp.Packet
	if err := pkt.Unmarshal(buf[:n]); err != nil {
		return nil, nil, err
	}
	return &pkt, attr, nil
}

// encodeOpusRTPStream encodes count contiguous 20 ms frames with unique per-frame tones and
// returns both the marshaled RTP packets and their independently decoded PCM reference.
func encodeOpusRTPStream(t testing.TB, startSeq uint16, startTS uint32, count int, baseHz float64) ([][]byte, [][]int16) {
	t.Helper()
	enc, err := gopus.NewEncoder(gopus.EncoderConfig{SampleRate: stt.SampleRate, Channels: 1, Application: gopus.ApplicationVoIP})
	if err != nil {
		t.Fatal(err)
	}
	dec, err := gopus.NewDecoder(gopus.DefaultDecoderConfig(stt.SampleRate, 1))
	if err != nil {
		t.Fatal(err)
	}
	packets, decoded := make([][]byte, 0, count), make([][]int16, 0, count)
	pcm, decBuf, payload := make([]int16, inboundFrameSamples), make([]int16, maxInboundOpusSamples), make([]byte, maxOpusPacketBytes)
	for i := range count {
		freq := baseHz + float64(i)*15.0
		for j := range pcm {
			pcm[j] = int16(0.3 * math.MaxInt16 * math.Sin(2*math.Pi*freq*float64(j)/stt.SampleRate))
		}
		n, err := enc.EncodeInt16(pcm, payload)
		if err != nil {
			t.Fatal(err)
		}
		p := append([]byte(nil), payload[:n]...)
		raw, err := (&rtp.Packet{
			Header:  rtp.Header{Version: 2, PayloadType: 111, SequenceNumber: startSeq + uint16(i), Timestamp: startTS + uint32(i)*960, SSRC: 42},
			Payload: p,
		}).Marshal()
		if err != nil {
			t.Fatal(err)
		}
		packets = append(packets, raw)
		dn, err := dec.DecodeInt16(p, decBuf)
		if err != nil {
			t.Fatal(err)
		}
		decoded = append(decoded, append([]int16(nil), decBuf[:dn]...))
	}
	return packets, decoded
}

// liveRTPSource is a channel-backed RTPSource supporting SetReadDeadline and immediate wakeup.
type liveRTPSource struct {
	mu       sync.Mutex
	ch       chan []byte
	wake     chan struct{}
	deadline time.Time
	cleared  bool
}

func newLiveRTPSource() *liveRTPSource {
	return &liveRTPSource{ch: make(chan []byte, 4), wake: make(chan struct{}, 1)}
}

func (l *liveRTPSource) SetReadDeadline(t time.Time) error {
	l.mu.Lock()
	l.deadline = t
	if t.IsZero() {
		l.cleared = true
	}
	l.mu.Unlock()
	select {
	case l.wake <- struct{}{}:
	default:
	}
	return nil
}

func (l *liveRTPSource) Read(b []byte) (int, interceptor.Attributes, error) {
	for {
		l.mu.Lock()
		dl := l.deadline
		l.mu.Unlock()
		var timerC <-chan time.Time
		if !dl.IsZero() {
			wait := time.Until(dl)
			if wait <= 0 {
				return 0, nil, os.ErrDeadlineExceeded
			}
			timer := time.NewTimer(wait)
			defer timer.Stop()
			timerC = timer.C
		}
		select {
		case raw, ok := <-l.ch:
			if !ok {
				return 0, nil, io.EOF
			}
			return copy(b, raw), nil, nil
		case <-timerC:
			return 0, nil, os.ErrDeadlineExceeded
		case <-l.wake:
		}
	}
}

func (l *liveRTPSource) ReadRTP() (*rtp.Packet, interceptor.Attributes, error) {
	return readRTPFrom(l.Read)
}

func (s *ListenerSuite) drainOpusReader(src *rawRTPSource) ([][]int16, []time.Duration) {
	s.T().Helper()
	stream := newMediaQuality().inbound(src, opusSampleRate)
	reader, err := newOpusFrameReader(stream, opusSampleRate)
	s.Require().NoError(err)
	defer reader.Close()
	var frames [][]int16
	var pts []time.Duration
	for {
		frame, err := reader.readFrame()
		if err == io.EOF {
			return frames, pts
		}
		s.Require().NoError(err)
		frames = append(frames, append([]int16(nil), frame.samples...))
		pts = append(pts, frame.pts)
	}
}

func (s *ListenerSuite) TestRecoveredBurstPreservesEveryFrame() {
	packets, want := encodeOpusRTPStream(s.T(), 100, 9600, 40, 300)
	got, pts := s.drainOpusReader(&rawRTPSource{packets: packets})
	s.Require().Len(got, 40)
	for i := range 40 {
		s.Equal(time.Duration(i)*opusFrameDuration, pts[i])
		s.Equal(want[i], got[i])
	}
}

func (s *ListenerSuite) TestReorderedBurstBeforePLC() {
	ordered, want := encodeOpusRTPStream(s.T(), 100, 9600, 4, 300)
	got, pts := s.drainOpusReader(&rawRTPSource{packets: [][]byte{ordered[0], ordered[2], ordered[1], ordered[3]}})
	s.Equal([]time.Duration{0, 20 * time.Millisecond, 40 * time.Millisecond, 60 * time.Millisecond}, pts)
	s.Equal(want, got)
}

func (s *ListenerSuite) TestTrueGapDrainsBeforeEOF() {
	ordered, _ := encodeOpusRTPStream(s.T(), 100, 9600, 4, 300)
	_, pts := s.drainOpusReader(&rawRTPSource{packets: [][]byte{ordered[0], ordered[2], ordered[3]}})
	s.Equal([]time.Duration{0, 20 * time.Millisecond, 40 * time.Millisecond, 60 * time.Millisecond}, pts)

	live := newLiveRTPSource()
	defer close(live.ch)
	live.ch <- ordered[0]
	live.ch <- ordered[2]
	reader, err := newOpusFrameReader(newMediaQuality().inbound(live, opusSampleRate), opusSampleRate)
	s.Require().NoError(err)
	defer reader.Close()

	for i := range 3 {
		f, err := reader.readFrame()
		s.Require().NoError(err)
		s.Equal(time.Duration(i)*opusFrameDuration, f.pts)
	}
	live.mu.Lock()
	s.True(live.cleared, "lookahead must clear read deadline on exit")
	live.mu.Unlock()
}

func (s *ListenerSuite) TestSequenceAndTimestampWrap() {
	packets, want := encodeOpusRTPStream(s.T(), 65534, 0xFFFFF880, 4, 300)
	got, pts := s.drainOpusReader(&rawRTPSource{packets: packets})
	s.Equal([]time.Duration{0, 20 * time.Millisecond, 40 * time.Millisecond, 60 * time.Millisecond}, pts)
	s.Equal(want, got)
}

func (s *ListenerSuite) TestRestartDoesNotConcealThousands() {
	before, _ := encodeOpusRTPStream(s.T(), 10, 9600, 3, 300)
	after, _ := encodeOpusRTPStream(s.T(), 12+rtpMaxDropout, 0x80000000, 2, 300)
	_, pts := s.drainOpusReader(&rawRTPSource{packets: append(before, after...)})
	s.Equal([]time.Duration{0, 20 * time.Millisecond, 40 * time.Millisecond, 60 * time.Millisecond, 80 * time.Millisecond}, pts)
}

func (s *ListenerSuite) TestDTXDoesNotInsertPLC() {
	_, pts := s.drainOpusReader(&rawRTPSource{packets: [][]byte{
		s.encodeOpusRTP(1, 0, 440),
		s.encodeOpusRTP(2, 48000+960, 440),
		s.encodeOpusRTP(3, 48000+1920, 440),
	}})
	s.Equal([]time.Duration{0, 1020 * time.Millisecond, 1040 * time.Millisecond}, pts)
}

func (s *ListenerSuite) TestMalformedFrameUsesItsOwnPTS() {
	bad, err := (&rtp.Packet{
		Header:  rtp.Header{Version: 2, PayloadType: 111, SequenceNumber: 2, Timestamp: 960, SSRC: 42},
		Payload: []byte{0x03, 0xff},
	}).Marshal()
	s.Require().NoError(err)
	_, pts := s.drainOpusReader(&rawRTPSource{packets: [][]byte{
		s.encodeOpusRTP(1, 0, 440), bad, s.encodeOpusRTP(3, 1920, 440),
	}})
	s.Equal([]time.Duration{0, 20 * time.Millisecond, 40 * time.Millisecond}, pts)
}

type scriptedDeadlineSource struct {
	steps     []func() ([]byte, error)
	index     int
	deadlines []time.Time
}

func (s *scriptedDeadlineSource) SetReadDeadline(t time.Time) error {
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
	return readRTPFrom(s.Read)
}

func (s *ListenerSuite) TestGapDeadlineDoesNotRestartOnPartialRecovery() {
	ordered, _ := encodeOpusRTPStream(s.T(), 100, 9600, 4, 300)
	t0 := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	now := t0
	src := &scriptedDeadlineSource{steps: []func() ([]byte, error){
		func() ([]byte, error) { return ordered[0], nil },
		func() ([]byte, error) { return ordered[3], nil },
		func() ([]byte, error) { now = now.Add(28 * time.Millisecond); return ordered[1], nil },
		func() ([]byte, error) { now = t0.Add(reorderMaxWait); return nil, os.ErrDeadlineExceeded },
	}}
	reader, err := newOpusFrameReader(newMediaQuality().inbound(src, opusSampleRate), opusSampleRate)
	s.Require().NoError(err)
	reader.now = func() time.Time { return now }
	defer reader.Close()

	var pts []time.Duration
	for range 4 {
		frame, err := reader.readFrame()
		s.Require().NoError(err)
		pts = append(pts, frame.pts)
	}
	s.Equal([]time.Duration{0, 20 * time.Millisecond, 40 * time.Millisecond, 60 * time.Millisecond}, pts)
	want := t0.Add(reorderMaxWait)
	s.Equal([]time.Time{want, want}, src.deadlines, "partial recovery must not restart the 40 ms gap deadline")
}

func (s *ListenerSuite) TestSingleStrayJumpDoesNotRebaseStream() {
	ordinary, want := encodeOpusRTPStream(s.T(), 10, 9600, 8, 300)
	packets := append(append(append([][]byte(nil), ordinary[:4]...), s.encodeOpusRTP(5000, 0x40000000, 880)), ordinary[4:]...)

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
		got = append(got, append([]int16(nil), frame.samples...))
		pts = append(pts, frame.pts)
	}
	quality.stopped(stream)

	s.Equal(want, got)
	for i := range 8 {
		s.Equal(time.Duration(i)*opusFrameDuration, pts[i])
	}
	summary := quality.summary(nil)
	s.InDelta(0, *summary.inboundLoss, 1e-9)
	s.InDelta(0, *summary.concealed, 1e-9)
}

func (s *ListenerSuite) TestExtendedTimestampTimelineSurvives24hWrap() {
	const q = uint32(0x40000000)
	_, pts := s.drainOpusReader(&rawRTPSource{packets: [][]byte{
		s.encodeOpusRTP(1, 0, 440), s.encodeOpusRTP(2, q, 440),
		s.encodeOpusRTP(3, 2*q, 440), s.encodeOpusRTP(4, 3*q, 440),
		s.encodeOpusRTP(5, 0, 440), s.encodeOpusRTP(6, 960, 440),
	}})
	fullWrap := ticksToDuration(1<<32, opusSampleRate)
	s.Require().Len(pts, 6)
	s.Equal(time.Duration(0), pts[0])
	s.Equal(fullWrap, pts[4])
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

func (s *ListenerSuite) TestQueuedDuplicatesCannotExtendTheGapDeadline() {
	ordered, _ := encodeOpusRTPStream(s.T(), 100, 9600, 3, 300)
	now := time.Unix(1, 0)
	src := &scriptedDeadlineSource{steps: []func() ([]byte, error){
		func() ([]byte, error) { return ordered[0], nil },
		func() ([]byte, error) { return ordered[2], nil },
		func() ([]byte, error) { now = now.Add(reorderMaxWait); return ordered[2], nil },
		func() ([]byte, error) { return ordered[1], nil },
	}}
	reader, err := newOpusFrameReader(newMediaQuality().inbound(src, opusSampleRate), opusSampleRate)
	s.Require().NoError(err)
	defer reader.Close()
	reader.now = func() time.Time { return now }
	for _, kind := range []frameKind{framePrimary, frameConcealed, framePrimary} {
		frame, err := reader.readFrame()
		s.Require().NoError(err)
		s.Equal(kind, frame.kind)
	}
	_, err = reader.readFrame()
	s.ErrorIs(err, io.EOF)
}

func (s *ListenerSuite) TestTwoConsecutivePacketsConfirmABackwardRestartDuringAHole() {
	before, _ := encodeOpusRTPStream(s.T(), 18000, 9600, 3, 300)
	after, _ := encodeOpusRTPStream(s.T(), 100, 0x80000000, 3, 300)
	src := &scriptedDeadlineSource{}
	for _, pkt := range [][]byte{before[0], before[2], after[0], after[1], after[2]} {
		src.steps = append(src.steps, func() ([]byte, error) { return pkt, nil })
	}
	reader, err := newOpusFrameReader(newMediaQuality().inbound(src, opusSampleRate), opusSampleRate)
	s.Require().NoError(err)
	defer reader.Close()
	for i := range 4 {
		frame, err := reader.readFrame()
		s.Require().NoError(err)
		s.Equal(framePrimary, frame.kind)
		s.Equal(time.Duration(i)*opusFrameDuration, frame.pts)
	}
	_, err = reader.readFrame()
	s.ErrorIs(err, io.EOF)
}
