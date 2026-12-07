//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import StreamCore
import SwiftUI

/// The messages of an AI conversation, oldest first.
///
/// The conversation starts at the top of the list and grows down. When the person sends a
/// message, the list scrolls it to the top, and the reply streams in below it without moving
/// anything on screen. A conversation that loads, or replaces the one shown, opens at its end,
/// and a button brings the end back into view whenever it is out of it.
///
/// Each message the person sends starts a turn: that message and the replies after it. The
/// latest turn is at least as tall as the list, so its message can always reach the top.
///
/// It follows an `AgentSessionState`'s conversation as it changes, with the views of an
/// ``AIConversationViewFactory``:
///
/// ```swift
/// AIConversationView(
///     state: state,
///     footer: {
///         if case let .error(message, _, true) = state.status {
///             RetryButton(message: message) { state.retry() }
///         }
///     },
///     emptyContent: {
///         Text("How can I help?")
///     }
/// )
/// ```
///
/// Place the composer below the list, or over it with `safeAreaInset(edge: .bottom)`, so the
/// list knows how much of it is visible.
@available(iOS 15.0, macOS 12.0, *)
public struct AIConversationView<
    Factory: AIConversationViewFactory,
    Renderers: AIUIRendererList,
    Footer: View,
    EmptyContent: View
