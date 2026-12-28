package floorcheck

import (
	"math"

	"github.com/GetStream/Vision-Agents/performance_benchmark/internal/rtc/audio"
)

const (
	// FrameSamples is 20 ms at 16 kHz mono.
	FrameSamples = audio.Rate / 50
	// DefaultNoiseDB is a realistic quiet microphone floor (-68 dBFS), avoiding exact digital zeros.
	DefaultNoiseDB = -68.0
	// DefaultEchoDelayMs is a typical speakerphone acoustic roundtrip delay.
	DefaultEchoDelayMs = 60
)

// RoomEventSamples is a preloaded timed background clip mixed into outgoing frames starting
// at StartFrame (AtMs / 20 ms).
type RoomEventSamples struct {
	StartFrame int
	Samples    []int16
	Gain       float64
}

// AcousticMixer applies deterministic gain, background noise floor (white or 1/f pink),
// simultaneous looping background room speech, timed multi-speaker room events, and
// speakerphone acoustic echo to outgoing caller PCM frames.
type AcousticMixer struct {
	noiseState uint32
	pinkB0     float64
	pinkB1     float64
	pinkB2     float64
	acoustics  Acoustics
	echoBuf    [][]int16
	echoLP     float64
	bgSamples  []int16
	bgOffset   int
	bgGain     float64
	roomEvents []RoomEventSamples
	stepFrame  int
	lossState  uint32
	inLoss     bool
}

// NewAcousticMixer creates a deterministic mixer initialized with a fixed seed.
func NewAcousticMixer() *AcousticMixer {
	return &AcousticMixer{noiseState: 1, lossState: 0x9e3779b9}
}

// SetAcoustics updates the active acoustic environment for subsequent frames.
func (m *AcousticMixer) SetAcoustics(a Acoustics) {
	m.acoustics = a
	if a.EchoDB == 0 {
		m.echoBuf = nil
		m.echoLP = 0
	}
	if a.PacketLossPct == 0 {
		m.inLoss = false
	}
}

// SetBackground configures a looping simultaneous background room speaker mixed into
// outgoing caller frames at db (defaults to -12 dB), with a natural 1.5 s conversational
// breath gap between repeats when the clip is at least 1 s long.
func (m *AcousticMixer) SetBackground(samples []int16, db float64) {
	m.bgOffset = 0
	if len(samples) == 0 {
		m.bgSamples = nil
		m.bgGain = 0
		return
	}
	if len(samples) >= audio.Rate {
		padded := make([]int16, len(samples)+audio.Rate*3/2)
		copy(padded, samples)
		m.bgSamples = padded
	} else {
		m.bgSamples = samples
	}
	if db == 0 {
		db = -12.0
	}
	m.bgGain = dbToLinear(db)
}

// SetRoomEvents configures timed one-shot room audio overlays for the current step and resets
// the step frame counter.
func (m *AcousticMixer) SetRoomEvents(events []RoomEventSamples) {
	m.roomEvents = events
	m.stepFrame = 0
}

