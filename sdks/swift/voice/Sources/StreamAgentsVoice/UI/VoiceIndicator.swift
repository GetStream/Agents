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
    /// Warm palette used while the user is speaking (`.listening`), derived from
    /// ``AIAppearance/Colors/voiceListeningVisualization``.
    @MainActor
    public static var defaultListeningColors: [Color] {
        AIAppearance.shared.colors.voiceListeningVisualizationPalette.map { Color($0) }
    }

    public let phase: CallConnectionState
    public let audioLevel: Double?
    public let visual: VoiceVisual
    public let colors: [Color]?
    public let listeningColors: [Color]?
    public let showStatusLabel: Bool

    @Injected(\.aiAppearance.colors) private var appearanceColors
    @Injected(\.aiAppearance.tokens.colors) private var tokenColors
    @Injected(\.aiAppearance.tokens.fonts) private var tokenFonts
    @Injected(\.aiAppearance.tokens.layout) private var layout

    public init(
        phase: CallConnectionState,
        audioLevel: Double?,
        visual: VoiceVisual = .glow,
        colors: [Color]? = nil,
        listeningColors: [Color]? = nil,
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
        let activeColors: [Color]? = phase == .listening
            ? (listeningColors ?? appearanceColors.voiceListeningVisualizationPalette.map { Color($0) })
            : colors

        VStack(spacing: layout.spacingSm) {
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
                    .font(tokenFonts.subheadline.weight(.medium))
                    .foregroundStyle(Color(tokenColors.textSecondary))
                    .opacity(phase.statusLabel.isEmpty ? 0 : 1)
                    .animation(.easeInOut(duration: 0.2), value: phase.statusLabel)
                    .frame(minHeight: layout.buttonVisualHeightXs)
            }
        }
    }
}
