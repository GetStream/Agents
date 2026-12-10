import Foundation
@testable import StreamAgentsUI
import Testing

/// What the composer shows while it dictates: how long it has been recording, and how loud the
/// microphone is.
@MainActor
@Suite struct DictationTests {
    /// The timer reads minutes and seconds, whole seconds only.
    @Test func timerReadsMinutesAndSeconds() {
        #expect(DictationRecordingView.elapsed(0) == "0:00")
        #expect(DictationRecordingView.elapsed(7.9) == "0:07")
        #expect(DictationRecordingView.elapsed(59.99) == "0:59")
        #expect(DictationRecordingView.elapsed(65) == "1:05")
        #expect(DictationRecordingView.elapsed(600) == "10:00")
        #expect(DictationRecordingView.elapsed(-0.2) == "0:00", "a start a moment in the future")
    }

    /// The level follows loudness in decibels, so speech fills most of the meter: on a linear
    /// scale it would barely move.
    @Test func levelFollowsLoudnessInDecibels() {
        #expect(SpeechHandler.audioLevel(rms: 0) == 0)
        #expect(SpeechHandler.audioLevel(rms: 0.001) == 0, "-60 dBFS, a quiet room")
        #expect(abs(SpeechHandler.audioLevel(rms: 0.01) - 0.25) < 0.001, "-40 dBFS, where dictation hears speech")
        #expect(abs(SpeechHandler.audioLevel(rms: 0.1) - 0.75) < 0.001, "-20 dBFS, someone talking")
        #expect(SpeechHandler.audioLevel(rms: 0.5) == 1)
        #expect(SpeechHandler.audioLevel(rms: 2) == 1, "clipped audio")
    }
}
