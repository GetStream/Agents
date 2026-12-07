//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

#if canImport(AVFoundation)
import AVFoundation
#endif
import StreamAgentsCore
import StreamCore
import SwiftUI

/// Drop-in full-screen voice call UI backed by a ``VoiceState``.
///
/// Handles iOS microphone permission requests cleanly before starting a call, displays the live
/// ``VoiceIndicator``, fixed-height ``VoiceCaptions``, inline errors, tool approval cards
/// (``ToolApprovalCard``), and ``VoiceControls``.
@available(iOS 15.0, macOS 12.0, *)
public struct VoiceView<
    TopBar: View,
    Indicator: View,
    Captions: View,
    Controls: View
>: View {
    @ObservedObject public var state: VoiceState
    public let visual: VoiceVisual
    public let autoStart: Bool
    public let containerColor: Color?
    public let indicatorColors: [Color]?
    public let listeningColors: [Color]
    public let topBar: () -> TopBar
    public let indicator: (_ phase: CallConnectionState, _ audioLevel: Double?) -> Indicator
    public let captions: (_ caption: VoiceCaption?) -> Captions
    public let controls: (_ state: VoiceState, _ onStart: @escaping @MainActor () -> Void) -> Controls

    @State private var permissionError: String?
    @State private var didAutoStart = false

    @Injected(\.aiAppearance.tokens.colors) private var tokenColors

    public init(
        state: VoiceState,
        visual: VoiceVisual = .glow,
        autoStart: Bool = false,
        containerColor: Color? = nil,
        indicatorColors: [Color]? = nil,
        listeningColors: [Color] = VoiceIndicator.defaultListeningColors,
        @ViewBuilder topBar: @escaping () -> TopBar,
        @ViewBuilder indicator: @escaping (_ phase: CallConnectionState, _ audioLevel: Double?) -> Indicator,
        @ViewBuilder captions: @escaping (_ caption: VoiceCaption?) -> Captions,
        @ViewBuilder controls: @escaping (_ state: VoiceState, _ onStart: @escaping @MainActor () -> Void) -> Controls
    ) {
        self.state = state
        self.visual = visual
        self.autoStart = autoStart
        self.containerColor = containerColor
        self.indicatorColors = indicatorColors
        self.listeningColors = listeningColors
        self.topBar = topBar
        self.indicator = indicator
        self.captions = captions
        self.controls = controls
    }

    public var body: some View {
        let bg = containerColor ?? Color(tokenColors.backgroundCoreApp)
        let displayedError = permissionError ?? state.error

        VStack(spacing: 0) {
            topBar()

            Spacer(minLength: 16)

            indicator(state.phase, state.audioLevel)

            Spacer(minLength: 12)

            if let displayedError, !displayedError.isEmpty {
                Text(displayedError)
                    .font(.footnote)
                    .foregroundStyle(Color(tokenColors.accentError))
                    .multilineTextAlignment(.center)
                    .padding(.horizontal, 24)
                    .padding(.bottom, 8)
            }

            if let approval = state.pendingApproval {
                ToolApprovalCard(approval: approval) { allowed in
                    state.decideTool(approval.id, allowed: allowed)
                }
                .padding(.horizontal, 20)
                .padding(.bottom, 12)
            }

            captions(state.caption)

            controls(state, requestPermissionAndStart)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .background(bg.ignoresSafeArea())
        .task {
            if autoStart, !didAutoStart, !state.isActive {
                didAutoStart = true
                requestPermissionAndStart()
            }
        }
    }

    @MainActor
    private func requestPermissionAndStart() {
        permissionError = nil
        #if os(iOS)
        let session = AVAudioSession.sharedInstance()
        switch session.recordPermission {
        case .granted:
            state.start()
        case .denied:
            permissionError = "Microphone permission is required to talk to the agent. Enable it in Settings."
        case .undetermined:
            Task { @MainActor in
                let granted = await withCheckedContinuation { continuation in
                    session.requestRecordPermission { allowed in
                        continuation.resume(returning: allowed)
                    }
                }
                if granted {
                    permissionError = nil
                    state.start()
                } else {
                    permissionError = "Microphone permission is required to talk to the agent."
                }
            }
        @unknown default:
            state.start()
        }
        #else
        state.start()
        #endif
    }
}

@available(iOS 15.0, macOS 12.0, *)
public extension VoiceView where
    TopBar == EmptyView,
    Indicator == VoiceIndicator,
    Captions == VoiceCaptions,
    Controls == VoiceControls
{
    /// Creates a drop-in voice screen with default indicator, captions, and controls.
    init(
        state: VoiceState,
        visual: VoiceVisual = .glow,
        autoStart: Bool = false,
        containerColor: Color? = nil,
        indicatorColors: [Color]? = nil,
        listeningColors: [Color] = VoiceIndicator.defaultListeningColors
    ) {
        self.init(
            state: state,
            visual: visual,
            autoStart: autoStart,
            containerColor: containerColor,
            indicatorColors: indicatorColors,
            listeningColors: listeningColors,
            topBar: { EmptyView() },
            indicator: { phase, audioLevel in
                VoiceIndicator(
                    phase: phase,
                    audioLevel: audioLevel,
                    visual: visual,
                    colors: indicatorColors,
                    listeningColors: listeningColors
                )
            },
            captions: { caption in
                VoiceCaptions(caption: caption)
            },
            controls: { state, onStart in
                VoiceControls(state: state, onStart: onStart)
            }
        )
    }
}

@available(iOS 15.0, macOS 12.0, *)
public extension VoiceView where
    Indicator == VoiceIndicator,
    Captions == VoiceCaptions,
    Controls == VoiceControls
{
    /// Creates a voice screen with a custom top bar and default indicator, captions, and controls.
    init(
        state: VoiceState,
        visual: VoiceVisual = .glow,
        autoStart: Bool = false,
        containerColor: Color? = nil,
        indicatorColors: [Color]? = nil,
        listeningColors: [Color] = VoiceIndicator.defaultListeningColors,
        @ViewBuilder topBar: @escaping () -> TopBar
    ) {
        self.init(
            state: state,
            visual: visual,
            autoStart: autoStart,
            containerColor: containerColor,
            indicatorColors: indicatorColors,
            listeningColors: listeningColors,
            topBar: topBar,
            indicator: { phase, audioLevel in
                VoiceIndicator(
                    phase: phase,
                    audioLevel: audioLevel,
                    visual: visual,
                    colors: indicatorColors,
                    listeningColors: listeningColors
                )
            },
            captions: { caption in
                VoiceCaptions(caption: caption)
            },
            controls: { state, onStart in
                VoiceControls(state: state, onStart: onStart)
            }
        )
    }
}
