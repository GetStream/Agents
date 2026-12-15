package streamedge

import (
	"math"
	"time"

	webrtcaudio "github.com/GetStream/getstream-go-webrtc/audio"
	"github.com/GetStream/getstream-go-webrtc/audio/opus"
	audiortc "github.com/GetStream/getstream-go-webrtc/audio/rtc"
	sfu_models "github.com/GetStream/protocol/protobuf/video/sfu/models"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/thesyncim/gopus"

	"github.com/GetStream/Vision-Agents/acceleration/internal/audio"
	"github.com/GetStream/Vision-Agents/acceleration/internal/echocancel"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
)

// timelineCall is 12 s of the agent talking to a sip- caller whose phone sends a packet every
// 20 ms of what it heard of the agent, 300 ms late, as stamp says: stamp is given each packet's
// number and the packet, with the timestamp and payload a phone would send, to change, and
// says whether the phone sends it. A packet not sent takes no sequence number, as one a phone
// in DTX leaves out. It returns what the phone heard and what the edge handed the agent of it,
// 20 ms for each packet sent.
func (s *EchoSuite) timelineCall(stamp func(i int, packet *rtp.Packet) bool) (heard, handed []int16) {
	edge := s.sipEdge()
	s.T().Cleanup(func() { _ = edge.speaker.Close() })
	edge.report(&sfu_models.Participant{UserId: "sip-1", SessionId: "sip-1-session"}, true)
	encoder, err := opus.NewEncoder(opus.Config{SampleRate: echocancel.SampleRate, FrameDuration: opusFrameDuration,
		Application: opus.ApplicationVoIP})
	s.Require().NoError(err)
	track := make(packets, 4)
	s.T().Cleanup(func() { close(track) })
	reader, err := audiortc.NewRTPReader(track, webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus,
		ClockRate: opusSampleRate, Channels: 2}, audiortc.ReaderConfig{Opus: opus.Config{SampleRate: stt.SampleRate}})
	s.Require().NoError(err)
	go edge.hear(reader, edge.quality.inbound(track, opusSampleRate),
		stt.Participant{ID: "sip-1-session", UserID: "sip-1"}, make(chan struct{}))

	decoder, err := gopus.NewDecoder(gopus.DefaultDecoderConfig(echocancel.SampleRate, 1))
	s.Require().NoError(err)
	phone := newPhone()
	at, pause := 0, 0
	var seq uint16
	frame := make([]int16, 5760)
	for i := range 12 * 50 {
		if pause > 0 {
			pause--
		} else if len(edge.speaker.frames) < 2 {
			end := min(at+s.reply.SampleRate/50, len(s.reply.Samples))
			s.Require().NoError(edge.PublishAudio(audio.PcmData{Samples: s.reply.Samples[at:end],
				SampleRate: s.reply.SampleRate, Channels: 1}))
			if at = end; at == len(s.reply.Samples) {
				at, pause = 0, 10
			}
		}
		sample, err := edge.speaker.NextSample(s.ctx)
		s.Require().NoError(err)
		played := make([]int16, echoFrameSamples)
		if sample.Data != nil {
			n, err := decoder.DecodeInt16(sample.Data, frame)
			s.Require().NoError(err)
			copy(played, frame[:n])
		}
		back := phone.back(played)
		coded, err := encoder.Encode(webrtcaudio.FromInt16(back, echocancel.SampleRate, 1))
		s.Require().NoError(err)
		packet := &rtp.Packet{Header: rtp.Header{Version: 2, PayloadType: 111, SequenceNumber: seq,
			Timestamp: uint32(i) * 960}, Payload: coded[0]}
		if !stamp(i, packet) {
			continue
		}
		seq++
		track <- packet
		select {
		case got := <-edge.Audio():
			s.Require().Len(got.Audio.Samples, len(back), "the edge handed the agent part of a packet")
			heard = append(heard, back...)
			handed = append(handed, got.Audio.Samples...)
		case <-time.After(5 * time.Second):
			s.FailNow("the edge handed the agent nothing of a packet", "packet %d", i)
		}
	}
	return heard, handed
}

