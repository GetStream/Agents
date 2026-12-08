//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import StreamAgentsCore
import SwiftUI

/// Customizes the visual slots rendered inside ``VoiceView``.
///
/// Every method has a default implementation so you only override the slots you want to customize.
@available(iOS 15.0, macOS 12.0, *)
@MainActor
public protocol VoiceViewFactory {
    associatedtype TopBarView: View
    func makeTopBar() -> TopBarView

    associatedtype IndicatorView: View
    func makeIndicator(
        phase: CallConnectionState,
        audioLevel: Double?,
        visual: VoiceVisual,
        colors: [Color]?,
        listeningColors: [Color]?
    ) -> IndicatorView

    associatedtype ToolCallsView: View
    func makeToolCalls(toolCalls: [ToolCall]) -> ToolCallsView

    associatedtype ToolApprovalView: View
    func makeToolApproval(
        approval: ToolApproval,
        onDecide: @escaping @MainActor @Sendable (_ allowed: Bool) -> Void
    ) -> ToolApprovalView

    associatedtype CaptionsView: View
    func makeCaptions(caption: VoiceCaption?) -> CaptionsView

    associatedtype ControlsView: View
    func makeControls(
        state: VoiceState,
        onStart: @escaping @MainActor () -> Void
    ) -> ControlsView
}

@available(iOS 15.0, macOS 12.0, *)
public extension VoiceViewFactory {
    func makeTopBar() -> some View {
        EmptyView()
    }

    func makeIndicator(
        phase: CallConnectionState,
        audioLevel: Double?,
        visual: VoiceVisual,
        colors: [Color]?,
        listeningColors: [Color]?
    ) -> some View {
        VoiceIndicator(
            phase: phase,
            audioLevel: audioLevel,
            visual: visual,
            colors: colors,
            listeningColors: listeningColors
        )
    }

    func makeToolCalls(toolCalls: [ToolCall]) -> some View {
        VoiceToolCalls(toolCalls: toolCalls)
    }

    func makeToolApproval(
        approval: ToolApproval,
        onDecide: @escaping @MainActor @Sendable (_ allowed: Bool) -> Void
    ) -> some View {
        VoiceToolApprovalCard(approval: approval, onDecide: onDecide)
    }

    func makeCaptions(caption: VoiceCaption?) -> some View {
        VoiceCaptions(caption: caption)
    }

    func makeControls(
        state: VoiceState,
        onStart: @escaping @MainActor () -> Void
    ) -> some View {
        VoiceControls(state: state, onStart: onStart)
    }
}

/// Default ``VoiceViewFactory`` used by ``VoiceView``.
@available(iOS 15.0, macOS 12.0, *)
public final class DefaultVoiceViewFactory: VoiceViewFactory {
    public static let shared = DefaultVoiceViewFactory()
}
