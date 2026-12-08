//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import StreamAgentsCore
import StreamCore
import SwiftUI

/// Call action buttons for ``VoiceView``: a Start ("Talk") button when idle or failed, and
/// Mute / Hang up controls while a voice call is active.
@available(iOS 15.0, macOS 12.0, *)
public struct VoiceControls: View {
    @ObservedObject public var state: VoiceState
    public let onStart: @MainActor () -> Void
    public let onToggleMute: (@MainActor () -> Void)?
    public let onHangUp: (@MainActor () -> Void)?

    @Injected(\.aiAppearance.colors) private var colors
    @Injected(\.aiAppearance.fonts) private var fonts
    @Injected(\.aiAppearance.tokens.layout) private var layout

    public init(
        state: VoiceState,
        onStart: @escaping @MainActor () -> Void,
        onToggleMute: (@MainActor () -> Void)? = nil,
        onHangUp: (@MainActor () -> Void)? = nil
    ) {
        self.state = state
        self.onStart = onStart
        self.onToggleMute = onToggleMute
        self.onHangUp = onHangUp
    }

    public var body: some View {
        let toggleMute = onToggleMute ?? { state.toggleMute() }
        let hangUp = onHangUp ?? { state.hangUp() }

        HStack(spacing: layout.spacingXl) {
            if state.isActive {
                Button(action: toggleMute) {
                    Image(systemName: state.isMuted ? "mic.slash.fill" : "mic.fill")
                        .font(fonts.voiceControlIcon)
                        .foregroundStyle(
                            Color(state.isMuted ? colors.voiceMutedButtonIcon : colors.voiceMuteButtonIcon)
                        )
                        .frame(width: 56, height: 56)
                        .background(
                            Color(state.isMuted ? colors.voiceMutedButtonBackground : colors.voiceMuteButtonBackground),
                            in: Circle()
                        )
                }
                .disabled(!state.isCallJoined)
                .opacity(state.isCallJoined ? 1 : 0.45)
                .accessibilityLabel(Text(state.isMuted ? "Unmute microphone" : "Mute microphone"))

                Button(action: hangUp) {
                    Image(systemName: "phone.down.fill")
                        .font(fonts.voiceControlIcon)
                        .foregroundStyle(Color(colors.voiceHangUpButtonIcon))
                        .frame(width: 56, height: 56)
                        .background(Color(colors.voiceHangUpButtonBackground), in: Circle())
                }
                .accessibilityLabel(Text("Hang up"))
            } else {
                Button(action: onStart) {
                    HStack(spacing: layout.spacingXs) {
                        Image(systemName: "mic.fill")
                            .font(fonts.voiceControlIcon)
                        Text(state.phase == .failed ? "Retry" : "Talk")
                            .font(fonts.voiceControlLabel)
                    }
                    .foregroundStyle(Color(colors.voiceStartButtonText))
                    .padding(.horizontal, layout.spacing2xl)
                    .padding(.vertical, layout.spacingMd)
                    .background(Color(colors.voiceStartButtonBackground), in: Capsule())
                }
                .accessibilityLabel(Text(state.phase == .failed ? "Retry voice call" : "Start voice call"))
            }
        }
        .padding(.bottom, layout.spacingXl)
    }
}
