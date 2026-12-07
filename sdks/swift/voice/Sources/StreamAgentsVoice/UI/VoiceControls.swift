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

    @Injected(\.aiAppearance.tokens.colors) private var tokenColors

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

        HStack(spacing: 24) {
            if state.isActive {
                Button(action: toggleMute) {
                    Image(systemName: state.isMuted ? "mic.slash.fill" : "mic.fill")
                        .font(.system(size: 22, weight: .semibold))
                        .foregroundStyle(Color(state.isMuted ? tokenColors.textOnInverse : tokenColors.textPrimary))
                        .frame(width: 56, height: 56)
                        .background(
                            Color(state.isMuted ? tokenColors.backgroundCoreInverse : tokenColors.backgroundCoreSurfaceSubtle),
                            in: Circle()
                        )
                }
                .disabled(!state.isCallJoined)
                .opacity(state.isCallJoined ? 1 : 0.45)
                .accessibilityLabel(Text(state.isMuted ? "Unmute microphone" : "Mute microphone"))

                Button(action: hangUp) {
                    Image(systemName: "phone.down.fill")
                        .font(.system(size: 22, weight: .semibold))
                        .foregroundStyle(Color(tokenColors.textOnAccent))
                        .frame(width: 56, height: 56)
                        .background(Color(tokenColors.accentError), in: Circle())
                }
                .accessibilityLabel(Text("Hang up"))
            } else {
                Button(action: onStart) {
                    HStack(spacing: 10) {
                        Image(systemName: "mic.fill")
                            .font(.system(size: 18, weight: .semibold))
                        Text(state.phase == .failed ? "Retry" : "Talk")
                            .font(.headline)
                    }
                    .foregroundStyle(Color(tokenColors.textOnAccent))
                    .padding(.horizontal, 32)
                    .padding(.vertical, 16)
                    .background(Color(tokenColors.accentPrimary), in: Capsule())
                }
                .accessibilityLabel(Text(state.phase == .failed ? "Retry voice call" : "Start voice call"))
            }
        }
        .padding(.bottom, 24)
    }
}
