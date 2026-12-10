part of 'openui_theme.dart';

// The spacing and corner radii of the SDK's own cards, such as its tool
// approval card: 14 inside a card and for its corners, 10 for the corners of
// what is set into one.
const _xsSpacing = 4.0;
const _sSpacing = 8.0;
const _mSpacing = 12.0;
const _lSpacing = 14.0;
const _xlSpacing = 24.0;
const _xxlSpacing = 32.0;
const _smallCornerRadius = 8.0;
const _mediumCornerRadius = 10.0;
const _cornerRadius = 14.0;
const _pillCornerRadius = 999.0;

// The look [ai] gives under the Material theme [material]; see
// [OpenUIThemeData.fromAITheme].
OpenUIThemeData _fromAITheme(AITheme ai, ThemeData material) {
  // What [ai] leaves unset comes from the SDK's own theme of the same brightness.
  final base = material.brightness == Brightness.dark ? AITheme.dark() : AITheme.light();
  // A theme read with `Theme.of` has its sizes already; a [ThemeData] made
  // outside a build gets them from its typography, as `Theme.of` gives them.
  final text = material.typography.englishLike.merge(material.textTheme);
  final accent = ai.primaryColor ?? base.primaryColor!;
  return OpenUIThemeData(
    accent: accent,
    onAccent: ai.onPrimaryColor ?? base.onPrimaryColor!,
    text: ai.textPrimaryColor ?? base.textPrimaryColor!,
    secondaryText: ai.textSecondaryColor ?? base.textSecondaryColor!,
    tertiaryText: ai.textTertiaryColor ?? base.textTertiaryColor!,
    // A card is the subtle surface and what is set into it the surface, as
    // the SDK's own cards are drawn and as the source's Stream theme had them:
    // the border is drawn to show against the subtle surface, and in the dark
    // theme it is the surface's own color.
    surface: ai.surfaceSubtleColor ?? base.surfaceSubtleColor!,
    sunkenSurface: ai.surfaceColor ?? base.surfaceColor!,
    subtleFill: ai.surfaceSubtleColor ?? base.surfaceSubtleColor!,
    border: ai.borderColor ?? base.borderColor!,
    success: ai.successColor ?? base.successColor!,
    warning: ai.warningColor ?? base.warningColor!,
    error: ai.errorColor ?? base.errorColor!,
    info: accent,
    neutral: ai.textTertiaryColor ?? base.textTertiaryColor!,
    xsSpacing: _xsSpacing,
    sSpacing: _sSpacing,
    mSpacing: _mSpacing,
    lSpacing: _lSpacing,
    xlSpacing: _xlSpacing,
    xxlSpacing: _xxlSpacing,
    smallCornerRadius: _smallCornerRadius,
    mediumCornerRadius: _mediumCornerRadius,
    cornerRadius: _cornerRadius,
    pillCornerRadius: _pillCornerRadius,
    title: _aiColorless(text.titleMedium!),
    heading: _aiColorless(text.titleSmall!),
    body: _aiColorless(ai.assistantTextStyle ?? text.bodyMedium!),
    bodyLarge: _aiColorless(text.bodyLarge!),
    bodySmall: _aiColorless(text.bodySmall!),
    caption: _aiColorless(text.labelSmall!),
    code: OpenUIThemeData._defaultCode,
    metric: OpenUIThemeData._defaultMetric,
  );
}

// [style] without its colors, inheriting what it leaves unset from the text
// style around, as Material's own text styles don't.
TextStyle _aiColorless(TextStyle style) {
  return TextStyle(
    fontSize: style.fontSize,
    fontWeight: style.fontWeight,
    fontStyle: style.fontStyle,
    letterSpacing: style.letterSpacing,
    wordSpacing: style.wordSpacing,
    textBaseline: style.textBaseline,
    height: style.height,
    leadingDistribution: style.leadingDistribution,
    locale: style.locale,
    fontFamily: style.fontFamily,
    fontFamilyFallback: style.fontFamilyFallback,
    fontFeatures: style.fontFeatures,
    fontVariations: style.fontVariations,
    decoration: style.decoration,
    decorationStyle: style.decorationStyle,
    decorationThickness: style.decorationThickness,
    overflow: style.overflow,
  );
}