// A phone's packets are stamped from its own clock and leave it a little unevenly; the reader
// times each frame by its packet's stamp.
func (s *EchoSuite) TestPacketsStampedLateNowAndThenLeaveTheEchoCancelled() {
	heard, handed := s.timelineCall(func(i int, packet *rtp.Packet) bool {
		if i%10 == 5 {
			packet.Timestamp += 720 // 15 ms late
		}
		return true
	})

	quieter := gone(heard, handed, 5, 12)
	s.T().Logf("every 10th packet stamped 15 ms late: %.1f dB quieter from 5 s on", quieter)
	s.Greater(quieter, 60.0)
}

// The reader conceals a packet it cannot decode, and stamps the frame it makes up a frame
// before the packet's own time.
func (s *EchoSuite) TestAPacketThatCannotBeDecodedLeavesTheEchoCancelled() {
	const broken = 400
	heard, handed := s.timelineCall(func(i int, packet *rtp.Packet) bool {
		if i == broken {
			packet.Payload = []byte{0x03, 0xff}
		}
		return true
	})

	at := float64(broken) / 50
	quieter := gone(heard, handed, at, at+2)
	s.T().Logf("a packet that cannot be decoded at %.0f s: %.1f dB quieter in the 2 s after it", at, quieter)
	s.Greater(quieter, 60.0)
}

// A phone whose clock steps back, as one restarting its stream does, sends earlier stamps
// than the ones before.
func (s *EchoSuite) TestStampsThatStepBackLeaveTheEchoCancelled() {
	const back = 400
	heard, handed := s.timelineCall(func(i int, packet *rtp.Packet) bool {
		if i >= back {
			packet.Timestamp -= 2 * opusSampleRate
		}
		return true
	})

	at := float64(back) / 50
	quieter := gone(heard, handed, at, at+3)
	s.T().Logf("stamps 2 s back from %.0f s on: %.1f dB quieter in the 3 s after", at, quieter)
	s.Greater(quieter, 60.0)
}

// counted is the value of the counter the default registry holds by name.
func (s *EchoSuite) counted(name string) float64 {
	families, err := prometheus.DefaultGatherer.Gather()
	s.Require().NoError(err)
	for _, family := range families {
		if family.GetName() == name {
			return family.GetMetric()[0].GetCounter().GetValue()
		}
	}
	s.FailNow("no such counter", name)
	return 0
}

// After stamps step back, the timeline starts again from them, so a gap after that is still
// stepped over, once.
func (s *EchoSuite) TestAGapAfterStampsStepBackIsSteppedOverOnce() {
	const back, quiet = 400, 450
	stepped := s.counted("router_agent_echo_gap_frames_total")

	heard, handed := s.timelineCall(func(i int, packet *rtp.Packet) bool {
		if i >= back {
			packet.Timestamp -= 2 * opusSampleRate
		}
		return i < quiet || i >= quiet+5
	})

	s.Equal(10.0, s.counted("router_agent_echo_gap_frames_total")-stepped, "100 ms not sent is ten frames")
	at := float64(quiet-5) / 50
	quieter := gone(heard, handed, at, at+3)
	s.T().Logf("100 ms not sent after stamps stepped 2 s back: %.1f dB quieter in the 3 s after", quieter)
	// As across a gap of 100 ms anywhere (call_test.go in internal/echocancel).
	s.Greater(quieter, 30.0)
}

// sipLinearResample matches GetStream/chat/lib/video/ingress/sip/audio/resampler:
// stateless per-frame 1st-order IIR lowpass + linear interpolation between 48 kHz and 8 kHz.
func sipLinearResample(input []int16, inRate, outRate int) []int16 {
	lowPass := func(samples []int16, rate int, cutoff float64) []int16 {
		out := make([]int16, len(samples))
		norm := cutoff / float64(rate)
		alpha := 2 * math.Pi * norm / (2*math.Pi*norm + 1)
		prev := float64(samples[0])
		out[0] = samples[0]
		for i := 1; i < len(samples); i++ {
			cur := alpha*float64(samples[i]) + (1-alpha)*prev
			prev = cur
			out[i] = int16(max(math.MinInt16, min(math.MaxInt16, cur)))
		}
		return out
	}
	if outRate < inRate {
		input = lowPass(input, inRate, float64(outRate)/2)
	}
	outLen := int(math.Ceil(float64(len(input)) * float64(outRate) / float64(inRate)))
	out := make([]int16, outLen)
	ratio := float64(inRate) / float64(outRate)
	for i := range outLen {
		pos := float64(i) * ratio
		idx := int(pos)
		frac := pos - float64(idx)
		s0 := float64(input[idx])
		s1 := s0
		if idx+1 < len(input) {
			s1 = float64(input[idx+1])
		}
		v := s0 + (s1-s0)*frac
		out[i] = int16(max(math.MinInt16, min(math.MaxInt16, v)))
	}
	if outRate > inRate {
		out = lowPass(out, outRate, float64(inRate)/2)
	}
	return out
}

