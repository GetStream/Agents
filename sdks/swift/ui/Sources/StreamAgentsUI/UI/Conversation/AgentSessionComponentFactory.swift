//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import SwiftUI

/// Customizes every visual slot of ``AgentSessionView`` and ``MessageList``.
///
/// Every method has a default implementation so you only override the slots you want to customize.
/// Each takes one options object, so a slot can be given more later without breaking your factory.
/// ``makeReplyActions(options:)`` returns nothing by default; override it to render
/// ``AIReplyActionsView`` or custom actions.
@available(iOS 15.0, macOS 12.0, *)
@MainActor
public protocol AgentSessionComponentFactory {
    /// The generative-UI renderer list passed to ``makeMessageList(options:)``.
    associatedtype Renderers: AIUIRendererList = NoAIUIRenderers

    // MARK: - Screen & List Chrome

    associatedtype TopBarView: View
    func makeTopBar(options: TopBarOptions) -> TopBarView

    associatedtype EmptyStateView: View
    func makeEmptyView(options: EmptyViewOptions) -> EmptyStateView

    associatedtype ConnectingView: View
    func makeConnectingView(options: ConnectingViewOptions) -> ConnectingView

    associatedtype ConnectionFailedView: View
    func makeConnectionFailedView(options: ConnectionFailedViewOptions) -> ConnectionFailedView

    associatedtype OfflineBannerView: View
    func makeOfflineBanner(options: OfflineBannerOptions) -> OfflineBannerView

    associatedtype FooterView: View
    func makeFooter(options: FooterOptions) -> FooterView

    associatedtype SuggestionsContentView: View
    func makeSuggestionsView(options: SuggestionsViewOptions) -> SuggestionsContentView

    associatedtype MessageListView: View
    func makeMessageList(options: MessageListOptions<Renderers>) -> MessageListView

    associatedtype MessageComposerView: View
    func makeMessageComposer(options: MessageComposerOptions) -> MessageComposerView

    // MARK: - Message Components

    associatedtype UserMessageView: View
    func makeUserMessage(options: UserMessageOptions) -> UserMessageView

    associatedtype AssistantMessageView: View
    func makeAssistantMessage(options: AssistantMessageOptions) -> AssistantMessageView

    associatedtype AttachmentView: View
    func makeAttachment(options: AttachmentOptions) -> AttachmentView

    associatedtype ReplyActionsView: View
    func makeReplyActions(options: ReplyActionsOptions) -> ReplyActionsView

    associatedtype ToolAuthorizationView: View
    func makeToolAuthorization(options: ToolAuthorizationOptions) -> ToolAuthorizationView
}

@available(iOS 15.0, macOS 12.0, *)
public extension AgentSessionComponentFactory {
    func makeTopBar(options: TopBarOptions) -> some View {
        EmptyView()
    }

    func makeEmptyView(options: EmptyViewOptions) -> some View {
        DefaultSessionEmptyState()
    }

    func makeConnectingView(options: ConnectingViewOptions) -> some View {
        DefaultSessionConnectingState()
    }

    func makeConnectionFailedView(options: ConnectionFailedViewOptions) -> some View {
        SessionErrorState(failed: options.failed, onRetry: options.onRetry)
    }

    func makeOfflineBanner(options: OfflineBannerOptions) -> some View {
        OfflineBanner(onRetry: options.onRetry)
    }

    func makeFooter(options: FooterOptions) -> some View {
        DefaultSessionFooter(state: options.state, showToolCalls: options.showToolCalls)
    }

    func makeSuggestionsView(options: SuggestionsViewOptions) -> some View {
        SuggestionsView(suggestions: options.suggestions) { options.onSuggestionTap($0.text) }
    }

    func makeMessageList(options: MessageListOptions<Renderers>) -> some View {
        MessageList(
            state: options.state,
            ui: options.ui,
            showToolCalls: options.showToolCalls,
            componentFactory: self
        )
    }

    func makeMessageComposer(options: MessageComposerOptions) -> some View {
        MessageComposer(state: options.state, composerState: options.composerState)
    }

    func makeUserMessage(options: UserMessageOptions) -> some View {
        UserMessageItem(
            factory: self,
            text: options.text,
            attachments: options.attachments
        )
    }

    func makeAssistantMessage(options: AssistantMessageOptions) -> some View {
        AssistantMessageItem(
            options: options,
            factory: self
        )
    }

    func makeAttachment(options: AttachmentOptions) -> some View {
        AIMessageAttachmentView(attachment: options.attachment)
    }

    func makeReplyActions(options: ReplyActionsOptions) -> some View {
        EmptyView()
    }

    func makeToolAuthorization(options: ToolAuthorizationOptions) -> some View {
        ToolAuthorizationCard(
            authorization: options.authorization,
            onConnect: options.onConnect,
            onDecline: options.onDecline
        )
    }
}

/// Default ``AgentSessionComponentFactory`` used by ``AgentSessionView`` and ``MessageList``.
@available(iOS 15.0, macOS 12.0, *)
public final class DefaultAgentSessionComponentFactory<Renderers: AIUIRendererList>: AgentSessionComponentFactory {
    public init() {}
}

@available(iOS 15.0, macOS 12.0, *)
public extension DefaultAgentSessionComponentFactory where Renderers == NoAIUIRenderers {
    static let shared = DefaultAgentSessionComponentFactory<NoAIUIRenderers>()
}
