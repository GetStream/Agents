//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import StreamCore
import SwiftUI

/// The person's past conversations with an agent under a New chat button, the list
/// ``ChatHistoryDrawer`` slides in. Each row is a conversation's title, or what was first asked in
/// it, and when it was last active; the open one is marked. More load as it scrolls to its end, and
/// pulling it down reads it again.
@available(iOS 15.0, macOS 12.0, *)
public struct ChatHistoryList: View {
    @ObservedObject public var history: ChatHistory
    /// Called once a conversation was opened, or a new chat started, from the list.
    public let onSelect: @MainActor () -> Void

    @Injected(\.aiAppearance.tokens.colors) private var tokenColors
    @Injected(\.aiAppearance.tokens.fonts) private var tokenFonts
    @Injected(\.aiAppearance.tokens.layout) private var layout
    @Environment(\.dynamicTypeSize) private var dynamicTypeSize

    public init(history: ChatHistory, onSelect: @escaping @MainActor () -> Void = {}) {
        self.history = history
        self.onSelect = onSelect
    }

    public var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Button {
                history.startNewChat()
                onSelect()
            } label: {
                Label(L10n.ChatHistory.newChat, systemImage: "square.and.pencil")
                    .font(tokenFonts.bodyBold)
                    .foregroundStyle(Color(tokenColors.textPrimary))
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(.horizontal, layout.spacingMd)
                    .padding(.vertical, layout.spacingSm)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)

            if history.conversations.isEmpty {
                placeholder
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                list
            }
        }
        .task {
            if !history.hasRead { await history.reload() }
        }
    }

    private var list: some View {
        List {
            ForEach(history.conversations) { session in
                row(session)
                    .listRowInsets(
                        EdgeInsets(top: 0, leading: layout.spacingXs, bottom: 0, trailing: layout.spacingXs))
            }
            if history.failure != nil {
                failed
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, layout.spacingSm)
            } else if history.hasMore {
                ProgressView()
                    .tint(Color(tokenColors.accentPrimary))
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, layout.spacingSm)
                    .listRowSeparator(.hidden)
                    .listRowBackground(Color.clear)
                    // Again for each page, should the one before leave this in view.
                    .task(id: history.conversations.count) { await history.loadMore() }
            }
        }
        .listStyle(.plain)
        .modifier(ClearListBackground())
        .refreshable { await history.reload() }
    }

    private func row(_ session: Session) -> some View {
        let isSelected = session.id == history.selectedID
        return Button {
            history.open(session)
            onSelect()
        } label: {
            rowText(session, isSelected: isSelected)
                .padding(.horizontal, layout.spacingSm)
                .padding(.vertical, layout.spacingSm)
                .background(
                    isSelected ? Color(tokenColors.backgroundUtilitySelected) : .clear,
                    in: RoundedRectangle(cornerRadius: layout.radiusLg, style: .continuous)
                )
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .listRowSeparator(.hidden)
        .listRowBackground(Color.clear)
        .accessibilityAddTraits(isSelected ? .isSelected : [])
    }

    @ViewBuilder
    private func rowText(_ session: Session, isSelected: Bool) -> some View {
        let title = Text(history.title(of: session))
            .font(isSelected ? tokenFonts.bodyBold : tokenFonts.body)
            .foregroundStyle(Color(tokenColors.textPrimary))
        let lastActive = Text(chatHistoryLastActive(session.lastResponseAt ?? session.createdAt))
            .font(tokenFonts.footnote)
            .foregroundStyle(Color(tokenColors.textSecondary))
            .lineLimit(1)
        if dynamicTypeSize.isAccessibilitySize {
            // Beside the date, the title would keep a word or two.
            VStack(alignment: .leading, spacing: layout.spacingXxs) {
                title.lineLimit(2)
                lastActive
            }
            .frame(maxWidth: .infinity, alignment: .leading)
        } else {
            HStack(spacing: layout.spacingSm) {
                title.lineLimit(1)
                Spacer(minLength: layout.spacingXs)
                // The title gives way first.
                lastActive.layoutPriority(1)
            }
        }
    }

    /// What the list shows before it has a conversation: that it is reading, that it couldn't,
    /// or that there are none.
    @ViewBuilder
    private var placeholder: some View {
        if history.failure != nil {
            failed
                .padding(layout.spacingXl)
        } else if history.isLoading || !history.hasRead {
            ProgressView()
                .tint(Color(tokenColors.accentPrimary))
        } else {
            VStack(spacing: layout.spacingXs) {
                Image(systemName: "bubble.left.and.bubble.right")
                    .font(tokenFonts.title2)
                    .foregroundStyle(Color(tokenColors.textTertiary))
                    .padding(.bottom, layout.spacingXxs)
                Text(L10n.ChatHistory.emptyTitle)
                    .font(tokenFonts.headline)
                    .foregroundStyle(Color(tokenColors.textPrimary))
                Text(L10n.ChatHistory.emptyMessage)
                    .font(tokenFonts.subheadline)
                    .foregroundStyle(Color(tokenColors.textSecondary))
            }
            .multilineTextAlignment(.center)
            .padding(layout.spacingXl)
        }
    }

    private var failed: some View {
        VStack(spacing: layout.spacingXs) {
            Text(L10n.ChatHistory.failed)
                .font(tokenFonts.subheadline)
                .foregroundStyle(Color(tokenColors.textSecondary))
                .multilineTextAlignment(.center)
            Button(L10n.ChatHistory.retry) {
                Task { await history.retry() }
            }
            .font(tokenFonts.subheadlineBold)
            .foregroundStyle(Color(tokenColors.accentPrimary))
        }
        .listRowSeparator(.hidden)
        .listRowBackground(Color.clear)
    }
}

/// Lets the drawer's own background show behind the list, where the system allows it.
@available(iOS 15.0, macOS 12.0, *)
private struct ClearListBackground: ViewModifier {
    func body(content: Content) -> some View {
        if #available(iOS 16.0, macOS 13.0, *) {
            content.scrollContentBackground(.hidden)
        } else {
            content
        }
    }
}
