//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import SwiftUI

@available(iOS 15.0, macOS 12.0, *)
public extension AIConversationView {
    /// Shows an `AgentSessionState`'s conversation with the views of `viewFactory`, and follows it
    /// as it changes.
    ///
    /// Each finished reply offers what `actions` allow: to rate it, and the latest to ask its
    /// question again. The factory's default views show these, and views of your own find them in
    /// their options.
    ///
    /// - Parameters:
    ///   - state: The conversation, which answers tool calls' questions and sign-ins.
    ///   - actions: What the person can do with a finished reply.
    ///   - viewFactory: The views of the messages, and the actions under each finished reply.
    ///   - footer: A view under the latest turn's messages, or under the empty content while
    ///     there are none, such as the conversation's error with a way to retry. It is made again
    ///     each time the conversation changes.
    ///   - emptyContent: What the list shows while there are no messages, centered in it.
    init<Factory: AIConversationViewFactory>(
        state: AgentSessionState,
        actions: AIConversationActions = .rate,
        viewFactory: Factory,
        @ViewBuilder footer: @escaping () -> Footer = { EmptyView() },
        @ViewBuilder emptyContent: @escaping () -> EmptyContent = { EmptyView() }
    ) where Message == AIConversationEntry, MessageContent == EquatableView<AIConversationEntryView<Factory>> {
        self.init(
            content: { tracker in
                let (messages, pending) = tracker.split(state.messages)
                let entries = tracker.entries(for: messages, pending: pending)
                return (entries, Self.isThinking(state, entries: entries))
            },
            isSentByCurrentUser: \.isFromUser,
            loadOlderMessages: { state.hasOlderMessages ? { @MainActor in state.loadOlderMessages() } : nil },
            messageContent: { (entry: AIConversationEntry) in
                AIConversationEntryView(entry: entry, factory: viewFactory, state: state, actions: actions)
                    .equatable()
            },
            footer: footer,
            emptyContent: emptyContent,
            changes: AIObservedChanges(state.objectWillChange)
        )
    }

    /// Shows an `AgentSessionState`'s conversation with ``AIUserMessageView``,
    /// ``AIAssistantMessageView`` and, under each finished reply, ``AIReplyActionsView``, and
    /// follows it as it changes.
    ///
    /// - Parameters:
    ///   - state: The conversation, which answers tool calls' questions and sign-ins.
    ///   - actions: What the person can do with a finished reply.
    ///   - footer: A view under the latest turn's messages, or under the empty content while
    ///     there are none, such as the conversation's error with a way to retry. It is made again
    ///     each time the conversation changes.
    ///   - emptyContent: What the list shows while there are no messages, centered in it.
    init(
        state: AgentSessionState,
        actions: AIConversationActions = .rate,
        @ViewBuilder footer: @escaping () -> Footer = { EmptyView() },
        @ViewBuilder emptyContent: @escaping () -> EmptyContent = { EmptyView() }
    ) where Message == AIConversationEntry,
        MessageContent == EquatableView<AIConversationEntryView<DefaultAIConversationViewFactory>> {
        self.init(
            state: state,
            actions: actions,
            viewFactory: DefaultAIConversationViewFactory.shared,
            footer: footer,
            emptyContent: emptyContent
        )
    }
}

