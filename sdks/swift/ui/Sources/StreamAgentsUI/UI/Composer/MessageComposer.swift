//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import Combine
import StreamCore
import SwiftUI

/// Multi-line prompt composer with optional photo attachments, voice dictation, and send/stop
/// controls, customizable via ``MessageComposerFactory``.
///
/// ## Basic usage
///
/// ```swift
/// MessageComposer(state: state)
/// ```
///
/// ## Custom factory
///
/// ```swift
/// MessageComposer(state: state, composerState: composer, viewFactory: MyComposerFactory())
/// ```
///
/// - Note: Before iOS 16 the text field is a single line, and the attachment button opens the
///   attachment sheet rather than a menu, at full height and with no button that browses the
///   whole photo library.
@available(iOS 15.0, macOS 12.0, *)
public struct MessageComposer<Factory: MessageComposerFactory>: View {
    private let viewFactory: Factory
    @StateObject private var composerState: MessageComposerState
    @StateObject private var speechHandler = SpeechHandler()
    private let state: AgentSessionState

    /// A composer for an `AgentSessionState`. It asks what the person writes, with the reasoning
    /// effort of the chat option they picked, and offers to stop the agent while it answers.
    ///
    /// - Parameters:
    ///   - state: The conversation the person writes in.
    ///   - composerState: Optional external draft/options state. When omitted, the composer owns
    ///     its own ``MessageComposerState``.
    ///   - viewFactory: Factory building the composer's visual slots.
    public init(
        state: AgentSessionState,
        composerState: MessageComposerState? = nil,
        viewFactory: Factory
    ) {
        self.state = state
        _composerState = StateObject(wrappedValue: composerState ?? MessageComposerState())
        self.viewFactory = viewFactory
    }

    public var body: some View {
        MessageComposerContentView(
            viewFactory: viewFactory,
            composerState: composerState,
            speechHandler: speechHandler,
            onMessageSend: { message in
                state.createResponse(
                    message.text,
                    attachments: message.attachments,
                    reasoningEffort: message.chatOption?.reasoningEffort
                )
            },
            onStopGenerating: { state.interrupt() }
        )
        .onReceive(state.$status.map(\.isBusy).removeDuplicates()) { isBusy in
            if composerState.isGenerating != isBusy {
                composerState.isGenerating = isBusy
            }
        }
    }
}

@available(iOS 15.0, macOS 12.0, *)
public extension MessageComposer where Factory == DefaultMessageComposerFactory {
    /// Creates a composer using ``DefaultMessageComposerFactory`` with optional placeholder and
    /// attachment/dictation toggles.
    init(
        state: AgentSessionState,
        placeholder: String? = nil,
        enableAttachments: Bool = true,
        enableVoiceDictation: Bool = true,
        composerState: MessageComposerState? = nil
    ) {
        let factory: DefaultMessageComposerFactory =
            if placeholder == nil && enableAttachments && enableVoiceDictation {
                .shared
            } else {
                DefaultMessageComposerFactory(
                    placeholder: placeholder,
                    enableAttachments: enableAttachments,
                    enableVoiceDictation: enableVoiceDictation
                )
            }
        self.init(
            state: state,
            composerState: composerState,
            viewFactory: factory
        )
    }
}
