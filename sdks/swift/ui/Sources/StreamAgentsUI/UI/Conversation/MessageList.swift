//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import StreamCore
import SwiftUI

/// Scrollable message timeline bound to an ``AgentSessionState``, oldest first.
///
/// The conversation starts at the top of the list and grows down. When the person sends a
/// message, the list scrolls it to the top, and the reply streams in below it without moving
/// anything on screen. A conversation that loads, or replaces the one shown, opens at its end,
/// and a button brings the end back into view whenever it is out of it. A fork shows the
/// conversation it was forked from, up to where its history stops, above its own and read-only
/// (``AgentSessionState/parentMessages``).
///
/// Handles older-message pagination, thinking indicators, active tool calls, turn errors,
/// generative UI, and custom rendering through ``AgentSessionComponentFactory``.
@available(iOS 15.0, macOS 12.0, *)
public struct MessageList<
    Factory: AgentSessionComponentFactory,
    Renderers: AIUIRendererList
>: View {
    @ObservedObject public var state: AgentSessionState
    public let ui: AIUIHost<Renderers>?
    public let actions: MessageListActions
    public let showToolCalls: Bool?
    public let componentFactory: Factory

    // Where the turns in view are, read when what is above them changes.
    @State private var positions = AITurnPositions()
    @State private var clock = AIThinkingClock()
    @State private var tracker = AIPendingMessageTracker()
    // How the person rated replies on this device.
    @StateObject private var ratings = AIRatings()

    @Environment(\.showToolCalls) private var envShowToolCalls
    @Injected(\.aiAppearance.tokens.layout) private var layout

    public init(
        state: AgentSessionState,
        ui: AIUIHost<Renderers>?,
        actions: MessageListActions = [],
        showToolCalls: Bool? = nil,
        componentFactory: Factory = DefaultAgentSessionComponentFactory<NoAIUIRenderers>.shared
    ) {
        self.state = state
        self.ui = ui
        self.actions = actions
        self.showToolCalls = showToolCalls
        self.componentFactory = componentFactory
    }

    public init(
        state: AgentSessionState,
        actions: MessageListActions = [],
        showToolCalls: Bool? = nil,
        componentFactory: Factory = DefaultAgentSessionComponentFactory<NoAIUIRenderers>.shared
    ) where Renderers == NoAIUIRenderers {
        self.init(
            state: state,
            ui: nil,
            actions: actions,
            showToolCalls: showToolCalls,
            componentFactory: componentFactory
        )
    }

    public var body: some View {
        let effectiveShowToolCalls = showToolCalls ?? envShowToolCalls
        let (messages, pending) = tracker.split(state.messages)
        // The rows show only the replies on screen, so the engines take every reply's UI first.
        ui?.receive(messages)
        let entries = tracker.entries(for: messages, pending: pending, canShow: ui?.canShow)
        // A reply being written has no row until it shows something, its UI included.
        let isThinking = state.status.isBusy && (entries.last?.isFromUser ?? true)
        let loadOlder: (@MainActor () async -> Void)? = state.hasOlderMessages
            ? { @MainActor in state.loadOlderMessages() }
            : nil
        // A fork's parent's conversation, above the fork's own: read-only, so no action and no UI
        // to answer.
        let history = AIMessageTurn.turns(
            of: state.parentMessages.filter { !$0.hasEmptyContent }.map {
                MessageListEntry(id: AnyHashable($0.id), message: $0, sentAttachments: [])
            }
        )
        let turns = history + AIMessageTurn.turns(of: entries)
        let above = MessageListAbove(firstTurnID: turns.first?.id, loadsOlder: loadOlder != nil)
        // Both repeat harmlessly on every update: a turn's thinking starts and ends once, and
        // what is above the turns is noted only when it changes.
        clock.update(
            latest: turns.last.map { clock.key(for: $0.id) },
            isThinking: isThinking,
            hasReplies: (turns.last?.entries.count ?? 0) > 1
        )
        positions.expect(above: above)
        return MessageListScrollView(
            turnIDs: turns.map(\.id),
            above: above,
            positions: positions,
            content: { height in
                turnList(
                    turns,
                    history: Set(history.map(\.id)),
                    isThinking: isThinking,
                    loadOlder: loadOlder,
                    effectiveShowToolCalls: effectiveShowToolCalls,
                    height: height
                )
            }
        )
        .environmentObject(ratings)
        .environment(\.showToolCalls, effectiveShowToolCalls)
    }

    @ViewBuilder
    private func turnList(
        _ turns: [AIMessageTurn],
        history: Set<AnyHashable>,
        isThinking: Bool,
        loadOlder: (@MainActor () async -> Void)?,
        effectiveShowToolCalls: Bool,
        height: CGFloat
    ) -> some View {
        if turns.isEmpty {
            // The footer can say why a first message isn't there, such as an error to retry.
            VStack(spacing: layout.spacingMd) {
                componentFactory.makeEmptyView(options: .init())
                componentFactory.makeFooter(options: .init(state: state, showToolCalls: effectiveShowToolCalls))
            }
            .padding(.horizontal, layout.spacingMd)
            .frame(maxWidth: .infinity, minHeight: height)
        } else {
            turnStack(
                turns,
                history: history,
                isThinking: isThinking,
                loadOlder: loadOlder,
                effectiveShowToolCalls: effectiveShowToolCalls,
                height: height
            )
        }
    }

    // The turns, the latest at least as tall as the list, after a spinner while older messages
    // can still load. Those of `history`, the parent's, offer nothing to do.
    private func turnStack(
        _ turns: [AIMessageTurn],
        history: Set<AnyHashable>,
        isThinking: Bool,
        loadOlder loadOlderMessages: (@MainActor () async -> Void)?,
        effectiveShowToolCalls: Bool,
        height: CGFloat
    ) -> some View {
        LazyVStack(spacing: layout.spacingXs) {
            if let loadOlderMessages {
                OlderMessagesLoadingView(firstTurnID: turns.first?.id, load: loadOlderMessages)
            }
            ForEach(turns) { turn in
                let isLatest = turn.id == turns.last?.id
                let isHistory = history.contains(turn.id)
                VStack(alignment: .leading, spacing: layout.spacingMd) {
                    ForEach(turn.entries) { entry in
                        MessageListEntryView(
                            entry: entry,
                            factory: componentFactory,
                            host: isHistory ? nil : ui,
                            state: state,
                            actions: isHistory ? [] : actions
                        )
                        .equatable()
                    }
                    if isLatest && isThinking {
                        AIThinkingView()
                    }
                    if isLatest {
                        componentFactory.makeFooter(options: .init(state: state, showToolCalls: effectiveShowToolCalls))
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
                            value: [turn.id: frame.frame(in: .named(MessageListEnd.space))]
                        )
                    }
                }
            }
        }
        .padding(.horizontal, layout.spacingMd)
        .padding(.bottom, layout.spacingMd)
    }
}

