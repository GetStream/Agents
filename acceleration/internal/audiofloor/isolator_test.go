package audiofloor

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

func sineFrame(freqHz, amp float64, offset int) []int16 {
	out := make([]int16, frameSamples)
	for i := range out {
		t := float64(offset+i) / float64(SampleRate)
		out[i] = int16(math.Round(amp * math.MaxInt16 * math.Sin(2*math.Pi*freqHz*t)))
	}
	return out
}

func TestAdaptiveIsolatorRejectsDCAndLowRumble(t *testing.T) {
	iso := NewAdaptiveIsolator()
	dc := make([]int16, frameSamples)
	for i := range dc {
		dc[i] = 4000
	}
	// After the first transient frame, pure DC is stripped by the high-pass filter.
	var last []int16
	for range 10 {
		last = iso.Isolate(dc)
	}
	require.Less(t, level(last), voiceLevel)
}

func TestAdaptiveIsolatorSuppressesBackgroundSpeakerBelowPrimaryCaller(t *testing.T) {
	iso := NewAdaptiveIsolator()

	// Warm up with quiet room tone (-54 dBFS ~ 0.002).
	for i := range 15 {
		iso.Isolate(sineFrame(300, 0.002, i*frameSamples))
	}

	// Primary caller speaks at -14 dBFS (~0.20 amplitude).
	var callerOut []int16
	for i := range 15 {
		callerOut = iso.Isolate(sineFrame(500, 0.20, i*frameSamples))
	}
	require.Greater(t, level(callerOut), 0.10, "primary caller speech passes through")

	// Distant room voice 18 dB quieter (~0.025 amplitude, still well above -48 dBFS voiceLevel=0.004)
	// must be suppressed by the primary-speaker relative margin so it does not hold the gate open.
	bgFrame := sineFrame(450, 0.025, 0)
	require.Greater(t, level(bgFrame), voiceLevel, "sanity: background voice exceeds raw -48 dBFS gate")
	bgOut := iso.Isolate(bgFrame)
	require.Zero(t, level(bgOut), "background voice 18 dB below primary caller is suppressed on gate")
}

func TestAdaptiveIsolatorAdaptsToSteadyAmbientNoise(t *testing.T) {
	iso := NewAdaptiveIsolator()

	// Steady ambient noise at -34 dBFS (~0.02 amplitude, above raw -48 dBFS gate).
	var out []int16
	for i := range 40 {
		out = iso.Isolate(sineFrame(600, 0.02, i*frameSamples))
	}
	require.Zero(t, level(out), "steady ambient noise is absorbed by adaptive floor")

	// Foreground speech well above ambient noise still passes cleanly.
	speech := iso.Isolate(sineFrame(500, 0.25, 0))
	require.Greater(t, level(speech), 0.10, "foreground speech above ambient noise passes")
}
