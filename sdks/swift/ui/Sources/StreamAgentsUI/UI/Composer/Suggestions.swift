//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import StreamCore
import SwiftUI

/// Horizontal scrollable row of quick-start prompt chips. Renders nothing when `suggestions` is
/// empty.
@available(iOS 15.0, macOS 12.0, *)
public struct Suggestions<ChipContent: View>: View {
    public let suggestions: [String]
    public let onSuggestionClick: @MainActor (String) -> Void
    public let chipContent: (_ suggestion: String, _ onClick: @escaping @MainActor () -> Void) -> ChipContent

    @Injected(\.aiAppearance.tokens.layout) private var layout

    public init(
        suggestions: [String],
        onSuggestionClick: @escaping @MainActor (String) -> Void,
        @ViewBuilder chipContent: @escaping (_ suggestion: String, _ onClick: @escaping @MainActor () -> Void) -> ChipContent
    ) {
        self.suggestions = suggestions
        self.onSuggestionClick = onSuggestionClick
        self.chipContent = chipContent
    }

    public var body: some View {
        if !suggestions.isEmpty {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: layout.spacingXs) {
                    ForEach(suggestions, id: \.self) { suggestion in
                        chipContent(suggestion) {
                            onSuggestionClick(suggestion)
                        }
                    }
                }
                .padding(.horizontal, layout.spacingMd)
                .padding(.vertical, 6)
            }
        }
    }
}

@available(iOS 15.0, macOS 12.0, *)
public extension Suggestions where ChipContent == DefaultSuggestionChip {
    init(
        suggestions: [String],
        onSuggestionClick: @escaping @MainActor (String) -> Void
    ) {
        self.init(
            suggestions: suggestions,
            onSuggestionClick: onSuggestionClick,
            chipContent: { suggestion, onClick in
                DefaultSuggestionChip(suggestion: suggestion, onClick: onClick)
            }
        )
    }
}

/// Default rounded pill chip rendered by ``Suggestions``.
@available(iOS 15.0, macOS 12.0, *)
public struct DefaultSuggestionChip: View {
    public let suggestion: String
    public let onClick: @MainActor () -> Void

    @Injected(\.aiAppearance.colors) private var colors
    @Injected(\.aiAppearance.fonts) private var fonts
    @Injected(\.aiAppearance.tokens.colors) private var tokenColors
    @Injected(\.aiAppearance.tokens.layout) private var layout

    public init(suggestion: String, onClick: @escaping @MainActor () -> Void) {
        self.suggestion = suggestion
        self.onClick = onClick
    }

    public var body: some View {
        Button(action: onClick) {
            Text(suggestion)
                .font(fonts.suggestion)
                .foregroundStyle(Color(colors.suggestionText))
                .lineLimit(2)
                .multilineTextAlignment(.leading)
                .padding(.horizontal, 14)
                .padding(.vertical, 9)
                .background(
                    Color(colors.suggestionBackground),
                    in: RoundedRectangle(cornerRadius: layout.radiusXl, style: .continuous)
                )
                .overlay(
                    RoundedRectangle(cornerRadius: layout.radiusXl, style: .continuous)
                        .strokeBorder(Color(tokenColors.borderCoreDefault), lineWidth: 1)
                )
        }
        .buttonStyle(.plain)
    }
}