// Stream's SIP gateway (GetStream/chat/lib/video/ingress/sip) decodes agent Opus at 48 kHz,
// downsamples per-frame with a linear+IIR filter to 8 kHz G.711, injects low-level comfort noise
// during outbound silence, and on the inbound leg upsamples per-frame to 48 kHz stereo and
// encodes continuous 20 ms VoIP Opus at 32 kbps with DTX off.
func (s *EchoSuite) TestStreamSIPGatewayContinuousAudioAndResamplingLeavesTheEchoCancelled() {
	edge := s.sipEdge()
	s.T().Cleanup(func() { _ = edge.speaker.Close() })
	edge.report(&sfu_models.Participant{UserId: "sip-1", SessionId: "sip-1-session"}, true)

	// Inbound SIP gateway encoder: 48 kHz stereo VoIP Opus, 32 kbps, complexity 5, DTX off.
	inEnc, err := gopus.NewEncoder(gopus.EncoderConfig{SampleRate: opusSampleRate, Channels: 2,
		Application: gopus.ApplicationVoIP})
	s.Require().NoError(err)
	s.Require().NoError(inEnc.SetBitrate(32000))
	s.Require().NoError(inEnc.SetComplexity(5))

	// Outbound SIP gateway decoder: 48 kHz mono (stereo average equals mono for mono input).
	outDec, err := gopus.NewDecoder(gopus.DefaultDecoderConfig(opusSampleRate, 1))
	s.Require().NoError(err)

	track := make(packets, 4)
	s.T().Cleanup(func() { close(track) })
	reader, err := audiortc.NewRTPReader(track, webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus,
		ClockRate: opusSampleRate, Channels: 2}, audiortc.ReaderConfig{Opus: opus.Config{SampleRate: stt.SampleRate}})
	s.Require().NoError(err)
	go edge.hear(reader, edge.quality.inbound(track, opusSampleRate),
		stt.Participant{ID: "sip-1-session", UserID: "sip-1"}, make(chan struct{}))

	// 8 kHz phone echo: 300 ms late, 10 dB down, two room reflections.
	const phoneRate = 8_000
	delay8k := int(phoneDelay.Seconds() * phoneRate)
	played8k := make([]float64, delay8k+100)
	var heard, handed []int16
	dec48 := make([]int16, 5760)
	at, pause := 0, 0
	var seq uint16
	var ts uint32
	for i := range 12 * 50 {
		if pause > 0 {
			pause--
		} else if len(edge.speaker.frames) < 2 {
			end := min(at+s.reply.SampleRate/50, len(s.reply.Samples))
			s.Require().NoError(edge.PublishAudio(audio.PcmData{Samples: s.reply.Samples[at:end],
				SampleRate: s.reply.SampleRate, Channels: 1}))
			if at = end; at == len(s.reply.Samples) {
				at, pause = 0, 10
			}
		}
		sample, err := edge.speaker.NextSample(s.ctx)
		s.Require().NoError(err)

		pcm48 := make([]int16, 960)
		if sample.Data != nil {
			n, err := outDec.DecodeInt16(sample.Data, dec48)
			s.Require().NoError(err)
			copy(pcm48, dec48[:n])
		} else {
			// Outbound mixer comfort noise (amplitude 10) while agent is silent.
			for j := range pcm48 {
				pcm48[j] = int16((i+j)%21 - 10)
			}
		}
		// Outbound SIP gateway: 48 kHz -> 8 kHz linear+IIR -> G.711 u-law.
		pcm8 := sipLinearResample(pcm48, opusSampleRate, phoneRate)
		coded8, err := webrtcaudio.FromInt16(pcm8, phoneRate, 1).ToG711(webrtcaudio.MuLaw)
		s.Require().NoError(err)
		toPhone, err := webrtcaudio.FromG711(coded8, webrtcaudio.MuLaw, phoneRate, 1)
		s.Require().NoError(err)
		for _, v := range toPhone.ToInt16().Int16() {
			played8k = append(played8k, float64(v))
		}

		// Phone microphone hears echo 300 ms late, 10 dB down.
		mic8 := make([]int16, len(pcm8))
		for j := range mic8 {
			pos := len(played8k) - len(pcm8) + j - delay8k
			v := 0.3*played8k[pos] + 0.1*played8k[pos-18] - 0.05*played8k[pos-80]
			mic8[j] = int16(max(math.MinInt16, min(math.MaxInt16, math.Round(v))))
		}
		played8k = played8k[len(pcm8):]

		// Inbound SIP gateway: G.711 u-law -> 8 kHz -> 48 kHz linear+IIR -> stereo VoIP Opus 32 kbps.
		inCoded, err := webrtcaudio.FromInt16(mic8, phoneRate, 1).ToG711(webrtcaudio.MuLaw)
		s.Require().NoError(err)
		inPCM8, err := webrtcaudio.FromG711(inCoded, webrtcaudio.MuLaw, phoneRate, 1)
		s.Require().NoError(err)
		up48 := sipLinearResample(inPCM8.ToInt16().Int16(), phoneRate, opusSampleRate)
		stereo48 := make([]int16, len(up48)*2)
		for j, v := range up48 {
			stereo48[j*2], stereo48[j*2+1] = v, v
		}
		opusPkt, err := inEnc.EncodeInt16Slice(stereo48)
		s.Require().NoError(err)

		track <- &rtp.Packet{Header: rtp.Header{Version: 2, PayloadType: 111, SequenceNumber: seq,
			Timestamp: ts}, Payload: opusPkt}
		seq++
		ts += 960

		// Uncleaned reference at 16 kHz (downsample up48 by 3).
		ref16 := make([]int16, echoFrameSamples)
		for j := range ref16 {
			ref16[j] = up48[j*3]
		}
		select {
		case got := <-edge.Audio():
			s.Require().Len(got.Audio.Samples, echoFrameSamples)
			heard = append(heard, ref16...)
			handed = append(handed, got.Audio.Samples...)
		case <-time.After(5 * time.Second):
			s.FailNow("the edge handed the agent nothing of a SIP gateway packet", "packet %d", i)
		}
	}

	quieter := gone(heard, handed, 5, 12)
	s.T().Logf("through Stream SIP gateway (48k<->8k linear+IIR, G.711, 32kbps VoIP Opus, continuous): %.1f dB quieter from 5 s on", quieter)
	s.Greater(quieter, 25.0)
}

