//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import StreamAgentsCore
import StreamCore
import SwiftUI

/// Renders the animated voice visualization (``VoiceGlow`` or ``VoiceWave``) together with an
/// optional status label reflecting ``CallConnectionState/statusLabel``.
@available(iOS 15.0, macOS 12.0, *)
public struct VoiceIndicator: View {
    /// Warm palette used while the user is speaking (`.listening`).
    public static let defaultListeningColors: [Color] = [
        Color(red: 1.0, green: 0.36, blue: 0.24),
        Color(red: 1.0, green: 0.54, blue: 0.28),
        Color(red: 0.96, green: 0.26, blue: 0.36),
    ]

    public let phase: CallConnectionState
    public let audioLevel: Double?
    public let visual: VoiceVisual
    public let colors: [Color]?
    public let listeningColors: [Color]
    public let showStatusLabel: Bool

    @Injected(\.aiAppearance.tokens.colors) private var tokenColors

    public init(
        phase: CallConnectionState,
        audioLevel: Double?,
        visual: VoiceVisual = .glow,
        colors: [Color]? = nil,
        listeningColors: [Color] = VoiceIndicator.defaultListeningColors,
        showStatusLabel: Bool = true
    ) {
        self.phase = phase
        self.audioLevel = audioLevel
        self.visual = visual
        self.colors = colors
        self.listeningColors = listeningColors
        self.showStatusLabel = showStatusLabel
    }

    public var body: some View {
        let activeColors = phase == .listening ? listeningColors : colors

        VStack(spacing: 12) {
            Group {
                if visual == .wave {
                    VoiceWave(phase: phase, audioLevel: audioLevel, colors: activeColors)
                } else {
                    VoiceGlow(phase: phase, audioLevel: audioLevel, colors: activeColors)
                }
            }
            .frame(maxWidth: 320, maxHeight: 320)
            .aspectRatio(1, contentMode: .fit)

            if showStatusLabel {
                Text(phase.statusLabel.isEmpty ? " " : phase.statusLabel)
                    .font(.subheadline.weight(.medium))
                    .foregroundStyle(Color(tokenColors.textSecondary))
                    .opacity(phase.statusLabel.isEmpty ? 0 : 1)
                    .animation(.easeInOut(duration: 0.2), value: phase.statusLabel)
                    .frame(minHeight: 22)
            }
        }
    }
}
