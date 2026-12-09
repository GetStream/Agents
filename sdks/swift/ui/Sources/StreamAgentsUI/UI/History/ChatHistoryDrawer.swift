//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import StreamCore
import SwiftUI

/// A conversation with the person's past ones in a drawer beside it, built on ``SidebarView``:
/// ``ChatHistoryList`` slides in from the leading edge when ``ChatHistoryButton`` is tapped or
/// the edge is dragged, and is read again each time it opens. Picking a conversation, or New
/// chat, shows it and closes the drawer.
///
/// With no `content`, it shows the conversation in an ``AgentSessionView`` whose top bar has
/// ``ChatHistoryButton``:
///
/// ```swift
/// @StateObject private var history = ChatHistory(sessions: agents.agent("my-agent").sessions)
///
/// var body: some View {
///     ChatHistoryDrawer(history: history)
/// }
/// ```
///
/// `content` shows the conversation open, such as in a navigation stack of the app's own with
/// ``ChatHistoryButton`` in its toolbar. It is made again for each conversation, so what a screen
/// keeps of one, such as the composer's draft, doesn't carry into the next.
///
/// ```swift
/// var body: some View {
///     ChatHistoryDrawer(history: history) { state in
///         NavigationStack {
///             AgentSessionView(state: state)
///                 .toolbar {
///                     ToolbarItem(placement: .topBarLeading) { ChatHistoryButton(history: history) }
///                 }
///         }
///     }
/// }
/// ```
@available(iOS 15.0, macOS 12.0, *)
public struct ChatHistoryDrawer<Content: View>: View {
    @ObservedObject public var history: ChatHistory
    /// The height at the bottom, such as the composer's, where dragging doesn't move the drawer.
    public let excludedBottomHeight: CGFloat
    public let content: (AgentSessionState) -> Content

    public init(
        history: ChatHistory,
        excludedBottomHeight: CGFloat = 80,
        @ViewBuilder content: @escaping (AgentSessionState) -> Content
    ) {
        self.history = history
        self.excludedBottomHeight = excludedBottomHeight
        self.content = content
    }

    public var body: some View {
        SidebarView(isOpen: $history.isShown, excludedBottomHeight: excludedBottomHeight) {
            ChatHistoryList(history: history) { history.isShown = false }
        } content: {
            content(history.conversation)
                .id(ObjectIdentifier(history.conversation))
        }
        .task(id: history.isShown) {
            guard history.isShown else { return }
            // The drawer slides over the composer without ending its editing.
            UIApplication.shared.sendAction(#selector(UIResponder.resignFirstResponder), to: nil, from: nil, for: nil)
            // The router titles a conversation as it goes.
            await history.reload()
        }
    }
}

/// Opens the ``ChatHistoryDrawer`` of `history`, such as from the navigation bar.
@available(iOS 15.0, macOS 12.0, *)
public struct ChatHistoryButton: View {
    public let history: ChatHistory

    @Injected(\.aiAppearance.tokens.colors) private var tokenColors
    @Injected(\.aiAppearance.tokens.fonts) private var tokenFonts

    public init(history: ChatHistory) {
        self.history = history
    }

    public var body: some View {
        Button {
            history.isShown.toggle()
        } label: {
            Image(systemName: "line.3.horizontal")
                .font(tokenFonts.headline)
                .foregroundStyle(Color(tokenColors.textPrimary))
        }
        .accessibilityLabel(L10n.ChatHistory.show)
    }
}

@available(iOS 15.0, macOS 12.0, *)
public extension ChatHistoryDrawer where Content == AgentSessionView<ChatHistoryComponentFactory> {
    /// Shows the conversation open in an ``AgentSessionView`` whose top bar has
    /// ``ChatHistoryButton``, for a screen with no navigation bar of its own.
    init(history: ChatHistory, suggestions: [String] = []) {
        self.init(history: history) { state in
            AgentSessionView(
                state: state,
                suggestions: suggestions,
                componentFactory: ChatHistoryComponentFactory(history: history)
            )
        }
    }
}

/// ``AgentSessionView``'s default slots, with ``ChatHistoryButton`` at the leading edge of its top
/// bar: what ``ChatHistoryDrawer/init(history:suggestions:)`` shows. An app with a factory of its
/// own puts the button in its ``AgentSessionComponentFactory/makeTopBar(options:)`` the same way.
@available(iOS 15.0, macOS 12.0, *)
public struct ChatHistoryComponentFactory: AgentSessionComponentFactory {
    public let history: ChatHistory

    public init(history: ChatHistory) {
        self.history = history
    }

    public func makeTopBar(options: TopBarOptions) -> some View {
        ChatHistoryTopBar(history: history)
    }
}

/// A bar with ``ChatHistoryButton`` at its leading edge.
@available(iOS 15.0, macOS 12.0, *)
private struct ChatHistoryTopBar: View {
    let history: ChatHistory

    @Injected(\.aiAppearance.tokens.layout) private var layout

    var body: some View {
        HStack {
            ChatHistoryButton(history: history)
                .frame(minWidth: layout.buttonHitTargetMinWidth, minHeight: layout.buttonHitTargetMinHeight)
            Spacer()
        }
        .padding(.horizontal, layout.spacingXs)
    }
}
