//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import StreamAgentsCore
import StreamCore
import SwiftUI

/// Fixed-height two-line subtitle band that renders live speech captions without shifting the
/// surrounding voice layout. User speech is italicized.
@available(iOS 15.0, macOS 12.0, *)
public struct VoiceCaptions: View {
    public let caption: VoiceCaption?

    @Injected(\.aiAppearance.tokens.colors) private var tokenColors
    @Injected(\.aiAppearance.tokens.fonts) private var tokenFonts
    @Injected(\.aiAppearance.tokens.layout) private var layout

    public init(caption: VoiceCaption?) {
        self.caption = caption
    }

    public var body: some View {
        let isVisible = caption?.isVisible == true && !(caption?.text.isEmpty ?? true)

        ZStack {
            if let caption, !caption.text.isEmpty {
                let text = caption.isUser ? Text(caption.text).italic() : Text(caption.text)
                text
                    .font(tokenFonts.subheadline)
                    .foregroundStyle(Color(tokenColors.textPrimary))
                    .lineLimit(2)
                    .multilineTextAlignment(.center)
                    .padding(.horizontal, layout.spacingMd)
                    .padding(.vertical, layout.spacingXs)
                    .background(
                        Color(tokenColors.backgroundCoreSurfaceDefault).opacity(0.9),
                        in: RoundedRectangle(cornerRadius: layout.radiusLg, style: .continuous)
                    )
                    .overlay(
                        RoundedRectangle(cornerRadius: layout.radiusLg, style: .continuous)
                            .strokeBorder(Color(tokenColors.borderCoreDefault), lineWidth: 1)
                    )
                    .opacity(isVisible ? 1 : 0)
                    .animation(.easeInOut(duration: 0.25), value: isVisible)
            }
        }
        .frame(maxWidth: .infinity)
        .frame(height: 72)
        .padding(.horizontal, layout.spacingXl)
    }
}
