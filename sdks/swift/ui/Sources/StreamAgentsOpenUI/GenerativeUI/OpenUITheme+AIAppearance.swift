//
// Copyright © 2026 Stream.io Inc. All rights reserved.
//

import StreamAgentsUI
import SwiftUI

@available(iOS 17.0, macOS 14.0, *)
public extension OpenUITheme {
    /// The theme of StreamAgentsUI's `appearance`, so a reply's OpenUI looks like the rest of its
    /// conversation: its accent, text, surface and status colors, its fonts, spacing, corners,
    /// buttons and shadows.
    @MainActor
    init(appearance: AIAppearance) {
        self.init()
        let tokens = appearance.tokens.colors
        colors.accent = Color(tokens.accentPrimary)
        colors.onAccent = Color(tokens.textOnAccent)
        colors.textPrimary = Color(tokens.textPrimary)
        colors.textSecondary = Color(tokens.textSecondary)
        colors.textTertiary = Color(tokens.textTertiary)
        colors.surface = Color(tokens.backgroundCoreElevation1)
        colors.sunkenSurface = Color(tokens.backgroundCoreOnElevation)
        colors.subtleFill = Color(tokens.labelBackgroundNeutral)
        colors.border = Color(tokens.borderCoreDefault)
        colors.success = Color(tokens.accentSuccess)
        colors.warning = Self.warning
        colors.danger = Color(tokens.accentError)
        colors.info = Color(tokens.accentPrimary)
        colors.neutral = Color(tokens.accentNeutral)

        let font = appearance.tokens.fonts
        fonts.titleLarge = font.title2.weight(.bold)
        fonts.title = font.title3.weight(.semibold)
        fonts.heading = font.headline
        fonts.body = font.body
        fonts.bodyLarge = font.title3
        fonts.bodySmall = font.subheadline
        fonts.caption = font.caption1
        fonts.code = font.footnote.monospaced()
        fonts.metric = font.title2.weight(.semibold)

        let layout = appearance.tokens.layout
        spacing.xxs = layout.spacingXxxs
        spacing.xs = layout.spacingXxs
        spacing.s = layout.spacingXs
        spacing.m = layout.spacingSm
        spacing.l = layout.spacingMd
        spacing.xl = layout.spacingXl
        spacing.xxl = layout.spacing2xl
        radius.small = layout.radiusMd
        radius.medium = layout.radiusLg
        radius.large = layout.radiusXl
        radius.pill = layout.radiusMax
        radius.button = layout.buttonRadiusMd
        buttonHeights.extraSmall = layout.buttonVisualHeightXs
        buttonHeights.small = layout.buttonVisualHeightSm
        buttonHeights.medium = layout.buttonVisualHeightMd
        buttonHeights.large = layout.buttonVisualHeightLg
        // A card is raised as StreamAgentsUI raises one, by the first elevation, whose light and
        // dark shadows differ only in their color.
        let light = layout.lightElevation1.color
        let dark = layout.darkElevation1.color
        cardShadow.color = Color(UIColor { $0.userInterfaceStyle == .dark ? dark : light })
        cardShadow.radius = layout.lightElevation1.blur / 2
        cardShadow.x = layout.lightElevation1.x
        cardShadow.y = layout.lightElevation1.y
    }

    // A darker amber than the design system has: `accentWarning`, its yellow at 200, is too light
    // for an icon on its own tint and tints far less than the other accents, and its darker
    // yellows turn orange, close to the error red. This one has over 3:1 on its own tint, and
    // tints as strongly as the others.
    private static let warning = Color(UIColor { traits in
        traits.userInterfaceStyle == .dark
            ? UIColor(red: 0xDB / 255, green: 0x8B / 255, blue: 0x00 / 255, alpha: 1)
            : UIColor(red: 0xB2 / 255, green: 0x71 / 255, blue: 0x00 / 255, alpha: 1)
    })
}
