//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import StreamCore
import SwiftUI

/// Horizontal scrollable row of quick-start prompt chips. Renders nothing when `suggestions` is
/// empty.
@available(iOS 15.0, macOS 12.0, *)
public struct SuggestionsView: View {
    public let suggestions: [String]
    public let height: CGFloat
    public let itemMaxWidth: CGFloat
    public let onMessageSend: @MainActor (MessageData) -> Void

    public init(
        suggestions: [String],
        height: CGFloat = 100,
        itemMaxWidth: CGFloat = 160,
        onMessageSend: @escaping @MainActor (MessageData) -> Void
    ) {
        self.suggestions = suggestions
        self.height = height
        self.itemMaxWidth = itemMaxWidth
        self.onMessageSend = onMessageSend
    }

    @Injected(\.aiAppearance.colors) private var colors
    @Injected(\.aiAppearance.fonts) private var fonts
    @Injected(\.aiAppearance.tokens.layout) private var layout

    public var body: some View {
        if !suggestions.isEmpty {
            ScrollView(.horizontal, showsIndicators: false) {
                LazyHStack(spacing: layout.spacingXs) {
                    ForEach(suggestions, id: \.self) { option in
                        Button {
                            onMessageSend(.init(text: option))
                        } label: {
                            Text(option)
                                .font(fonts.suggestion)
                                .foregroundColor(Color(colors.suggestionText))
                                .lineLimit(2)
                                .multilineTextAlignment(.leading)
                                .fixedSize(horizontal: false, vertical: true)
                                .frame(maxWidth: itemMaxWidth)
                                .padding(layout.spacingMd)
                                .background(Color(colors.suggestionBackground))
                                .cornerRadius(layout.radiusXl)
                        }
                        .buttonStyle(.plain)
                    }
                }
                .padding(layout.spacingMd)
            }
            .frame(height: height)
        }
    }
}