@available(iOS 15.0, macOS 12.0, *)
public extension AIConversationView {
    /// Shows an `AgentSessionState`'s conversation with the views of `viewFactory`, and a reply's
    /// generated UI in place of its text, from the renderers of `ui`, and follows it as it changes.
    ///
    /// Each finished reply offers what `actions` allow: to rate it, and the latest to ask its
    /// question again. The factory's default views show these, and views of your own find them in
    /// their options.
    ///
    /// - Parameters:
    ///   - state: The conversation, which answers tool calls' questions and sign-ins.
    ///   - ui: The conversation's generated UI: the renderers of the formats the agent writes, and
    ///     the app's components. A reply whose UI none of them reads shows its text.
    ///   - actions: What the person can do with a finished reply.
    ///   - viewFactory: The views of the messages, and the actions under each finished reply.
    ///   - footer: A view under the latest turn's messages, or under the empty content while
    ///     there are none, such as the conversation's error with a way to retry. It is made again
    ///     each time the conversation changes.
    ///   - emptyContent: What the list shows while there are no messages, centered in it.
    init<Factory: AIConversationViewFactory, Renderers: AIUIRendererList>(
        state: AgentSessionState,
        ui: AIUIHost<Renderers>?,
        actions: AIConversationActions = .rate,
        viewFactory: Factory,
        @ViewBuilder footer: @escaping () -> Footer = { EmptyView() },
        @ViewBuilder emptyContent: @escaping () -> EmptyContent = { EmptyView() }
    ) where Message == AIConversationEntry,
        MessageContent == EquatableView<AIUIConversationEntryView<Factory, Renderers>> {
        self.init(
            content: { tracker in
                let (messages, pending) = tracker.split(state.messages)
                // The rows show only the replies on screen, so the engines take every reply's UI first.
                ui?.receive(messages)
                let entries = tracker.entries(for: messages, pending: pending, canShow: ui?.canShow)
                return (entries, Self.isThinking(state, entries: entries))
            },
            isSentByCurrentUser: \.isFromUser,
            loadOlderMessages: { state.hasOlderMessages ? { @MainActor in state.loadOlderMessages() } : nil },
            messageContent: { (entry: AIConversationEntry) in
                AIUIConversationEntryView(entry: entry, factory: viewFactory, host: ui, state: state, actions: actions)
                    .equatable()
            },
            footer: footer,
            emptyContent: emptyContent,
            changes: AIObservedChanges(state.objectWillChange)
        )
    }

    /// Shows an `AgentSessionState`'s conversation with ``AIUserMessageView``,
    /// ``AIAssistantMessageView`` and, under each finished reply, ``AIReplyActionsView``, and a
    /// reply's generated UI in place of its text, from the renderers of `ui`, and follows it as it
    /// changes.
    ///
    /// - Parameters:
    ///   - state: The conversation, which answers tool calls' questions and sign-ins.
    ///   - ui: The conversation's generated UI: the renderers of the formats the agent writes, and
    ///     the app's components. A reply whose UI none of them reads shows its text.
    ///   - actions: What the person can do with a finished reply.
    ///   - footer: A view under the latest turn's messages, or under the empty content while
    ///     there are none, such as the conversation's error with a way to retry. It is made again
    ///     each time the conversation changes.
    ///   - emptyContent: What the list shows while there are no messages, centered in it.
    init<Renderers: AIUIRendererList>(
        state: AgentSessionState,
        ui: AIUIHost<Renderers>?,
        actions: AIConversationActions = .rate,
        @ViewBuilder footer: @escaping () -> Footer = { EmptyView() },
        @ViewBuilder emptyContent: @escaping () -> EmptyContent = { EmptyView() }
    ) where Message == AIConversationEntry,
        MessageContent == EquatableView<AIUIConversationEntryView<DefaultAIConversationViewFactory, Renderers>> {
        self.init(
            state: state,
            ui: ui,
            actions: actions,
            viewFactory: DefaultAIConversationViewFactory.shared,
            footer: footer,
            emptyContent: emptyContent
        )
    }
}

@available(iOS 15.0, macOS 12.0, *)
private extension AIConversationView {
    // Whether the agent works on the latest question with nothing of its reply to show: a reply
    // being written has no row until it shows something, its UI included, which the state can't
    // tell without the host that reads it.
    @MainActor
    static func isThinking(_ state: AgentSessionState, entries: [AIConversationEntry]) -> Bool {
        guard state.status.isBusy else { return false }
        return entries.last?.isFromUser ?? true
    }
}
