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

    @Injected(\.aiAppearance.tokens.colors) private var tokenColors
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
                            HStack(spacing: 6) {
                                Image(systemName: "link")
                                    .font(.caption2.weight(.semibold))
                                    .foregroundStyle(Color(tokenColors.accentPrimary))
                                VStack(alignment: .leading, spacing: 1) {
                                    Text(source.title)
                                        .font(.caption.weight(.medium))
                                        .foregroundStyle(Color(tokenColors.textPrimary))
                                        .lineLimit(1)
                                    if let host = source.url.host {
                                        Text(host)
                                            .font(.caption2)
                                            .foregroundStyle(Color(tokenColors.textSecondary))
                                            .lineLimit(1)
                                    }
                                }
                            }
                            .padding(.horizontal, 10)
                            .padding(.vertical, 6)
                            .background(
                                Color(tokenColors.backgroundCoreSurfaceDefault),
                                in: RoundedRectangle(cornerRadius: layout.radiusMd, style: .continuous)
                            )
                            .overlay(
                                RoundedRectangle(cornerRadius: layout.radiusMd, style: .continuous)
                                    .strokeBorder(Color(tokenColors.borderCoreDefault), lineWidth: 1)
                            )
                        }
                    }
                }
            }
        }
    }
}
