import 'dart:ui' show lerpDouble;

import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:stream_agents_ui/stream_agents_ui.dart';
import 'package:stream_core_flutter/core.dart' show StreamTheme;

part 'openui_theme_ai_theme.dart';

/// Gives the OpenUI components below [child] the look in [data]: their
/// colors, spacing, corner radii and text styles.
///
/// A value [data] leaves `null` takes its default, read from the app's
/// `AITheme` and brightness, so OpenUI looks like the rest of the conversation
/// unless an app changes it:
///
/// ```dart
/// OpenUITheme(
///   data: OpenUIThemeData(accent: const Color(0xFFE65100)),
///   child: conversation,
/// )
/// ```
///
/// The components of Stream's design system that OpenUI components are drawn
/// with, which the package uses internally, take the theme's colors, spacing,
/// corner radii and text styles too.
///
/// Nesting one inside another replaces rather than layers, the way [IconTheme]
/// does; use [OpenUITheme.merge] to add to an enclosing scope instead.
class OpenUITheme extends InheritedTheme {
  /// Creates an [OpenUITheme].
  const OpenUITheme({super.key, required this.data, required super.child});

  /// A scope layering [data] over the enclosing [OpenUITheme] rather than
  /// replacing it.
  static Widget merge({Key? key, required OpenUIThemeData data, required Widget child}) => Builder(
    builder: (context) {
      final outer = context.dependOnInheritedWidgetOfExactType<OpenUITheme>()?.data;
      return OpenUITheme(key: key, data: outer?.merge(data) ?? data, child: child);
    },
  );

  /// The look of the OpenUI components below; `null` values take their
  /// defaults.
  final OpenUIThemeData data;

  /// The data of the nearest [OpenUITheme] at [context].
  ///
  /// Never `null`; with no [OpenUITheme] above, every value is `null` and
  /// takes its default from the app's `AITheme` and brightness. Builders of the components
  /// draw with the theme the view resolves from it, and an app that reads
  /// a value resolves it the same way:
  ///
  /// ```dart
  /// final accent = OpenUITheme.of(context).accent ?? AITheme.of(context).primaryColor;
  /// ```
  static OpenUIThemeData of(BuildContext context) {
    return context.dependOnInheritedWidgetOfExactType<OpenUITheme>()?.data ?? const OpenUIThemeData.empty();
  }

  @override
  Widget wrap(BuildContext context, Widget child) => OpenUITheme(data: data, child: child);

  @override
  bool updateShouldNotify(OpenUITheme oldWidget) => oldWidget.data != data;

  @override
  void debugFillProperties(DiagnosticPropertiesBuilder properties) {
    super.debugFillProperties(properties);
    properties.add(DiagnosticsProperty<OpenUIThemeData>('data', data));
  }
}

/// The look of OpenUI components, given to an [OpenUITheme]: the colors, the
/// spacing, the corner radii and the text styles they are drawn with.
///
/// Every field is nullable, and `null` means "use the default", which derives
/// from the app's `AITheme` and brightness at build time, so one instance
/// covers light and dark mode.
///
/// ```dart
/// OpenUIThemeData(accent: const Color(0xFFE65100), cornerRadius: 8)
/// ```
///
/// [copyWith] cannot unset a field: a `null` argument keeps the current value.
@immutable
class OpenUIThemeData with Diagnosticable {
  /// Creates an [OpenUIThemeData].
  ///
  /// The [chartPalette], when given, is the colors of a chart's series, at
  /// least one. The theme keeps its own copy of it.
  OpenUIThemeData({
    this.accent,
    this.onAccent,
    this.text,
    this.secondaryText,
    this.tertiaryText,
    this.surface,
    this.sunkenSurface,
    this.subtleFill,
    this.border,
    this.success,
    this.warning,
    this.error,
    this.info,
    this.neutral,
    List<Color>? chartPalette,
    this.xsSpacing,
    this.sSpacing,
    this.mSpacing,
    this.lSpacing,
    this.xlSpacing,
    this.xxlSpacing,
    this.smallCornerRadius,
    this.mediumCornerRadius,
    this.cornerRadius,
    this.pillCornerRadius,
    this.title,
    this.heading,
    this.body,
    this.bodyLarge,
    this.bodySmall,
    this.caption,
    this.code,
    this.metric,
  }) : assert(chartPalette == null || chartPalette.isNotEmpty, 'An OpenUIThemeData needs at least one chart color.'),
       chartPalette = chartPalette == null ? null : List.unmodifiable(chartPalette);