/// Default empty state shown inside ``AgentSessionView`` and ``MessageList`` before any message is
/// sent.
@available(iOS 15.0, macOS 12.0, *)
public struct DefaultSessionEmptyState: View {
    @Injected(\.aiAppearance.tokens.colors) private var tokenColors
    @Injected(\.aiAppearance.tokens.fonts) private var tokenFonts
    @Injected(\.aiAppearance.tokens.layout) private var layout

    public init() {}

    public var body: some View {
        VStack(spacing: layout.spacingXs) {
            Text("How can I help?")
                .font(tokenFonts.title3.weight(.semibold))
                .foregroundStyle(Color(tokenColors.textPrimary))
            Text("Ask anything to start the conversation.")
                .font(tokenFonts.subheadline)
                .foregroundStyle(Color(tokenColors.textSecondary))
        }
        .multilineTextAlignment(.center)
        .padding(layout.spacingXl)
    }
}

/// Default connecting state shown inside ``AgentSessionView`` while the session is opening.
@available(iOS 15.0, macOS 12.0, *)
public struct DefaultSessionConnectingState: View {
    @Injected(\.aiAppearance.tokens.colors) private var tokenColors
    @Injected(\.aiAppearance.tokens.fonts) private var tokenFonts
    @Injected(\.aiAppearance.tokens.layout) private var layout

    public init() {}

