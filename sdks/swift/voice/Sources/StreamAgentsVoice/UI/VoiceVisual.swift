//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import Foundation

/// Visualization style rendered by ``VoiceIndicator`` and ``VoiceView``.
///
/// Implemented as an extensible class with static presets so new visualization styles can be
/// added in the future without breaking exhaustive switches.
@available(iOS 15.0, macOS 12.0, *)
public final class VoiceVisual: Sendable, Hashable {
    /// Stream's layered audio-reactive shader orb (``VoiceGlow``).
    public static let glow = VoiceVisual(rawValue: "glow")
    /// Stream's audio-reactive waveform (``VoiceWave``).
    public static let wave = VoiceVisual(rawValue: "wave")

    /// All built-in voice visualization styles.
    public static let allCases: [VoiceVisual] = [.glow, .wave]

    public let rawValue: String

    public init(rawValue: String) {
        self.rawValue = rawValue
    }

    public static func == (lhs: VoiceVisual, rhs: VoiceVisual) -> Bool {
        lhs.rawValue == rhs.rawValue
    }

    public func hash(into hasher: inout Hasher) {
        hasher.combine(rawValue)
    }
}
