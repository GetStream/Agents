//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import SwiftUI

// Values by their text, keeping those used lately: a value used again moves to the current
// generation, and the older one is dropped once the current one holds `limit` values.
@available(iOS 15.0, macOS 12.0, *)
package struct RecentValues<Value> {
    package let limit: Int
    private var current: [String: Value] = [:]
    private var previous: [String: Value] = [:]

    package init(limit: Int) {
        self.limit = max(limit, 1)
    }

    package var count: Int { current.count + previous.count }

    package mutating func value(for key: String, make: (String) -> Value) -> Value {
        if let value = current[key] { return value }
        let value = previous.removeValue(forKey: key) ?? make(key)
        if current.count >= limit {
            previous = current
            current = [:]
        }
        current[key] = value
        return value
    }
}

@available(iOS 15.0, macOS 12.0, *)
@MainActor
private enum SharedMarkdownCache {
    private static var parsed = RecentValues<MarkdownContent>(limit: 256)

    static func content(for text: String) -> MarkdownContent {
        parsed.value(for: text) { MarkdownContent($0) }
    }
}

/// Visual tokens for `SharedMarkdownView`, used by OpenUI and A2UI components so they reuse
/// `StreamMarkdownUI` without duplicating Markdown parsers or block renderers.
@available(iOS 15.0, macOS 12.0, *)
package struct SharedMarkdownStyle: Sendable {
    package var fontSize: CGFloat?
    package var fontWeight: Font.Weight?
    package var foregroundColor: Color?
    package var secondaryForegroundColor: Color
    package var borderColor: Color
    package var subtleFillColor: Color
    package var blockSpacing: CGFloat
    package var cornerRadius: CGFloat

    package init(
        fontSize: CGFloat? = nil,
        fontWeight: Font.Weight? = nil,
        foregroundColor: Color? = nil,
        secondaryForegroundColor: Color = .secondary,
        borderColor: Color = .secondary.opacity(0.3),
        subtleFillColor: Color = .secondary.opacity(0.08),
        blockSpacing: CGFloat = 10,
        cornerRadius: CGFloat = 8
    ) {
        self.fontSize = fontSize
        self.fontWeight = fontWeight
        self.foregroundColor = foregroundColor
        self.secondaryForegroundColor = secondaryForegroundColor
        self.borderColor = borderColor
        self.subtleFillColor = subtleFillColor
        self.blockSpacing = blockSpacing
        self.cornerRadius = cornerRadius
    }
}

/// Renders Markdown using `StreamMarkdownUI` with cached parsing, disabled remote image fetching,
/// and link filtering.
@available(iOS 15.0, macOS 12.0, *)
package struct SharedMarkdownView: View {
    private let text: String
    private let style: SharedMarkdownStyle
    private let isLinkAllowed: @Sendable (URL) -> Bool
    private let codeBlock: (@MainActor @Sendable (_ language: String?, _ content: String) -> AnyView)?

    package init(
        _ text: String,
        style: SharedMarkdownStyle = SharedMarkdownStyle(),
        isLinkAllowed: @escaping @Sendable (URL) -> Bool = { _ in false },
        codeBlock: (@MainActor @Sendable (_ language: String?, _ content: String) -> AnyView)? = nil
    ) {
        self.text = text
        self.style = style
        self.isLinkAllowed = isLinkAllowed
        self.codeBlock = codeBlock
    }

    package var body: some View {
        let content = SharedMarkdownCache.content(for: text)
            .loadingImages(.never)
            .filteringLinks(isLinkAllowed)
        Markdown(content)
            .markdownTheme(markdownTheme)
            .frame(maxWidth: .infinity, alignment: .leading)
    }

    private var markdownTheme: Theme {
        let style = self.style
        var theme = Theme.basic
            .text {
                if let size = style.fontSize {
                    FontSize(size)
                }
                if let weight = style.fontWeight {
                    FontWeight(weight)
                }
                if let color = style.foregroundColor {
                    ForegroundColor(color)
                }
            }
            .paragraph { configuration in
                configuration.label
                    .fixedSize(horizontal: false, vertical: true)
                    .markdownMargin(top: .zero, bottom: style.blockSpacing)
            }
            .heading1 { configuration in
                configuration.label
                    .markdownMargin(top: style.blockSpacing * 0.5, bottom: style.blockSpacing)
                    .markdownTextStyle {
                        FontWeight(.bold)
                        FontSize(.em(1.3))
                    }
            }
            .heading2 { configuration in
                configuration.label
                    .markdownMargin(top: style.blockSpacing * 0.4, bottom: style.blockSpacing)
                    .markdownTextStyle {
                        FontWeight(.semibold)
                        FontSize(.em(1.18))
                    }
            }
            .heading3 { configuration in
                configuration.label
                    .markdownMargin(top: style.blockSpacing * 0.3, bottom: style.blockSpacing)
                    .markdownTextStyle {
                        FontWeight(.semibold)
                        FontSize(.em(1.05))
                    }
            }
            .blockquote { configuration in
                HStack(alignment: .top, spacing: 12) {
                    RoundedRectangle(cornerRadius: 2)
                        .fill(style.borderColor)
                        .frame(width: 3)
                    configuration.label
                        .markdownTextStyle {
                            ForegroundColor(style.secondaryForegroundColor)
                        }
                }
                .fixedSize(horizontal: false, vertical: true)
                .markdownMargin(top: .zero, bottom: style.blockSpacing)
            }
            .table { configuration in
                ScrollView(.horizontal, showsIndicators: false) {
                    configuration.label
                        .overlay(
                            RoundedRectangle(cornerRadius: style.cornerRadius)
                                .stroke(style.borderColor, lineWidth: 0.5)
                        )
                        .clipShape(RoundedRectangle(cornerRadius: style.cornerRadius))
                }
                .markdownMargin(top: .zero, bottom: style.blockSpacing)
            }
            .tableCell { configuration in
                configuration.label
                    .markdownTextStyle {
                        if configuration.row == 0 {
                            FontWeight(.semibold)
                        }
                    }
                    .fixedSize(horizontal: false, vertical: true)
                    .padding(.horizontal, 12)
                    .padding(.vertical, 8)
                    .background(configuration.row == 0 ? style.subtleFillColor : .clear)
            }
            .thematicBreak {
                Divider().markdownMargin(top: style.blockSpacing * 0.5, bottom: style.blockSpacing)
            }

        if let codeBlock {
            theme = theme.codeBlock { configuration in
                codeBlock(configuration.language, configuration.content)
                    .markdownMargin(top: .zero, bottom: style.blockSpacing)
            }
        }
        return theme
    }
}