// Stream's SIP gateway increments webrtcTimestamp by 960 on every received SIP packet,
// ignoring gaps in SIP timestamps. When the SIP leg drops 400 ms and resumes with
// consecutive WebRTC seq and +960 timestamp, AEC3 re-locks onto the shifted delay.
func (s *EchoSuite) TestStreamSIPGatewayDropWithoutTimestampJumpRecovers() {
	const dropAt, dropFrames = 300, 20 // 400 ms drop at 6 s
	var seq uint16
	var ts uint32
	heard, handed := s.timelineCall(func(i int, packet *rtp.Packet) bool {
		if i >= dropAt && i < dropAt+dropFrames {
			return false
		}
		packet.SequenceNumber = seq
		packet.Timestamp = ts
		seq++
		ts += 960
		return true
	})

	after := float64(dropAt) / 50
	quieter1 := gone(heard, handed, after, after+2)
	quieter2 := gone(heard, handed, after+2, float64(len(heard))/echocancel.SampleRate)
	s.T().Logf("SIP leg dropped 400 ms with consecutive WebRTC timestamps (+960): %.1f dB in 0-2 s after, %.1f dB in 2-5.6 s after", quieter1, quieter2)
	s.Greater(quieter2, 30.0)
}

// TestBurstKeepsEchoTimeline verifies that a stalled burst of 20 frames (400 ms) delivered
// back-to-back through opusFrameReader and the expanded audioBuffer keeps the echo timeline
// intact without spurious Missed gaps.
func (s *EchoSuite) TestBurstKeepsEchoTimeline() {
	const burstStart, burstLen = 300, 20 // 400 ms stall released as a burst at 6 s
	edge := s.sipEdge()
	s.T().Cleanup(func() { _ = edge.speaker.Close() })
	edge.report(&sfu_models.Participant{UserId: "sip-1", SessionId: "sip-1-session"}, true)

	encoder, err := opus.NewEncoder(opus.Config{SampleRate: echocancel.SampleRate, FrameDuration: opusFrameDuration,
		Application: opus.ApplicationVoIP})
	s.Require().NoError(err)

	track := make(packets, burstLen+4)
	s.T().Cleanup(func() { close(track) })
	stream := edge.quality.inbound(track, opusSampleRate)
	reader, err := newOpusFrameReader(stream, opusSampleRate)
	s.Require().NoError(err)
	go edge.hearFrames(reader, stream, stt.Participant{ID: "sip-1-session", UserID: "sip-1"}, make(chan struct{}))

	decoder, err := gopus.NewDecoder(gopus.DefaultDecoderConfig(echocancel.SampleRate, 1))
	s.Require().NoError(err)
	phone := newPhone()
	at, pause := 0, 0
	var seq uint16
	frame := make([]int16, 5760)
	var heard, handed []int16
	var held []*rtp.Packet
	var heldBack [][]int16

	stepped := s.counted("router_agent_echo_gap_frames_total")
	for i := range 12 * 50 {
		if pause > 0 {
			pause--
		} else if len(edge.speaker.frames) < 2 {
			end := min(at+s.reply.SampleRate/50, len(s.reply.Samples))
			s.Require().NoError(edge.PublishAudio(audio.PcmData{Samples: s.reply.Samples[at:end],
				SampleRate: s.reply.SampleRate, Channels: 1}))
			if at = end; at == len(s.reply.Samples) {
				at, pause = 0, 10
			}
		}
		sample, err := edge.speaker.NextSample(s.ctx)
		s.Require().NoError(err)
		played := make([]int16, echoFrameSamples)
		if sample.Data != nil {
			n, err := decoder.DecodeInt16(sample.Data, frame)
			s.Require().NoError(err)
			copy(played, frame[:n])
		}
		back := phone.back(played)
		coded, err := encoder.Encode(webrtcaudio.FromInt16(back, echocancel.SampleRate, 1))
		s.Require().NoError(err)
		packet := &rtp.Packet{Header: rtp.Header{Version: 2, PayloadType: 111, SequenceNumber: seq,
			Timestamp: uint32(i) * 960}, Payload: coded[0]}
		seq++

		if i >= burstStart && i < burstStart+burstLen-1 {
			held = append(held, packet)
			heldBack = append(heldBack, back)
			continue
		}
		if i == burstStart+burstLen-1 {
			held = append(held, packet)
			heldBack = append(heldBack, back)
			for _, p := range held {
				track <- p
			}
			for _, b := range heldBack {
				select {
				case got := <-edge.Audio():
					s.Require().Len(got.Audio.Samples, len(b))
					heard = append(heard, b...)
					handed = append(handed, got.Audio.Samples...)
				case <-time.After(5 * time.Second):
					s.FailNow("timed out draining burst frames")
				}
			}
			held, heldBack = nil, nil
			continue
		}

		track <- packet
		select {
		case got := <-edge.Audio():
			s.Require().Len(got.Audio.Samples, len(back))
			heard = append(heard, back...)
			handed = append(handed, got.Audio.Samples...)
		case <-time.After(5 * time.Second):
			s.FailNow("the edge handed the agent nothing of a packet", "packet %d", i)
		}
	}

	s.Equal(0.0, s.counted("router_agent_echo_gap_frames_total")-stepped, "burst must not trigger echo gap frames")
	after := float64(burstStart) / 50
	quieter := gone(heard, handed, after, 12)
	s.T().Logf("400 ms burst at 6 s: %.1f dB quieter from 6 s on", quieter)
	s.Greater(quieter, 60.0)
}