  /// An [OpenUIThemeData] that overrides nothing.
  const OpenUIThemeData.empty()
    : accent = null,
      onAccent = null,
      text = null,
      secondaryText = null,
      tertiaryText = null,
      surface = null,
      sunkenSurface = null,
      subtleFill = null,
      border = null,
      success = null,
      warning = null,
      error = null,
      info = null,
      neutral = null,
      chartPalette = null,
      xsSpacing = null,
      sSpacing = null,
      mSpacing = null,
      lSpacing = null,
      xlSpacing = null,
      xxlSpacing = null,
      smallCornerRadius = null,
      mediumCornerRadius = null,
      cornerRadius = null,
      pillCornerRadius = null,
      title = null,
      heading = null,
      body = null,
      bodyLarge = null,
      bodySmall = null,
      caption = null,
      code = null,
      metric = null;

  /// The theme of [ai] and [material]: the look of the SDK's own cards, the
  /// counterpart of Swift's `OpenUITheme(appearance:)`: every value set but
  /// [chartPalette], which a chart then takes from its own theme.
  ///
  /// The colors are [ai]'s, and what [ai] leaves unset is [AITheme.light]'s
  /// or [AITheme.dark]'s, by [material]'s brightness: pass
  /// `AITheme.of(context)` for the one the SDK's views draw with. The body
  /// style is [AITheme.assistantTextStyle], the other text styles
  /// [material]'s [TextTheme], all without their colors. The spacing and
  /// corner radii are those of the SDK's own cards.
  ///
  /// A reply defaults to the look of Stream's design system with the
  /// [AITheme]'s colors; give this to the renderer's `theme:` to draw it with
  /// the SDK's card look instead:
  ///
  /// ```dart
  /// OpenUIThemeData.fromAITheme(AITheme.of(context), Theme.of(context)).copyWith(cornerRadius: 4)
  /// ```
  factory OpenUIThemeData.fromAITheme(AITheme ai, ThemeData material) => _fromAITheme(ai, material);

  /// The color of links, selected controls and primary buttons.
  ///
  /// Defaults to the Stream theme's `accentPrimary`.
  final Color? accent;

  /// The color of text and icons drawn on [accent].
  ///
  /// Defaults to the Stream theme's `textOnAccent`.
  final Color? onAccent;

  /// The color of most text, such as titles and body text.
  ///
  /// Defaults to the Stream theme's `textPrimary`.
  final Color? text;

  /// The color of less prominent text, such as subtitles.
  ///
  /// Defaults to the Stream theme's `textSecondary`.
  final Color? secondaryText;

  /// The color of the least prominent text, such as placeholders.
  ///
  /// Defaults to the Stream theme's `textTertiary`.
  final Color? tertiaryText;

  /// The background of cards.
  ///
  /// Defaults to the Stream theme's `backgroundSurfaceCard`.
  final Color? surface;

  /// The background of parts set into a card, such as a sunken card.
  ///
  /// Defaults to the Stream theme's `backgroundSurface`.
  final Color? sunkenSurface;

  /// A light fill, such as the background of inline code.
  ///
  /// Defaults to the Stream theme's `backgroundSurfaceSubtle`.
  final Color? subtleFill;

  /// The color of borders and dividers.
  ///
  /// Defaults to the Stream theme's `borderDefault`.
  final Color? border;

