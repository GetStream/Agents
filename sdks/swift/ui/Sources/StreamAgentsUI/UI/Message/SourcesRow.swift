//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import StreamCore
import SwiftUI

/// Horizontal row of clickable citation chips rendered for ``MessagePart/Source`` entries on an
/// assistant message.
@available(iOS 15.0, macOS 12.0, *)
public struct SourcesRow: View {
    public let sources: [MessagePart.Source]

    @Injected(\.aiAppearance.colors) private var colors
    @Injected(\.aiAppearance.fonts) private var fonts
    @Injected(\.aiAppearance.tokens.layout) private var layout

    public init(sources: [MessagePart.Source]) {
        self.sources = sources
    }

    public var body: some View {
        let valid = sources.filter {
            ["http", "https"].contains($0.url.scheme?.lowercased()) && $0.url.host != nil
        }
        if !valid.isEmpty {
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: layout.spacingXs) {
                    ForEach(valid) { source in
                        Link(destination: source.url) {
                            HStack(spacing: layout.spacingXxs) {
                                Image(systemName: "link")
                                    .font(fonts.sourceHost.weight(.semibold))
                                    .foregroundStyle(Color(colors.sourceIcon))
                                VStack(alignment: .leading, spacing: layout.spacingXxxs) {
                                    Text(source.title)
                                        .font(fonts.sourceTitle)
                                        .foregroundStyle(Color(colors.sourceTitle))
                                        .lineLimit(1)
                                    if let host = source.url.host {
                                        Text(host)
                                            .font(fonts.sourceHost)
                                            .foregroundStyle(Color(colors.sourceHost))
                                            .lineLimit(1)
                                    }
                                }
                            }
                            .padding(.horizontal, layout.spacingSm)
                            .padding(.vertical, layout.buttonPaddingYSm)
                            .background(
                                Color(colors.sourceBackground),
                                in: RoundedRectangle(cornerRadius: layout.radiusMd, style: .continuous)
                            )
                            .overlay(
                                RoundedRectangle(cornerRadius: layout.radiusMd, style: .continuous)
                                    .strokeBorder(Color(colors.sourceBorder), lineWidth: 1)
                            )
                        }
                    }
                }
            }
        }
    }
}
