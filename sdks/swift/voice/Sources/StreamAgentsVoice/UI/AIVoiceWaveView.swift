//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import StreamAgentsCore
import SwiftUI

/// A single waveform line that shows what a voice agent is doing.
///
/// The line is nearly flat while idle and listening, carries a steady wave while thinking,
/// sweeps side to side while connecting, and erupts with speech, flattening in its pauses. The
/// colors flow along it. Tapping the line ripples it from the touch, and a hovering pointer
/// ripples it too. With Reduce Motion on it barely moves.
///
/// The view has no size of its own: it fills the space it is given, with the line about 80%
/// as wide as the shorter side, so give it a square frame.
///
/// ```swift
/// VoiceWave(phase: .listening)
///     .frame(width: 320, height: 320)
/// ```
@available(iOS 15.0, macOS 12.0, *)
public struct VoiceWave: View {
    private let state: AIVoiceAgentState
    private let colors: [Color]?
    private let expressivity: Double
    private let audioLevel: Double?

    /// Creates a wave.
    ///
    /// - Parameters:
    ///   - state: What the agent is doing, such as `VoiceState.phase`.
    ///   - colors: One to five colors to paint it with, or nil for
    ///     ``AIAppearance/Colors/voiceVisualization``.
    ///   - expressivity: How lively the motion is, from 0, nearly still, through 1, the
    ///     default, to 2, twice as animated. It never changes the colors.
    ///   - audioLevel: The live level of the voice being heard, from 0 to 1, such as a call
    ///     participant's audio level, fed at 15 Hz or more. Nil animates speech on its own.
    public init(
        state: CallConnectionState,
        colors: [Color]? = nil,
        expressivity: Double = 1,
        audioLevel: Double? = nil
    ) {
        self.state = AIVoiceAgentState(state)
        self.colors = colors
        self.expressivity = expressivity
        self.audioLevel = audioLevel
    }

    /// Creates a wave using `phase` parameter naming aligned with ``VoiceIndicator``.
    public init(
        phase: CallConnectionState,
        audioLevel: Double? = nil,
        colors: [Color]? = nil,
        expressivity: Double = 1
    ) {
        self.init(state: phase, colors: colors, expressivity: expressivity, audioLevel: audioLevel)
    }

    public var body: some View {
        VoiceVisualizationView(
            style: .wave,
            state: state,
            colors: colors,
            expressivity: expressivity,
            audioLevel: audioLevel
        )
        .accessibilityElement()
        .accessibilityLabel(Text(L10n.Voice.agent))
        .accessibilityValue(Text(state.accessibilityValue))
    }
}