    public var body: some View {
        VStack(spacing: layout.spacingSm) {
            ProgressView()
                .tint(Color(tokenColors.accentPrimary))
            Text("Connecting…")
                .font(tokenFonts.subheadline)
                .foregroundStyle(Color(tokenColors.textSecondary))
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }
}

/// Default footer rendered below the latest turn in ``MessageList`` and ``AgentSessionView``:
/// displays live ``AgentSessionState/activeToolCalls`` not yet rendered on the latest reply (and
/// any retryable sign-in failures even when passive tool calls are hidden) plus turn-level errors
/// with Retry / Dismiss actions.
@available(iOS 15.0, macOS 12.0, *)
public struct DefaultSessionFooter: View {
    @ObservedObject public var state: AgentSessionState
    public let showToolCalls: Bool?

    @Environment(\.showToolCalls) private var envShowToolCalls
    @Injected(\.aiAppearance.tokens.colors) private var tokenColors
    @Injected(\.aiAppearance.tokens.fonts) private var tokenFonts
    @Injected(\.aiAppearance.tokens.layout) private var layout

    public init(state: AgentSessionState, showToolCalls: Bool? = nil) {
        self.state = state
        self.showToolCalls = showToolCalls
    }

    public var body: some View {
        let shouldShowToolCalls = showToolCalls ?? envShowToolCalls
        let displayedToolCalls = Self.unrenderedActiveToolCalls(
            activeToolCalls: state.activeToolCalls,
            messages: state.messages,
            showToolCalls: shouldShowToolCalls
        )

        VStack(alignment: .leading, spacing: layout.spacingXs) {
            if case let .thinking(label) = state.status, let label, !label.isEmpty {
                HStack(spacing: layout.spacingXs) {
                    ProgressView()
                        .controlSize(.mini)
                        .tint(Color(tokenColors.accentPrimary))
                    Text(label)
                        .font(tokenFonts.footnote)
                        .foregroundStyle(Color(tokenColors.textSecondary))
                }
            }

            if !displayedToolCalls.isEmpty {
                ToolCallsPanel(
                    toolCalls: displayedToolCalls,
                    showToolCalls: true,
                    onRetryAuthorization: { call in
                        state.retryToolAuthorization(call)
                    }
                )
            }

            if case let .error(message, _, canRetry) = state.status {
                HStack(spacing: layout.spacingXs) {
                    Image(systemName: "exclamationmark.circle.fill")
                        .foregroundStyle(Color(tokenColors.accentError))
                    Text(message)
                        .font(tokenFonts.footnote)
                        .foregroundStyle(Color(tokenColors.textPrimary))
                        .fixedSize(horizontal: false, vertical: true)
                    Spacer(minLength: layout.spacingXs)
                    if canRetry {
                        Button("Retry") { state.retry() }
                            .font(tokenFonts.footnoteBold)
                            .foregroundStyle(Color(tokenColors.accentPrimary))
                    }
                    Button("Dismiss") { state.clearError() }
                        .font(tokenFonts.footnote)
                        .foregroundStyle(Color(tokenColors.textSecondary))
                }
                .padding(.horizontal, layout.spacingSm)
                .padding(.vertical, layout.spacingXs)
                .background(
                    Color(tokenColors.accentError).opacity(0.08),
                    in: RoundedRectangle(cornerRadius: layout.radiusLg, style: .continuous)
                )
                .overlay(
                    RoundedRectangle(cornerRadius: layout.radiusLg, style: .continuous)
                        .strokeBorder(Color(tokenColors.accentError).opacity(0.25), lineWidth: 1)
                )
            }
        }
    }

    /// Returns live tool calls that are not already rendered as `.tool` parts on the latest reply.
    public static func unrenderedActiveToolCalls(
        activeToolCalls: [ToolCall],
        messages: [AIMessage],
        showToolCalls: Bool
    ) -> [ToolCall] {
        let renderedIDs: Set<String> = {
            guard let latestReply = messages.last, latestReply.role == .assistant else { return [] }
            return Set(latestReply.parts.compactMap { part -> String? in
                guard case .tool(let call) = part else { return nil }
                return call.id
            })
        }()
        let pending = activeToolCalls.filter { !renderedIDs.contains($0.id) }
        return showToolCalls ? pending : pending.filter { $0.authorization?.canRetry == true }
    }
}
