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
    @Injected(\.aiAppearance.images) private var images
    @Injected(\.aiAppearance.tokens.layout) private var layout

    public var body: some View {
        if !suggestions.isEmpty {
            ScrollView(.horizontal, showsIndicators: false) {
                LazyHStack(spacing: layout.spacingXs) {
                    ForEach(suggestions, id: \.self) { option in
                        Button {
                            onMessageSend(.init(text: option))
                        } label: {
                            HStack(alignment: .firstTextBaseline, spacing: layout.spacingXs) {
                                images.suggestion
                                    .foregroundColor(Color(colors.suggestionIcon))
                                    .accessibilityHidden(true)
                                wrapped(
                                    Text(option)
                                        .foregroundColor(Color(colors.suggestionText))
                                        .lineLimit(2)
                                        .multilineTextAlignment(.leading)
                                        .fixedSize(horizontal: false, vertical: true)
                                )
                            }
                            .font(fonts.suggestion)
                            .padding(.horizontal, layout.spacingMd)
                            .padding(.vertical, layout.spacingSm)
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

    // Wraps the text at `itemMaxWidth`. The row proposes no width, with which a frame of only a
    // maximum measures the text as one line and draws it as two, over the card's padding and
    // centred. From iOS 16 the card then hugs the lines the text wrapped to.
    @ViewBuilder
    private func wrapped(_ text: some View) -> some View {
        if #available(iOS 16, macOS 13, *) {
            WrappingWidth(width: itemMaxWidth) { text }
        } else {
            text.frame(width: itemMaxWidth, alignment: .leading)
        }
    }
}

/// Proposes `width` to its view and takes the view's own size, so text wraps at `width` and
/// hugs the lines it wrapped to.
@available(iOS 16.0, macOS 13.0, *)
private struct WrappingWidth: Layout {
    let width: CGFloat

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        subviews.first?.sizeThatFits(ProposedViewSize(width: width, height: nil)) ?? .zero
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        subviews.first?.place(at: bounds.origin, proposal: ProposedViewSize(width: width, height: nil))
    }
}