  /// The color of success, such as a positive change.
  ///
  /// Defaults to the Stream theme's `accentSuccess`.
  final Color? success;

  /// The color of warnings.
  ///
  /// Defaults to the Stream theme's `accentWarning`.
  final Color? warning;

  /// The color of errors and of negative changes.
  ///
  /// Defaults to the Stream theme's `accentError`.
  final Color? error;

  /// The color of information.
  ///
  /// Defaults to the Stream theme's `accentPrimary`.
  final Color? info;

  /// The color of what has no other status color.
  ///
  /// Defaults to the Stream theme's `accentNeutral`.
  final Color? neutral;

  /// The colors of a chart's series, in order.
  ///
  /// Defaults to the series colors of the surrounding `ChartTheme`, and then to eight fixed colors that a brand does
  /// not change, the same as on iOS and Android: `0xFF4078F5`, `0xFF1CB59E`, `0xFFFA9E29`, `0xFFE04A75`, `0xFF8C61ED`,
  /// `0xFF29ADE0`, `0xFF9EB833` and `0xFFED6945`. A chart with more series than colors cycles through them.
  final List<Color>? chartPalette;

  /// The extra small space, in logical pixels.
  ///
  /// Defaults to the Stream theme's `spacing.xxs`.
  final double? xsSpacing;

  /// The small space.
  ///
  /// Defaults to the Stream theme's `spacing.xs`.
  final double? sSpacing;

  /// The medium space, such as between a card's children.
  ///
  /// Defaults to the Stream theme's `spacing.sm`.
  final double? mSpacing;

  /// The large space, such as inside a card.
  ///
  /// Defaults to the Stream theme's `spacing.md`.
  final double? lSpacing;

  /// The extra large space.
  ///
  /// Defaults to the Stream theme's `spacing.xl`.
  final double? xlSpacing;

  /// The largest space.
  ///
  /// Defaults to the Stream theme's `spacing.xxl`.
  final double? xxlSpacing;

  /// The small corner radius, such as of a chip.
  ///
  /// Defaults to the Stream theme's `radius.md`.
  final double? smallCornerRadius;

  /// The medium corner radius, such as of a sunken card.
  ///
  /// Defaults to the Stream theme's `radius.lg`.
  final double? mediumCornerRadius;

  /// The corner radius of cards.
  ///
  /// Defaults to the Stream theme's `radius.xl`.
  final double? cornerRadius;

  /// The corner radius that rounds the ends of a control fully, such as of a tag.
  ///
  /// Defaults to the Stream theme's `radius.max`.
  final double? pillCornerRadius;

  /// The style of titles, such as a card header's title. It sets no color:
  /// components color their text with [text] and the other colors.
  ///
  /// Defaults to the Stream theme's `headingMd`.
  final TextStyle? title;

  /// The style of headings, such as a section's.
  ///
  /// Defaults to the Stream theme's `headingSm`.
  final TextStyle? heading;

  /// The style of body text.
  ///
  /// Defaults to the Stream theme's `bodyDefault`.
  final TextStyle? body;

  /// The style of large body text.
  ///
  /// Defaults to the size of the Stream theme's `headingMd` at the weight of its `bodyDefault`.
  final TextStyle? bodyLarge;

  /// The style of small body text, such as a card header's subtitle.
  ///
  /// Defaults to the Stream theme's `captionDefault`.
  final TextStyle? bodySmall;

  /// The style of captions, the smallest text.
  ///
  /// Defaults to the Stream theme's `metadataDefault`.
  final TextStyle? caption;

  /// The style of code, such as of a code block.
  ///
  /// It doesn't style inline code in Markdown text yet.
  ///
  /// Defaults to a 13-point monospace font.
  // TODO(FLU-1238): pass it to `AIMarkdownBody` once that has a hook for it.
  final TextStyle? code;

  /// The style of metrics, the large numbers of a data card.
  ///
  /// Defaults to 22 points at weight 600.
  final TextStyle? metric;

