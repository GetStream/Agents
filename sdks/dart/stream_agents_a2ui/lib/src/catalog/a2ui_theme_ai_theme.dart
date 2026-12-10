import 'package:flutter/material.dart';
import 'package:stream_agents_a2ui/src/catalog/a2ui_theme.dart';
import 'package:stream_agents_ui/stream_agents_ui.dart';

/// The corner radius of `stream_agents_ui`'s cards, such as the tool approval
/// card.
const double _cardRadius = 14;

/// A radius larger than any button is tall, so buttons are fully rounded, as
/// Material's filled buttons in `stream_agents_ui`'s cards are.
const double _buttonRadius = 9999;

/// The corner radius of `stream_agents_ui`'s smaller boxes, such as code
/// blocks and sources.
const double _controlRadius = 10;

/// The [A2UIThemeData] of [ai] and [material], with every field set: what
/// [A2UIThemeData.fromAITheme] returns.
A2UIThemeData a2uiThemeDataFromAITheme(AITheme ai, ThemeData material) {
  final text = material.textTheme;
  return A2UIThemeData(
    accent: ai.primaryColor ?? material.colorScheme.primary,
    onAccent: ai.onPrimaryColor ?? material.colorScheme.onPrimary,
    text: ai.textPrimaryColor ?? material.colorScheme.onSurface,
    secondaryText: ai.textSecondaryColor ?? material.colorScheme.onSurfaceVariant,
    // A card is the subtle surface and what is set into it the surface, as
    // the SDK's own cards are drawn and as the source's Stream theme had them:
    // the border is drawn to show against the subtle surface, and in the dark
    // theme it is the surface's own color.
    surface: ai.surfaceSubtleColor ?? material.colorScheme.surfaceContainerLow,
    subtleSurface: ai.surfaceColor ?? material.colorScheme.surfaceContainer,
    border: ai.borderColor ?? material.colorScheme.outline,
    error: ai.errorColor ?? material.colorScheme.error,
    warning: ai.warningColor ?? material.colorScheme.tertiary,
    body: switch (ai.assistantTextStyle) {
      final style? => _colorless(style),
      null => _colorless(text.bodyMedium!, keepsLetterSpacing: false),
    },
    caption: _colorless(text.bodySmall!, keepsLetterSpacing: false),
    label: _colorless(text.labelLarge!, keepsLetterSpacing: false),
    headings: [
      _colorless(text.headlineSmall!.copyWith(fontWeight: FontWeight.w700), keepsLetterSpacing: false),
      _colorless(text.titleLarge!.copyWith(fontWeight: FontWeight.w700), keepsLetterSpacing: false),
      _colorless(text.titleMedium!.copyWith(fontWeight: FontWeight.w600), keepsLetterSpacing: false),
      _colorless(text.titleSmall!.copyWith(fontWeight: FontWeight.w600), keepsLetterSpacing: false),
      _colorless(text.titleSmall!, keepsLetterSpacing: false),
      _colorless(text.labelLarge!.copyWith(fontWeight: FontWeight.w600), keepsLetterSpacing: false),
    ],
    cornerRadius: _cardRadius,
    buttonCornerRadius: _buttonRadius,
    controlCornerRadius: _controlRadius,
  );
}

// [style] without its color, so text drawn with it takes the color around it,
// such as the color of text on a button.
//
// A Material style loses its letter spacing too ([keepsLetterSpacing] false),
// as the source's text styles had none: a row gives a text the width it
// measures, and with letter spacing that width can fall short of the text's
// by a rounding error, wrapping a heading that fits onto a second line.
TextStyle _colorless(TextStyle style, {bool keepsLetterSpacing = true}) {
  return TextStyle(
    inherit: style.inherit,
    backgroundColor: style.backgroundColor,
    fontSize: style.fontSize,
    fontWeight: style.fontWeight,
    fontStyle: style.fontStyle,
    letterSpacing: keepsLetterSpacing ? style.letterSpacing : null,
    wordSpacing: style.wordSpacing,
    textBaseline: style.textBaseline,
    height: style.height,
    leadingDistribution: style.leadingDistribution,
    locale: style.locale,
    shadows: style.shadows,
    fontFeatures: style.fontFeatures,
    fontVariations: style.fontVariations,
    decoration: style.decoration,
    decorationColor: style.decorationColor,
    decorationStyle: style.decorationStyle,
    decorationThickness: style.decorationThickness,
    debugLabel: style.debugLabel,
    fontFamily: style.fontFamily,
    fontFamilyFallback: style.fontFamilyFallback,
    overflow: style.overflow,
  );
}
