//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import StreamAgentsCore
import SwiftUI

/// Customizes the visual slots rendered inside ``VoiceView``.
///
/// Every method has a default implementation so you only override the slots you want to customize.
/// Each takes one options object, so a slot can be given more later without breaking your factory.
@available(iOS 15.0, macOS 12.0, *)
@MainActor
public protocol VoiceViewFactory {
    associatedtype TopBarView: View
    func makeTopBar(options: VoiceTopBarOptions) -> TopBarView

    associatedtype IndicatorView: View
    func makeIndicator(options: IndicatorOptions) -> IndicatorView

    associatedtype ToolCallsView: View
    func makeToolCalls(options: ToolCallsOptions) -> ToolCallsView

    associatedtype ToolApprovalView: View
    func makeToolApproval(options: ToolApprovalOptions) -> ToolApprovalView

    associatedtype CaptionsView: View
    func makeCaptions(options: CaptionsOptions) -> CaptionsView

    associatedtype ControlsView: View
    func makeControls(options: ControlsOptions) -> ControlsView
}

@available(iOS 15.0, macOS 12.0, *)
public extension VoiceViewFactory {
    func makeTopBar(options: VoiceTopBarOptions) -> some View {
        EmptyView()
    }

    func makeIndicator(options: IndicatorOptions) -> some View {
        VoiceIndicator(
            phase: options.phase,
            audioLevel: options.audioLevel,
            visual: options.visual,
            colors: options.colors,
            listeningColors: options.listeningColors
        )
    }

    func makeToolCalls(options: ToolCallsOptions) -> some View {
        VoiceToolCalls(toolCalls: options.toolCalls)
    }

    func makeToolApproval(options: ToolApprovalOptions) -> some View {
        VoiceToolApprovalCard(approval: options.approval, onDecide: options.onDecide)
    }

    func makeCaptions(options: CaptionsOptions) -> some View {
        VoiceCaptions(caption: options.caption)
    }

    func makeControls(options: ControlsOptions) -> some View {
        VoiceControls(state: options.state, onStart: options.onStart)
    }
}

/// Default ``VoiceViewFactory`` used by ``VoiceView``.
@available(iOS 15.0, macOS 12.0, *)
public final class DefaultVoiceViewFactory: VoiceViewFactory {
    public static let shared = DefaultVoiceViewFactory()
}
