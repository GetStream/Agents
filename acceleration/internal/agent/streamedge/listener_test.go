package streamedge

import (
	"io"
	"math"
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