// Mix produces one 20 ms outgoing caller PCM frame by combining dry caller samples
// (may be nil for silence) with gain, background noise, optional background talker,
// timed room events, and delayed speakerphone echo.
func (m *AcousticMixer) Mix(caller []int16) []int16 {
	noiseDB := m.acoustics.NoiseDB
	if noiseDB == 0 {
		noiseDB = DefaultNoiseDB
	}
	noiseAmp := dbToLinear(noiseDB) * 32767.0
	callerGain := dbToLinear(m.acoustics.GainDB)
	pink := m.acoustics.NoiseProfile == "pink"

	out := make([]int16, FrameSamples)
	for i := range FrameSamples {
		m.noiseState = m.noiseState*1664525 + 1013904223
		u := (float64(m.noiseState>>16)/65535.0)*2.0 - 1.0
		n := u
		if pink {
			// Paul Kellet's 3-pole 1/f filter, scaled to match white-noise RMS.
			m.pinkB0 = 0.99765*m.pinkB0 + u*0.0990460
			m.pinkB1 = 0.96300*m.pinkB1 + u*0.2965164
			m.pinkB2 = 0.57000*m.pinkB2 + u*1.0526913
			n = (m.pinkB0 + m.pinkB1 + m.pinkB2 + u*0.1848) * 0.28
		}
		v := n * noiseAmp
		if i < len(caller) {
			v += float64(caller[i]) * callerGain
		}
		if len(m.bgSamples) > 0 {
			v += float64(m.bgSamples[m.bgOffset]) * m.bgGain
			m.bgOffset++
			if m.bgOffset >= len(m.bgSamples) {
				m.bgOffset = 0
			}
		}
		for _, ev := range m.roomEvents {
			if m.stepFrame < ev.StartFrame {
				continue
			}
			idx := (m.stepFrame-ev.StartFrame)*FrameSamples + i
			if idx >= 0 && idx < len(ev.Samples) {
				v += float64(ev.Samples[idx]) * ev.Gain
			}
		}
		out[i] = clamp16(v)
	}
	m.stepFrame++

	if m.acoustics.EchoDB < 0 {
		delayFrames := m.echoDelayFrames()
		if len(m.echoBuf) >= delayFrames {
			delayed := m.echoBuf[0]
			echoGain := dbToLinear(m.acoustics.EchoDB)
			const lpAlpha = 0.58 // ~3.4 kHz 1-pole cutoff at 16 kHz (typical speakerphone coloration)
			for i := range FrameSamples {
				if i < len(delayed) {
					sample := float64(delayed[i])
					if m.acoustics.EchoLowpass {
						m.echoLP += lpAlpha * (sample - m.echoLP)
						sample = m.echoLP
					}
					out[i] = clamp16(float64(out[i]) + sample*echoGain)
				}
			}
		}
	}
	if m.acoustics.PacketLossPct > 0 && m.shouldDropFrame() {
		return make([]int16, FrameSamples)
	}
	return out
}

// shouldDropFrame implements a deterministic 2-state Gilbert-Elliott bursty loss model
// targeting m.acoustics.PacketLossPct% average loss with an average burst length of 2 frames (40 ms).
func (m *AcousticMixer) shouldDropFrame() bool {
	m.lossState = m.lossState*1664525 + 1013904223
	r := float64(m.lossState>>16) / 65536.0
	p := m.acoustics.PacketLossPct / 100.0
	const pRecover = 0.5 // mean burst length = 1 / pRecover = 2 frames (40 ms)
	pEnter := p * pRecover / max(1.0-p, 1e-6)
	if m.inLoss {
		if r < pRecover {
			m.inLoss = false
		}
	} else if r < pEnter {
		m.inLoss = true
	}
	return m.inLoss
}

func (m *AcousticMixer) echoDelayFrames() int {
	delayMs := m.acoustics.EchoDelayMs
	if delayMs <= 0 {
		delayMs = DefaultEchoDelayMs
	}
	frames := delayMs / 20
	if frames < 1 {
		return 1
	}
	return frames
}

// FeedAgent records the latest 20 ms inbound agent frame for speakerphone echo feedback.
func (m *AcousticMixer) FeedAgent(agentFrame []int16) {
	if m.acoustics.EchoDB >= 0 {
		return
	}
	delayFrames := m.echoDelayFrames()
	cp := make([]int16, FrameSamples)
	copy(cp, agentFrame)
	m.echoBuf = append(m.echoBuf, cp)
	if len(m.echoBuf) > delayFrames {
		m.echoBuf = m.echoBuf[len(m.echoBuf)-delayFrames:]
	}
}

func dbToLinear(db float64) float64 {
	return math.Pow(10, db/20.0)
}

func clamp16(v float64) int16 {
	if v > 32767 {
		return 32767
	}
	if v < -32768 {
		return -32768
	}
	return int16(v)
}

// FrameRMS returns the normalized root-mean-square amplitude in [0, 1].
func FrameRMS(samples []int16) float64 {
	if len(samples) == 0 {
		return 0
	}
	var sum float64
	for _, s := range samples {
		f := float64(s) / 32768.0
		sum += f * f
	}
	return math.Sqrt(sum / float64(len(samples)))
}