>: View {
    @ObservedObject var state: AgentSessionState
    let ui: AIUIHost<Renderers>?
    let actions: AIConversationActions
    let viewFactory: Factory
    var footer: () -> Footer
    var emptyContent: () -> EmptyContent

    // Where the turns in view are, read when what is above them changes.
    @State private var positions = AITurnPositions()
    @State private var clock = AIThinkingClock()
    @State private var tracker = AIPendingMessageTracker()
    // How the person rated replies on this device.
    @StateObject private var ratings = AIRatings()

    @Injected(\.aiAppearance.tokens.layout) private var layout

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
    ///   - viewFactory: The views of the messages, and the actions under each finished reply. By
    ///     default ``AIUserMessageView``, ``AIAssistantMessageView`` and ``AIReplyActionsView``.
    ///   - footer: A view under the latest turn's messages, or under the empty content while
    ///     there are none, such as the conversation's error with a way to retry. It is made again
    ///     each time the conversation changes.
    ///   - emptyContent: What the list shows while there are no messages, centered in it.
    public init(
        state: AgentSessionState,
        ui: AIUIHost<Renderers>?,
        actions: AIConversationActions = .rate,
        viewFactory: Factory = DefaultAIConversationViewFactory.shared,
        @ViewBuilder footer: @escaping () -> Footer = { EmptyView() },
        @ViewBuilder emptyContent: @escaping () -> EmptyContent = { EmptyView() }
    ) {
        self.state = state
        self.ui = ui
        self.actions = actions
        self.viewFactory = viewFactory
        self.footer = footer
        self.emptyContent = emptyContent
    }

    /// Shows an `AgentSessionState`'s conversation with the views of `viewFactory`, and follows it
    /// as it changes.
    ///
    /// - Parameters:
    ///   - state: The conversation, which answers tool calls' questions and sign-ins.
    ///   - actions: What the person can do with a finished reply.
    ///   - viewFactory: The views of the messages, and the actions under each finished reply. By
    ///     default ``AIUserMessageView``, ``AIAssistantMessageView`` and ``AIReplyActionsView``.
    ///   - footer: A view under the latest turn's messages, or under the empty content while
    ///     there are none, such as the conversation's error with a way to retry. It is made again
    ///     each time the conversation changes.
    ///   - emptyContent: What the list shows while there are no messages, centered in it.
    public init(
        state: AgentSessionState,
        actions: AIConversationActions = .rate,
        viewFactory: Factory = DefaultAIConversationViewFactory.shared,
        @ViewBuilder footer: @escaping () -> Footer = { EmptyView() },
        @ViewBuilder emptyContent: @escaping () -> EmptyContent = { EmptyView() }
    ) where Renderers == NoAIUIRenderers {
        self.init(
            state: state,
            ui: nil,
            actions: actions,
            viewFactory: viewFactory,
            footer: footer,
            emptyContent: emptyContent
        )
    }

    public var body: some View {
        let (messages, pending) = tracker.split(state.messages)
        // The rows show only the replies on screen, so the engines take every reply's UI first.
        ui?.receive(messages)
        let entries = tracker.entries(for: messages, pending: pending, canShow: ui?.canShow)
        // A reply being written has no row until it shows something, its UI included.
        let isThinking = state.status.isBusy && (entries.last?.isFromUser ?? true)
        let loadOlder: (@MainActor () async -> Void)? = state.hasOlderMessages
            ? { @MainActor in state.loadOlderMessages() }
            : nil
        let turns = AIMessageTurn.turns(of: entries)
        let above = AIConversationAbove(firstTurnID: turns.first?.id, loadsOlder: loadOlder != nil)
        // Both repeat harmlessly on every update: a turn's thinking starts and ends once, and
        // what is above the turns is noted only when it changes.
        clock.update(
            latest: turns.last.map { clock.key(for: $0.id) },
            isThinking: isThinking,
            hasReplies: (turns.last?.entries.count ?? 0) > 1
        )
        positions.expect(above: above)
        return AIConversationScrollView(
            turnIDs: turns.map(\.id),
            above: above,
            positions: positions,
            content: { height in
                turnList(turns, isThinking: isThinking, loadOlder: loadOlder, height: height)
            }
        )
        .environmentObject(ratings)
    }

    @ViewBuilder
    private func turnList(
        _ turns: [AIMessageTurn],
        isThinking: Bool,
        loadOlder: (@MainActor () async -> Void)?,
        height: CGFloat
    ) -> some View {
        if turns.isEmpty {
            // The footer can say why a first message isn't there, such as an error to retry.
            VStack(spacing: layout.spacingMd) {
                emptyContent()
                footer()
            }
            .padding(.horizontal, layout.spacingMd)
            .frame(maxWidth: .infinity, minHeight: height)
        } else {
            turnStack(turns, isThinking: isThinking, loadOlder: loadOlder, height: height)
        }
    }

    // The turns, the latest at least as tall as the list, after a spinner while older messages
    // can still load.
    private func turnStack(
        _ turns: [AIMessageTurn],
        isThinking: Bool,
        loadOlder loadOlderMessages: (@MainActor () async -> Void)?,
        height: CGFloat
    ) -> some View {
        LazyVStack(spacing: layout.spacingXs) {
            if let loadOlderMessages {
                OlderMessagesLoadingView(firstTurnID: turns.first?.id, load: loadOlderMessages)
            }
            ForEach(turns) { turn in
                let isLatest = turn.id == turns.last?.id
                VStack(alignment: .leading, spacing: layout.spacingMd) {
                    ForEach(turn.entries) { entry in
                        AIConversationEntryView(
                            entry: entry,
                            factory: viewFactory,
                            host: ui,
                            state: state,
                            actions: actions
                        )
                        .equatable()
                    }
                    if isLatest && isThinking {
                        AIThinkingView()
                    }
                    if isLatest {
                        footer()
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .environment(\.aiThinkingTurn, AIThinkingTurn(clock: clock, key: clock.key(for: turn.id)))
                .padding(.top, layout.spacingMd)
                .frame(minHeight: isLatest ? height : nil, alignment: .top)
                .background {
                    GeometryReader { frame in
                        Color.clear.preference(
                            key: AITurnFrames.self,
                            value: [turn.id: frame.frame(in: .named(AIConversationEnd.space))]
                        )
                    }
                }
            }
        }
        .padding(.horizontal, layout.spacingMd)
        .padding(.bottom, layout.spacingMd)
    }
}
