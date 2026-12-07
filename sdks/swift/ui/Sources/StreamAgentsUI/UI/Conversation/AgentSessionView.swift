//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import StreamCore
import SwiftUI

/// Drop-in text chat screen backed by an ``AgentSessionState``.
///
/// Orchestrates connection lifecycle (connecting, ready, offline banner, failed with retry),
/// message list, quick-start suggestions, and the prompt composer. Every visual slot can be
/// overridden while preserving the default layout.
@available(iOS 15.0, macOS 12.0, *)
public struct AgentSessionView<
    Factory: SessionComponentFactory,
    Renderers: AIUIRendererList,
    TopBar: View,
    EmptyContent: View,
    ConnectingContent: View,
    ConnectionFailedContent: View,
    Footer: View,
    SuggestionsContent: View,
    MessageListContent: View,
    MessageComposerContent: View
>: View {
    @ObservedObject public var state: AgentSessionState
    public let ui: AIUIHost<Renderers>?
    public let containerColor: Color?
    public let suggestions: [String]
    public let showToolCalls: Bool
    public let componentFactory: Factory
    public let topBar: (_ hasMessages: Bool) -> TopBar
    public let emptyContent: () -> EmptyContent
    public let connectingContent: () -> ConnectingContent
    public let connectionFailedContent: (
        _ failed: SessionConnectionState.Failed,
        _ onRetry: @escaping @MainActor () -> Void
    ) -> ConnectionFailedContent
    public let footer: () -> Footer
    public let suggestionsContent: (
        _ suggestions: [String],
        _ onSuggestionClick: @escaping @MainActor (String) -> Void
    ) -> SuggestionsContent
    public let messageList: () -> MessageListContent
    public let messageComposer: () -> MessageComposerContent

    @Injected(\.aiAppearance.tokens.colors) private var tokenColors

    public init(
        state: AgentSessionState,
        ui: AIUIHost<Renderers>? = nil,
        containerColor: Color? = nil,
        suggestions: [String] = [],
        showToolCalls: Bool = true,
        componentFactory: Factory = DefaultSessionComponentFactory.shared,
        @ViewBuilder topBar: @escaping (_ hasMessages: Bool) -> TopBar,
        @ViewBuilder emptyContent: @escaping () -> EmptyContent,
        @ViewBuilder connectingContent: @escaping () -> ConnectingContent,
        @ViewBuilder connectionFailedContent: @escaping (
            _ failed: SessionConnectionState.Failed,
            _ onRetry: @escaping @MainActor () -> Void
        ) -> ConnectionFailedContent,
        @ViewBuilder footer: @escaping () -> Footer,
        @ViewBuilder suggestionsContent: @escaping (
            _ suggestions: [String],
            _ onSuggestionClick: @escaping @MainActor (String) -> Void
        ) -> SuggestionsContent,
        @ViewBuilder messageList: @escaping () -> MessageListContent,
        @ViewBuilder messageComposer: @escaping () -> MessageComposerContent
    ) {
        self.state = state
        self.ui = ui
        self.containerColor = containerColor
        self.suggestions = suggestions
        self.showToolCalls = showToolCalls
        self.componentFactory = componentFactory
        self.topBar = topBar
        self.emptyContent = emptyContent
        self.connectingContent = connectingContent
        self.connectionFailedContent = connectionFailedContent
        self.footer = footer
        self.suggestionsContent = suggestionsContent
        self.messageList = messageList
        self.messageComposer = messageComposer
    }

    public var body: some View {
        let bg = containerColor ?? Color(tokenColors.backgroundCoreApp)

        VStack(spacing: 0) {
            topBar(state.hasMessages)

            switch state.connection {
            case .connecting:
                connectingContent()
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            case let .failed(message, cause, isOffline):
                connectionFailedContent(
                    SessionConnectionState.Failed(message: message, cause: cause, isOffline: isOffline),
                    { state.retry() }
                )
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            case .idle, .ready:
                if state.isOffline {
                    OfflineBanner(onRetry: { state.retry() })
                }

                messageList()
                    .frame(maxWidth: .infinity, maxHeight: .infinity)

                if !suggestions.isEmpty, !state.hasMessages {
                    suggestionsContent(suggestions) { suggestion in
                        state.createResponse(suggestion)
                    }
                }

                messageComposer()
            }
        }
        .background(bg.ignoresSafeArea())
        .environment(\.showToolCalls, showToolCalls)
    }
}

