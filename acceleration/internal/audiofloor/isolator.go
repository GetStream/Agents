package audiofloor

import "math"

// AdaptiveIsolator is a lightweight, zero-allocation speech-gate isolator for 16 kHz mono PCM
// frames. It strips DC/low-frequency rumble with a ~100 Hz high-pass filter, tracks the ambient
// noise floor and recent primary-speaker level, and attenuates frames that sit near the noise
// floor or far below the primary speaker (such as a background voice 18 dB quieter than the
// caller). It is intended for Transcriber.WithIsolator (gating only); raw audio stays intact for
// transcription. It is not safe for concurrent use and is owned by the session's audio goroutine.
type AdaptiveIsolator struct {
	// snrMargin is how many times above the tracked ambient noise floor a frame must sit to
	// pass unattenuated (default 2.5, about +8 dB).
	snrMargin float64
	// bgMargin is the minimum fraction of the decaying primary-speaker level a frame must reach
	// to pass when a primary speaker has recently been heard (default 0.16, about -16 dB, which
	// suppresses a room voice 18 dB below the caller).
	bgMargin float64

	// High-pass filter state (y[n] = alpha * (y[n-1] + x[n] - x[n-1])).
	prevX float64
	prevY float64

	// Adaptive envelopes in RMS [0, 1].
	noiseFloor  float64
	speakerPeak float64
	initialized bool

	out [frameSamples]int16
}

// NewAdaptiveIsolator returns an AdaptiveIsolator with defaults tuned for 16 kHz VoIP speech
// gating (high-pass ~100 Hz, +8 dB above ambient noise floor, -16 dB relative to primary speaker).
func NewAdaptiveIsolator() *AdaptiveIsolator {
	return &AdaptiveIsolator{
		snrMargin: 2.5,
		bgMargin:  0.16,
	}
}

// Isolate filters frame into an internal buffer and returns the gated slice. The returned slice
// is valid until the next call to Isolate.
func (a *AdaptiveIsolator) Isolate(samples []int16) []int16 {
	const (
		hpAlpha      = 0.96  // ~100 Hz high-pass at 16 kHz
		noiseFall    = 0.25  // fast adaptation down to quieter room tone
		noiseRise    = 0.015 // slow adaptation up to steady ambient noise
		peakAttack   = 0.35  // track primary speaker quickly
		peakDecay    = 0.996 // ~5 s half-life at 20 ms frames
		floorClampHi = 0.05  // never let noise floor climb into loud foreground speech
	)

	buf := a.out[:]
	if len(samples) > len(buf) {
		buf = make([]int16, len(samples))
	} else {
		buf = buf[:len(samples)]
	}

	var sumSq float64
	for i, s := range samples {
		x := float64(s)
		y := hpAlpha * (a.prevY + x - a.prevX)
		a.prevX, a.prevY = x, y
		clamped := math.Max(-math.MaxInt16, math.Min(math.MaxInt16, y))
		buf[i] = int16(math.Round(clamped))
		sumSq += clamped * clamped
	}
	if len(buf) == 0 {
		return buf
	}
	rms := math.Sqrt(sumSq/float64(len(buf))) / math.MaxInt16

	if !a.initialized {
		a.noiseFloor = min(rms, floorClampHi)
		a.initialized = true
	}

	threshold := max(voiceLevel, a.noiseFloor*a.snrMargin, a.speakerPeak*a.bgMargin)
	if rms < threshold {
		// Update ambient noise floor on non-foreground frames; decay speaker peak.
		if rms < a.noiseFloor {
			a.noiseFloor += noiseFall * (rms - a.noiseFloor)
		} else {
			a.noiseFloor = min(floorClampHi, a.noiseFloor+noiseRise*(rms-a.noiseFloor))
		}
		a.speakerPeak *= peakDecay
		clear(buf)
		return buf
	}

	// Foreground speech: track primary speaker envelope and pass the high-passed frame through.
	if rms > a.speakerPeak {
		a.speakerPeak += peakAttack * (rms - a.speakerPeak)
	} else {
		a.speakerPeak = max(rms, a.speakerPeak*peakDecay)
	}
	return buf
}
