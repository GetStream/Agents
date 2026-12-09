//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import StreamAgentsUI
import SwiftUI

/// Renders the limited Markdown subset that A2UI `Text` components may contain.
///
/// The basic catalog only exposes `caption` and `body` text variants, so agents
/// express emphasis and hierarchy with Markdown. HTML, images and links are not
/// part of the supported subset.
@available(iOS 15.0, macOS 12.0, *)
struct A2UIMarkdownText: View {
    let text: String
    let isCaption: Bool

    @Environment(\.a2uiTheme) private var theme

    var body: some View {
        SharedMarkdownView(
            text,
            style: SharedMarkdownStyle(
                fontSize: isCaption ? 12 : nil,
                foregroundColor: isCaption ? theme.secondaryText : nil,
                secondaryForegroundColor: theme.secondaryText,
                borderColor: theme.border,
                blockSpacing: theme.spacing.xs
            ),
            isLinkAllowed: { _ in false }
        )
    }
}