  static const _defaultCode = TextStyle(
    fontFamily: 'monospace',
    // `monospace` is a font only on Android; elsewhere the first of these
    // that is installed is used.
    fontFamilyFallback: ['Menlo', 'Consolas', 'Roboto Mono', 'DejaVu Sans Mono', 'Courier New'],
    fontSize: 13,
  );

  static const _defaultMetric = TextStyle(fontSize: 22, fontWeight: FontWeight.w600);

  // [style] without its colors.
  static TextStyle _colorless(TextStyle style) {
    return TextStyle(
      inherit: style.inherit,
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

  /// Returns a copy with the given fields replaced. A `null` argument keeps the
  /// current value.
  OpenUIThemeData copyWith({
    Color? accent,
    Color? onAccent,
    Color? text,
    Color? secondaryText,
    Color? tertiaryText,
    Color? surface,
    Color? sunkenSurface,
    Color? subtleFill,
    Color? border,
    Color? success,
    Color? warning,
    Color? error,
    Color? info,
    Color? neutral,
    List<Color>? chartPalette,
    double? xsSpacing,
    double? sSpacing,
    double? mSpacing,
    double? lSpacing,
    double? xlSpacing,
    double? xxlSpacing,
    double? smallCornerRadius,
    double? mediumCornerRadius,
    double? cornerRadius,
    double? pillCornerRadius,
    TextStyle? title,
    TextStyle? heading,
    TextStyle? body,
    TextStyle? bodyLarge,
    TextStyle? bodySmall,
    TextStyle? caption,
    TextStyle? code,
    TextStyle? metric,
  }) {
    return OpenUIThemeData(
      accent: accent ?? this.accent,
      onAccent: onAccent ?? this.onAccent,
      text: text ?? this.text,
      secondaryText: secondaryText ?? this.secondaryText,
      tertiaryText: tertiaryText ?? this.tertiaryText,
      surface: surface ?? this.surface,
      sunkenSurface: sunkenSurface ?? this.sunkenSurface,
      subtleFill: subtleFill ?? this.subtleFill,
      border: border ?? this.border,
      success: success ?? this.success,
      warning: warning ?? this.warning,
      error: error ?? this.error,
      info: info ?? this.info,
      neutral: neutral ?? this.neutral,
      chartPalette: chartPalette ?? this.chartPalette,
      xsSpacing: xsSpacing ?? this.xsSpacing,
      sSpacing: sSpacing ?? this.sSpacing,
      mSpacing: mSpacing ?? this.mSpacing,
      lSpacing: lSpacing ?? this.lSpacing,
      xlSpacing: xlSpacing ?? this.xlSpacing,
      xxlSpacing: xxlSpacing ?? this.xxlSpacing,
      smallCornerRadius: smallCornerRadius ?? this.smallCornerRadius,
      mediumCornerRadius: mediumCornerRadius ?? this.mediumCornerRadius,
      cornerRadius: cornerRadius ?? this.cornerRadius,
      pillCornerRadius: pillCornerRadius ?? this.pillCornerRadius,
      title: title ?? this.title,
      heading: heading ?? this.heading,
      body: body ?? this.body,
      bodyLarge: bodyLarge ?? this.bodyLarge,
      bodySmall: bodySmall ?? this.bodySmall,
      caption: caption ?? this.caption,
      code: code ?? this.code,
      metric: metric ?? this.metric,
    );
  }

  /// Returns this theme with [other]'s set fields layered on top. Like every
  /// other field, a set text style replaces this one's rather than merging
  /// into it.
  OpenUIThemeData merge(OpenUIThemeData? other) {
    if (other == null || identical(this, other)) return this;
    return copyWith(
      accent: other.accent,
      onAccent: other.onAccent,
      text: other.text,
      secondaryText: other.secondaryText,
      tertiaryText: other.tertiaryText,
      surface: other.surface,
      sunkenSurface: other.sunkenSurface,
      subtleFill: other.subtleFill,
      border: other.border,
      success: other.success,
      warning: other.warning,
      error: other.error,
      info: other.info,
      neutral: other.neutral,
      chartPalette: other.chartPalette,
      xsSpacing: other.xsSpacing,
      sSpacing: other.sSpacing,
      mSpacing: other.mSpacing,
      lSpacing: other.lSpacing,
      xlSpacing: other.xlSpacing,
      xxlSpacing: other.xxlSpacing,
      smallCornerRadius: other.smallCornerRadius,
      mediumCornerRadius: other.mediumCornerRadius,
      cornerRadius: other.cornerRadius,
      pillCornerRadius: other.pillCornerRadius,
      title: other.title,
      heading: other.heading,
      body: other.body,
      bodyLarge: other.bodyLarge,
      bodySmall: other.bodySmall,
      caption: other.caption,
      code: other.code,
      metric: other.metric,
    );
  }

  /// Linearly interpolates between two [OpenUIThemeData]s.
  ///
  /// A field only one side sets switches at the midpoint, since `null` means
  /// "use the default" rather than zero or transparent. Chart palettes of the
  /// same length are interpolated color by color; others switch too.
  static OpenUIThemeData lerp(OpenUIThemeData a, OpenUIThemeData b, double t) {
    if (identical(a, b)) return a;
    return OpenUIThemeData(
      accent: _lerpColor(a.accent, b.accent, t),
      onAccent: _lerpColor(a.onAccent, b.onAccent, t),
      text: _lerpColor(a.text, b.text, t),
      secondaryText: _lerpColor(a.secondaryText, b.secondaryText, t),
      tertiaryText: _lerpColor(a.tertiaryText, b.tertiaryText, t),
      surface: _lerpColor(a.surface, b.surface, t),
      sunkenSurface: _lerpColor(a.sunkenSurface, b.sunkenSurface, t),
      subtleFill: _lerpColor(a.subtleFill, b.subtleFill, t),
      border: _lerpColor(a.border, b.border, t),
      success: _lerpColor(a.success, b.success, t),
      warning: _lerpColor(a.warning, b.warning, t),
      error: _lerpColor(a.error, b.error, t),
      info: _lerpColor(a.info, b.info, t),
      neutral: _lerpColor(a.neutral, b.neutral, t),
      chartPalette: _lerpPalette(a.chartPalette, b.chartPalette, t),
      xsSpacing: _lerpDouble(a.xsSpacing, b.xsSpacing, t),
      sSpacing: _lerpDouble(a.sSpacing, b.sSpacing, t),
      mSpacing: _lerpDouble(a.mSpacing, b.mSpacing, t),
      lSpacing: _lerpDouble(a.lSpacing, b.lSpacing, t),
      xlSpacing: _lerpDouble(a.xlSpacing, b.xlSpacing, t),
      xxlSpacing: _lerpDouble(a.xxlSpacing, b.xxlSpacing, t),
      smallCornerRadius: _lerpDouble(a.smallCornerRadius, b.smallCornerRadius, t),
      mediumCornerRadius: _lerpDouble(a.mediumCornerRadius, b.mediumCornerRadius, t),
      cornerRadius: _lerpDouble(a.cornerRadius, b.cornerRadius, t),
      pillCornerRadius: _lerpDouble(a.pillCornerRadius, b.pillCornerRadius, t),
      title: _lerpStyle(a.title, b.title, t),
      heading: _lerpStyle(a.heading, b.heading, t),
      body: _lerpStyle(a.body, b.body, t),
      bodyLarge: _lerpStyle(a.bodyLarge, b.bodyLarge, t),
      bodySmall: _lerpStyle(a.bodySmall, b.bodySmall, t),
      caption: _lerpStyle(a.caption, b.caption, t),
      code: _lerpStyle(a.code, b.code, t),
      metric: _lerpStyle(a.metric, b.metric, t),
    );
  }

  static T? _swap<T>(T? a, T? b, double t) => t < 0.5 ? a : b;

  static Color? _lerpColor(Color? a, Color? b, double t) =>
      a != null && b != null ? Color.lerp(a, b, t) : _swap(a, b, t);

  static TextStyle? _lerpStyle(TextStyle? a, TextStyle? b, double t) =>
      a != null && b != null ? TextStyle.lerp(a, b, t) : _swap(a, b, t);

  static double? _lerpDouble(double? a, double? b, double t) =>
      a != null && b != null ? lerpDouble(a, b, t) : _swap(a, b, t);

  static List<Color>? _lerpPalette(List<Color>? a, List<Color>? b, double t) {
    if (a == null || b == null || a.length != b.length) return _swap(a, b, t);
    return [for (var i = 0; i < a.length; i++) Color.lerp(a[i], b[i], t)!];
  }

  @override
  void debugFillProperties(DiagnosticPropertiesBuilder properties) {
    super.debugFillProperties(properties);
    properties
      ..add(ColorProperty('accent', accent, defaultValue: null))
      ..add(ColorProperty('onAccent', onAccent, defaultValue: null))
      ..add(ColorProperty('text', text, defaultValue: null))
      ..add(ColorProperty('secondaryText', secondaryText, defaultValue: null))
      ..add(ColorProperty('tertiaryText', tertiaryText, defaultValue: null))
      ..add(ColorProperty('surface', surface, defaultValue: null))
      ..add(ColorProperty('sunkenSurface', sunkenSurface, defaultValue: null))
      ..add(ColorProperty('subtleFill', subtleFill, defaultValue: null))
      ..add(ColorProperty('border', border, defaultValue: null))
      ..add(ColorProperty('success', success, defaultValue: null))
      ..add(ColorProperty('warning', warning, defaultValue: null))
      ..add(ColorProperty('error', error, defaultValue: null))
      ..add(ColorProperty('info', info, defaultValue: null))
      ..add(ColorProperty('neutral', neutral, defaultValue: null))
      ..add(IterableProperty<Color>('chartPalette', chartPalette, defaultValue: null))
      ..add(DoubleProperty('xsSpacing', xsSpacing, defaultValue: null))
      ..add(DoubleProperty('sSpacing', sSpacing, defaultValue: null))
      ..add(DoubleProperty('mSpacing', mSpacing, defaultValue: null))
      ..add(DoubleProperty('lSpacing', lSpacing, defaultValue: null))
      ..add(DoubleProperty('xlSpacing', xlSpacing, defaultValue: null))
      ..add(DoubleProperty('xxlSpacing', xxlSpacing, defaultValue: null))
      ..add(DoubleProperty('smallCornerRadius', smallCornerRadius, defaultValue: null))
      ..add(DoubleProperty('mediumCornerRadius', mediumCornerRadius, defaultValue: null))
      ..add(DoubleProperty('cornerRadius', cornerRadius, defaultValue: null))
      ..add(DoubleProperty('pillCornerRadius', pillCornerRadius, defaultValue: null))
      ..add(DiagnosticsProperty<TextStyle>('title', title, defaultValue: null))
      ..add(DiagnosticsProperty<TextStyle>('heading', heading, defaultValue: null))
      ..add(DiagnosticsProperty<TextStyle>('body', body, defaultValue: null))
      ..add(DiagnosticsProperty<TextStyle>('bodyLarge', bodyLarge, defaultValue: null))
      ..add(DiagnosticsProperty<TextStyle>('bodySmall', bodySmall, defaultValue: null))
      ..add(DiagnosticsProperty<TextStyle>('caption', caption, defaultValue: null))
      ..add(DiagnosticsProperty<TextStyle>('code', code, defaultValue: null))
      ..add(DiagnosticsProperty<TextStyle>('metric', metric, defaultValue: null));
  }

  @override
  bool operator ==(Object other) {
    if (identical(this, other)) return true;
    return other is OpenUIThemeData &&
        other.accent == accent &&
        other.onAccent == onAccent &&
        other.text == text &&
        other.secondaryText == secondaryText &&
        other.tertiaryText == tertiaryText &&
        other.surface == surface &&
        other.sunkenSurface == sunkenSurface &&
        other.subtleFill == subtleFill &&
        other.border == border &&
        other.success == success &&
        other.warning == warning &&
        other.error == error &&
        other.info == info &&
        other.neutral == neutral &&
        listEquals(other.chartPalette, chartPalette) &&
        other.xsSpacing == xsSpacing &&
        other.sSpacing == sSpacing &&
        other.mSpacing == mSpacing &&
        other.lSpacing == lSpacing &&
        other.xlSpacing == xlSpacing &&
        other.xxlSpacing == xxlSpacing &&
        other.smallCornerRadius == smallCornerRadius &&
        other.mediumCornerRadius == mediumCornerRadius &&
        other.cornerRadius == cornerRadius &&
        other.pillCornerRadius == pillCornerRadius &&
        other.title == title &&
        other.heading == heading &&
        other.body == body &&
        other.bodyLarge == bodyLarge &&
        other.bodySmall == bodySmall &&
        other.caption == caption &&
        other.code == code &&
        other.metric == metric;
  }

  @override
  int get hashCode => Object.hashAll([
    accent,
    onAccent,
    text,
    secondaryText,
    tertiaryText,
    surface,
    sunkenSurface,
    subtleFill,
    border,
    success,
    warning,
    error,
    info,
    neutral,
    Object.hashAll(chartPalette ?? const <Color>[]),
    xsSpacing,
    sSpacing,
    mSpacing,
    lSpacing,
    xlSpacing,
    xxlSpacing,
    smallCornerRadius,
    mediumCornerRadius,
    cornerRadius,
    pillCornerRadius,
    title,
    heading,
    body,
    bodyLarge,
    bodySmall,
    caption,
    code,
    metric,
  ]);
}

/// The look the [stream] theme gives: every value set from its tokens, but
/// [OpenUIThemeData.chartPalette], which a chart then takes from its own theme.
///
/// Internal to the package.
@internal
OpenUIThemeData openUIStreamDefaults(StreamTheme stream) {
  final colors = stream.colorScheme;
  final text = stream.textTheme;
  final spacing = stream.spacing;
  final radius = stream.radius;
  return OpenUIThemeData(
    accent: colors.accentPrimary,
    onAccent: colors.textOnAccent,
    text: colors.textPrimary,
    secondaryText: colors.textSecondary,
    tertiaryText: colors.textTertiary,
    surface: colors.backgroundSurfaceCard,
    sunkenSurface: colors.backgroundSurface,
    subtleFill: colors.backgroundSurfaceSubtle,
    border: colors.borderDefault,
    success: colors.accentSuccess,
    warning: colors.accentWarning,
    error: colors.accentError,
    info: colors.accentPrimary,
    neutral: colors.accentNeutral,
    xsSpacing: spacing.xxs,
    sSpacing: spacing.xs,
    mSpacing: spacing.sm,
    lSpacing: spacing.md,
    xlSpacing: spacing.xl,
    xxlSpacing: spacing.xxl,
    smallCornerRadius: radius.md.x,
    mediumCornerRadius: radius.lg.x,
    cornerRadius: radius.xl.x,
    pillCornerRadius: radius.max.x,
    title: OpenUIThemeData._colorless(text.headingMd),
    heading: OpenUIThemeData._colorless(text.headingSm),
    body: OpenUIThemeData._colorless(text.bodyDefault),
    bodyLarge: OpenUIThemeData._colorless(text.headingMd.copyWith(fontWeight: text.bodyDefault.fontWeight)),
    bodySmall: OpenUIThemeData._colorless(text.captionDefault),
    caption: OpenUIThemeData._colorless(text.metadataDefault),
    code: OpenUIThemeData._defaultCode,
    metric: OpenUIThemeData._defaultMetric,
  );
}
