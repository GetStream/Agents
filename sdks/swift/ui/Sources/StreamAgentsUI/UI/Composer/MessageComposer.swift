//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import Combine
import StreamCore
import SwiftUI

/// Multi-line prompt composer with optional photo attachments, voice dictation, send/stop
/// controls, and customizable slots via ``AIComposerViewFactory`` or leading/trailing closures.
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
/// MessageComposer(state: state, viewModel: composer, viewFactory: MyFactory())
/// ```
///
/// - Note: Before iOS 16 the text field is a single line, the attachment sheet opens at full
///   height, and the sheet has no button that browses the whole photo library.
@available(iOS 15.0, macOS 12.0, *)
public struct MessageComposer<ComposerFactory: AIComposerViewFactory>: View {
    private let viewFactory: ComposerFactory

    // The view model the composer keeps when it is given none.
    @StateObject var viewModel = AIComposerViewModel()
    // The view model it shows instead, such as its conversation's, which another conversation
    // replaces.
    let followedViewModel: AIComposerViewModel?
    @StateObject var speechHandler: SpeechHandler = .init()
    // The conversation the person writes in, whose answering it shows and stops.
    let state: AgentSessionState

    /// A composer for an `AgentSessionState`. It asks what the person writes, with the reasoning
    /// effort of the chat option they picked, and offers to stop the agent while it answers.
    ///
    /// - Parameters:
    ///   - state: The conversation the person writes in.
    ///   - viewModel: The composer's draft and chat options. Given another one, such as for
    ///     another conversation, it shows that one's draft. Nil keeps one of its own.
    ///   - viewFactory: The composer's views.
    public init(
        state: AgentSessionState,
        viewModel: AIComposerViewModel? = nil,
        viewFactory: ComposerFactory = DefaultAIComposerViewFactory.shared
    ) {
        self.viewFactory = viewFactory
        followedViewModel = viewModel
        self.state = state
    }

    public var body: some View {
        let shown = followedViewModel ?? viewModel
        AIComposerContentView(
            viewFactory: viewFactory,
            viewModel: shown,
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
            // Set only when it changes: setting it at all would make the composer again.
            if shown.isGenerating != isBusy {
                shown.isGenerating = isBusy
            }
        }
    }
}

/// Internal factory used by ``MessageComposer``'s slot-based initializers.
@available(iOS 15.0, macOS 12.0, *)
@MainActor
public struct SlotMessageComposerFactory<LeadingActions: View, TrailingActions: View>: AIComposerViewFactory {
    let placeholder: String?
    let enableAttachments: Bool
    let enableVoiceDictation: Bool
    let leadingActions: (() -> LeadingActions)?
    let trailingActions: (() -> TrailingActions)?

    @ViewBuilder
    public func makeLeadingComposerView(options: AIComposerLeadingViewOptions) -> some View {
        if let leadingActions {
            leadingActions()
        } else if enableAttachments {
            AddAttachmentsButton(onTap: options.onTap)
        }
    }

    @ViewBuilder
    public func makeTrailingComposerView(options: AIComposerTrailingViewOptions) -> some View {
        if let trailingActions {
            trailingActions()
        }
    }

    public func makeComposerInputView(options: AIComposerInputViewOptions) -> some View {
        AIComposerInputView(
            viewModel: options.viewModel,
            speechHandler: options.speechHandler,
            trailingView: makeComposerInputTrailingView(
                options: .init(
                    viewModel: options.viewModel,
                    speechHandler: options.speechHandler
                )
            ),
            placeholder: placeholder,
            onMessageSend: options.onMessageSend,
            onStopGenerating: options.onStopGenerating
        )
    }

    @ViewBuilder
    public func makeComposerInputTrailingView(options: AIComposerInputTrailingViewOptions) -> some View {
        if enableVoiceDictation {
            SpeechToTextButton(speechHandler: options.speechHandler) { newText in
                options.viewModel.text = newText
            }
        }
    }
}

@available(iOS 15.0, macOS 12.0, *)
public extension MessageComposer {
    /// Creates a composer with optional placeholder, attachment/dictation toggles, and custom
    /// leading/trailing action slots.
    init<LeadingActions: View, TrailingActions: View>(
        state: AgentSessionState,
        placeholder: String? = nil,
        enableAttachments: Bool = true,
        enableVoiceDictation: Bool = true,
        viewModel: AIComposerViewModel? = nil,
        leadingActions: (() -> LeadingActions)? = nil,
        trailingActions: (() -> TrailingActions)? = nil
    ) where ComposerFactory == SlotMessageComposerFactory<LeadingActions, TrailingActions> {
        self.init(
            state: state,
            viewModel: viewModel,
            viewFactory: SlotMessageComposerFactory(
                placeholder: placeholder,
                enableAttachments: enableAttachments,
                enableVoiceDictation: enableVoiceDictation,
                leadingActions: leadingActions,
                trailingActions: trailingActions
            )
        )
    }

    /// Creates a composer with optional placeholder and attachment/dictation toggles.
    init(
        state: AgentSessionState,
        placeholder: String? = nil,
        enableAttachments: Bool = true,
        enableVoiceDictation: Bool = true,
        viewModel: AIComposerViewModel? = nil
    ) where ComposerFactory == SlotMessageComposerFactory<EmptyView, EmptyView> {
        self.init(
            state: state,
            placeholder: placeholder,
            enableAttachments: enableAttachments,
            enableVoiceDictation: enableVoiceDictation,
            viewModel: viewModel,
            leadingActions: nil,
            trailingActions: nil
        )
    }
}