@available(iOS 15.0, macOS 12.0, *)
public extension AgentSessionView where
    Factory == DefaultSessionComponentFactory,
    Renderers == NoAIUIRenderers,
    TopBar == EmptyView,
    EmptyContent == DefaultSessionEmptyState,
    ConnectingContent == DefaultSessionConnectingState,
    ConnectionFailedContent == SessionErrorState,
    Footer == DefaultConversationFooter,
    SuggestionsContent == Suggestions<DefaultSuggestionChip>,
    MessageListContent == MessageList<
        DefaultSessionComponentFactory,
        NoAIUIRenderers,
        DefaultSessionEmptyState,
        DefaultConversationFooter
    >,
    MessageComposerContent == MessageComposer<DefaultAIComposerViewFactory>
{
    /// Creates a drop-in chat screen with default slots.
    init(
        state: AgentSessionState,
        containerColor: Color? = nil,
        suggestions: [String] = [],
        showToolCalls: Bool = true
    ) {
        self.init(
            state: state,
            ui: nil,
            containerColor: containerColor,
            suggestions: suggestions,
            showToolCalls: showToolCalls,
            componentFactory: .shared,
            topBar: { _ in EmptyView() },
            emptyContent: { DefaultSessionEmptyState() },
            connectingContent: { DefaultSessionConnectingState() },
            connectionFailedContent: { failed, onRetry in
                SessionErrorState(failed: failed, onRetry: onRetry)
            },
            footer: { DefaultConversationFooter(state: state, showToolCalls: showToolCalls) },
            suggestionsContent: { suggestions, onClick in
                Suggestions(suggestions: suggestions, onSuggestionClick: onClick)
            },
            messageList: {
                MessageList<
                    DefaultSessionComponentFactory,
                    NoAIUIRenderers,
                    DefaultSessionEmptyState,
                    DefaultConversationFooter
                >(
                    state: state,
                    ui: nil,
                    actions: [],
                    showToolCalls: showToolCalls,
                    componentFactory: DefaultSessionComponentFactory.shared,
                    emptyContent: { DefaultSessionEmptyState() },
                    footer: { DefaultConversationFooter(state: state, showToolCalls: showToolCalls) }
                )
            },
            messageComposer: {
                MessageComposer(state: state)
            }
        )
    }
}

@available(iOS 15.0, macOS 12.0, *)
public extension AgentSessionView where
    EmptyContent == DefaultSessionEmptyState,
    ConnectingContent == DefaultSessionConnectingState,
    ConnectionFailedContent == SessionErrorState,
    Footer == DefaultConversationFooter,
    SuggestionsContent == Suggestions<DefaultSuggestionChip>,
    MessageListContent == MessageList<
        Factory,
        Renderers,
        DefaultSessionEmptyState,
        DefaultConversationFooter
    >,
    MessageComposerContent == MessageComposer<DefaultAIComposerViewFactory>
{
    /// Creates a chat screen with a custom top bar, component factory, and optional generative UI
    /// host while keeping default list, composer, empty, connecting, error, and suggestion slots.
    init(
        state: AgentSessionState,
        ui: AIUIHost<Renderers>?,
        containerColor: Color? = nil,
        suggestions: [String] = [],
        showToolCalls: Bool = true,
        componentFactory: Factory,
        @ViewBuilder topBar: @escaping (_ hasMessages: Bool) -> TopBar
    ) {
        self.init(
            state: state,
            ui: ui,
            containerColor: containerColor,
            suggestions: suggestions,
            showToolCalls: showToolCalls,
            componentFactory: componentFactory,
            topBar: topBar,
            emptyContent: { DefaultSessionEmptyState() },
            connectingContent: { DefaultSessionConnectingState() },
            connectionFailedContent: { failed, onRetry in
                SessionErrorState(failed: failed, onRetry: onRetry)
            },
            footer: { DefaultConversationFooter(state: state, showToolCalls: showToolCalls) },
            suggestionsContent: { suggestions, onClick in
                Suggestions(suggestions: suggestions, onSuggestionClick: onClick)
            },
            messageList: {
                MessageList(
                    state: state,
                    ui: ui,
                    actions: [],
                    showToolCalls: showToolCalls,
                    componentFactory: componentFactory,
                    emptyContent: { DefaultSessionEmptyState() },
                    footer: { DefaultConversationFooter(state: state, showToolCalls: showToolCalls) }
                )
            },
            messageComposer: {
                MessageComposer(state: state)
            }
        )
    }
}

@available(iOS 15.0, macOS 12.0, *)
public extension AgentSessionView where
    Factory == DefaultSessionComponentFactory,
    Renderers == NoAIUIRenderers,
    EmptyContent == DefaultSessionEmptyState,
    ConnectingContent == DefaultSessionConnectingState,
    ConnectionFailedContent == SessionErrorState,
    Footer == DefaultConversationFooter,
    SuggestionsContent == Suggestions<DefaultSuggestionChip>,
    MessageListContent == MessageList<
        DefaultSessionComponentFactory,
        NoAIUIRenderers,
        DefaultSessionEmptyState,
        DefaultConversationFooter
    >,
    MessageComposerContent == MessageComposer<DefaultAIComposerViewFactory>
{
    /// Creates a chat screen with a custom top bar and default list, composer, empty, connecting,
    /// error, and suggestion slots.
    init(
        state: AgentSessionState,
        containerColor: Color? = nil,
        suggestions: [String] = [],
        showToolCalls: Bool = true,
        @ViewBuilder topBar: @escaping (_ hasMessages: Bool) -> TopBar
    ) {
        self.init(
            state: state,
            ui: nil,
            containerColor: containerColor,
            suggestions: suggestions,
            showToolCalls: showToolCalls,
            componentFactory: DefaultSessionComponentFactory.shared,
            topBar: topBar
        )
    }
}
