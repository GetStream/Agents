import 'dart:ui' show lerpDouble;

// ignore: deprecated_member_use
import 'package:flutter/material.dart';

/// Material 3 [ThemeExtension] holding visual tokens for Stream Agents chat UI widgets.
///
/// Works seamlessly inside any plain [MaterialApp]: [AITheme.of] resolves unset fields from the
/// ambient [ThemeData] (and Stream's Monochrome + Blue Spark defaults) without requiring any
/// wrapper widget.
@immutable
class AITheme extends ThemeExtension<AITheme> {
  /// Creates an [AITheme].
  const AITheme({
    this.backgroundColor,
    this.surfaceColor,
    this.surfaceSubtleColor,
    this.borderColor,
    this.borderSubtleColor,
    this.primaryColor,
    this.onPrimaryColor,
    this.textPrimaryColor,
    this.textSecondaryColor,
    this.textTertiaryColor,
    this.errorColor,
    this.successColor,
    this.warningColor,
    this.userBubbleColor,
    this.userBubbleTextStyle,
    this.assistantTextStyle,
    this.composerFillColor,
    this.composerBorderColor,
    this.composerIconColor,
    this.composerSendColor,
    this.composerStopColor,
    this.composerActionForegroundColor,
    this.codeBlockBackgroundColor,
    this.codeBlockHeaderColor,
    this.codeBlockTextColor,
    this.codeBlockLabelColor,
    this.reasoningRuleColor,
    this.reasoningAccentColor,
    this.reasoningMaxExpandedHeight,
    this.suggestionBackgroundColor,
    this.suggestionBorderColor,
    this.suggestionTextStyle,
  });

  /// Curated light tokens matching Stream's Monochrome + Blue Spark UI Kit.
  factory AITheme.light({
    Color primary = const Color(0xFF005FFF),
    Color? background,
    Color? surface,
    Color? error,
  }) {
    final effectiveError = error ?? const Color(0xFFD90D10);
    return AITheme(
      backgroundColor: background ?? const Color(0xFFFFFFFF),
      surfaceColor: surface ?? const Color(0xFFEBEEF1),
      surfaceSubtleColor: const Color(0xFFF6F8FA),
      borderColor: const Color(0xFFD5DBE1),
      borderSubtleColor: const Color(0xFFEBEEF1),
      primaryColor: primary,
      onPrimaryColor: _contrastOn(primary),
      textPrimaryColor: const Color(0xFF1A1B25),
      textSecondaryColor: const Color(0xFF414552),
      textTertiaryColor: const Color(0xFF687385),
      errorColor: effectiveError,
      successColor: const Color(0xFF16A34A),
      warningColor: const Color(0xFFD97706),
      userBubbleColor: const Color(0xFFF6F8FA),
      userBubbleTextStyle: const TextStyle(
        color: Color(0xFF1A1B25),
        fontSize: 15,
        height: 1.45,
        fontWeight: FontWeight.w400,
      ),
      assistantTextStyle: const TextStyle(
        color: Color(0xFF1A1B25),
        fontSize: 15,
        height: 1.5,
        fontWeight: FontWeight.w400,
      ),
      composerFillColor: const Color(0xFFFFFFFF),
      composerBorderColor: const Color(0xFFD5DBE1),
      composerIconColor: const Color(0xFF1A1B25),
      composerSendColor: primary,
      composerStopColor: effectiveError,
      composerActionForegroundColor: _contrastOn(primary),
      codeBlockBackgroundColor: const Color(0xFF16181D),
      codeBlockHeaderColor: const Color(0xFF1E2028),
      codeBlockTextColor: const Color(0xFFE6EDF3),
      codeBlockLabelColor: const Color(0xFF9BA3B0),
      reasoningRuleColor: const Color(0xFFD5DBE1),
      reasoningAccentColor: primary,
      reasoningMaxExpandedHeight: 220,
      suggestionBackgroundColor: background ?? const Color(0xFFFFFFFF),
      suggestionBorderColor: const Color(0xFFD5DBE1),
      suggestionTextStyle: const TextStyle(
        color: Color(0xFF414552),
        fontSize: 13,
        fontWeight: FontWeight.w400,
      ),
    );
  }

  /// Curated dark tokens matching Stream's Monochrome + Blue Spark UI Kit.
  factory AITheme.dark({
    Color primary = const Color(0xFF4586FF),
    Color? background,
    Color? surface,
    Color? error,
  }) {
    final effectiveError = error ?? const Color(0xFFFC526A);
    return AITheme(
      backgroundColor: background ?? const Color(0xFF000000),
      surfaceColor: surface ?? const Color(0xFF323232),
      surfaceSubtleColor: const Color(0xFF1C1C1C),
      borderColor: const Color(0xFF323232),
      borderSubtleColor: const Color(0xFF262626),
      primaryColor: primary,
      onPrimaryColor: _contrastOn(primary),
      textPrimaryColor: const Color(0xFFF8F8F8),
      textSecondaryColor: const Color(0xFFD8D8D8),
      textTertiaryColor: const Color(0xFF9E9E9E),
      errorColor: effectiveError,
      successColor: const Color(0xFF22C55E),
      warningColor: const Color(0xFFF59E0B),
      userBubbleColor: const Color(0xFF1C1C1C),
      userBubbleTextStyle: const TextStyle(
        color: Color(0xFFF8F8F8),
        fontSize: 15,
        height: 1.45,
        fontWeight: FontWeight.w400,
      ),
      assistantTextStyle: const TextStyle(
        color: Color(0xFFF8F8F8),
        fontSize: 15,
        height: 1.5,
        fontWeight: FontWeight.w400,
      ),
      composerFillColor: const Color(0xFF1C1C1C),
      composerBorderColor: const Color(0xFF323232),
      composerIconColor: const Color(0xFFF8F8F8),
      composerSendColor: primary,
      composerStopColor: effectiveError,
      composerActionForegroundColor: _contrastOn(primary),
      codeBlockBackgroundColor: const Color(0xFF121418),
      codeBlockHeaderColor: const Color(0xFF1C1F26),
      codeBlockTextColor: const Color(0xFFE6EDF3),
      codeBlockLabelColor: const Color(0xFF9BA3B0),
      reasoningRuleColor: const Color(0xFF323232),
      reasoningAccentColor: primary,
      reasoningMaxExpandedHeight: 220,
      suggestionBackgroundColor: background ?? const Color(0xFF000000),
      suggestionBorderColor: const Color(0xFF323232),
      suggestionTextStyle: const TextStyle(
        color: Color(0xFFD8D8D8),
        fontSize: 13,
        fontWeight: FontWeight.w400,
      ),
    );
  }

  /// One-call brand theme factory that tints a light or dark [AITheme] from a single [primary]
  /// color.
  factory AITheme.brand({
    required Color primary,
    Brightness brightness = Brightness.light,
    Color? background,
    Color? surface,
    Color? error,
  }) => brightness == Brightness.dark
      ? AITheme.dark(primary: primary, background: background, surface: surface, error: error)
      : AITheme.light(primary: primary, background: background, surface: surface, error: error);

  /// Main chat canvas background color.
  final Color? backgroundColor;

  /// Elevated surface color (cards, control buttons).
  final Color? surfaceColor;

  /// Subtle tinted surface color (panels, code/math blocks, user bubble).
  final Color? surfaceSubtleColor;

  /// Standard border color.
  final Color? borderColor;

  /// Subtle hairline border color.
  final Color? borderSubtleColor;

  /// Primary accent color (links, active indicators, primary actions).
  final Color? primaryColor;

  /// Foreground color rendered on top of [primaryColor].
  final Color? onPrimaryColor;

  /// Primary body text color.
  final Color? textPrimaryColor;

  /// Secondary text color (captions, subtitles, metadata).
  final Color? textSecondaryColor;

  /// Tertiary muted text color (timestamps, durations).
  final Color? textTertiaryColor;

  /// Destructive / error accent color.
  final Color? errorColor;

  /// Success accent color (completed tool checks, copied feedback).
  final Color? successColor;

  /// Warning / pending accent color (awaiting approval/authorization).
  final Color? warningColor;

  /// Fill color for user message bubbles.
  final Color? userBubbleColor;

  /// Text style for user message bubble body.
  final TextStyle? userBubbleTextStyle;

  /// Base text style for assistant message body.
  final TextStyle? assistantTextStyle;

  /// Fill color of the composer pill container.
  final Color? composerFillColor;

  /// Border color of the composer pill container.
  final Color? composerBorderColor;

  /// Icon color for secondary composer buttons.
  final Color? composerIconColor;

  /// Fill color for the active send button.
  final Color? composerSendColor;

  /// Fill color for the stop-generating button.
  final Color? composerStopColor;

  /// Icon color inside the send/stop button.
  final Color? composerActionForegroundColor;

  /// Background color for fenced code blocks.
  final Color? codeBlockBackgroundColor;

  /// Header bar background color for fenced code blocks.
  final Color? codeBlockHeaderColor;

  /// Foreground text color for code inside fenced blocks.
  final Color? codeBlockTextColor;

  /// Language label and copy icon color inside code block headers.
  final Color? codeBlockLabelColor;

  /// Vertical accent rail color beside folded or completed reasoning.
  final Color? reasoningRuleColor;

  /// Accent color for the active thinking rail and shimmer highlight.
  final Color? reasoningAccentColor;

  /// Maximum scrollable height of an expanded reasoning panel.
  final double? reasoningMaxExpandedHeight;

  /// Fill color for suggestion chips.
  final Color? suggestionBackgroundColor;

  /// Border color for suggestion chips.
  final Color? suggestionBorderColor;

  /// Label text style for suggestion chips.
  final TextStyle? suggestionTextStyle;

  /// Returns the registered [AITheme] on the nearest [Theme], or `null` if none was registered.
  static AITheme? maybeOf(BuildContext context) => Theme.of(context).extension<AITheme>();

  static final AITheme _defaultLight = AITheme.light();
  static final AITheme _defaultDark = AITheme.dark();

  /// Returns a fully resolved [AITheme], filling any unset fields from the nearest [ThemeData]
  /// and Stream defaults. Never throws in a plain [MaterialApp].
  static AITheme of(BuildContext context) {
    final theme = Theme.of(context);
    final isDark = theme.brightness == Brightness.dark;
    final cs = theme.colorScheme;
    final defaults = isDark ? _defaultDark : _defaultLight;
    final override = theme.extension<AITheme>();

    final primary = override?.primaryColor ?? defaults.primaryColor!;
    final textPrimary = override?.textPrimaryColor ?? cs.onSurface;
    final textSecondary = override?.textSecondaryColor ?? cs.onSurfaceVariant;

    return AITheme(
      backgroundColor: override?.backgroundColor ?? theme.scaffoldBackgroundColor,
      surfaceColor: override?.surfaceColor ?? defaults.surfaceColor,
      surfaceSubtleColor: override?.surfaceSubtleColor ?? defaults.surfaceSubtleColor,
      borderColor: override?.borderColor ?? defaults.borderColor,
      borderSubtleColor: override?.borderSubtleColor ?? defaults.borderSubtleColor,
      primaryColor: primary,
      onPrimaryColor: override?.onPrimaryColor ?? _contrastOn(primary),
      textPrimaryColor: textPrimary,
      textSecondaryColor: textSecondary,
      textTertiaryColor: override?.textTertiaryColor ?? defaults.textTertiaryColor,
      errorColor: override?.errorColor ?? defaults.errorColor,
      successColor: override?.successColor ?? defaults.successColor,
      warningColor: override?.warningColor ?? defaults.warningColor,
      userBubbleColor: override?.userBubbleColor ?? defaults.userBubbleColor,
      userBubbleTextStyle:
          override?.userBubbleTextStyle ??
          defaults.userBubbleTextStyle!.copyWith(color: textPrimary),
      assistantTextStyle:
          override?.assistantTextStyle ?? defaults.assistantTextStyle!.copyWith(color: textPrimary),
      composerFillColor: override?.composerFillColor ?? defaults.composerFillColor,
      composerBorderColor: override?.composerBorderColor ?? defaults.composerBorderColor,
      composerIconColor: override?.composerIconColor ?? textPrimary,
      composerSendColor: override?.composerSendColor ?? primary,
      composerStopColor: override?.composerStopColor ?? override?.errorColor ?? defaults.errorColor,
      composerActionForegroundColor:
          override?.composerActionForegroundColor ??
          _contrastOn(override?.composerSendColor ?? primary),
      codeBlockBackgroundColor:
          override?.codeBlockBackgroundColor ?? defaults.codeBlockBackgroundColor,
      codeBlockHeaderColor: override?.codeBlockHeaderColor ?? defaults.codeBlockHeaderColor,
      codeBlockTextColor: override?.codeBlockTextColor ?? defaults.codeBlockTextColor,
      codeBlockLabelColor: override?.codeBlockLabelColor ?? defaults.codeBlockLabelColor,
      reasoningRuleColor: override?.reasoningRuleColor ?? defaults.reasoningRuleColor,
      reasoningAccentColor: override?.reasoningAccentColor ?? primary,
      reasoningMaxExpandedHeight:
          override?.reasoningMaxExpandedHeight ?? defaults.reasoningMaxExpandedHeight,
      suggestionBackgroundColor:
          override?.suggestionBackgroundColor ?? defaults.suggestionBackgroundColor,
      suggestionBorderColor: override?.suggestionBorderColor ?? defaults.suggestionBorderColor,
      suggestionTextStyle:
          override?.suggestionTextStyle ??
          defaults.suggestionTextStyle!.copyWith(color: textSecondary),
    );
  }

  /// Builds a Material 3 [ThemeData] configured with this [AITheme]'s palette, optional [secondary]
  /// accent, flat [AppBarTheme], and [ThemeData.extensions] (preserving unrelated extensions on
  /// [base] and appending any additional [extensions] such as `VoiceTheme`).
  ///
  /// When [brightness] is omitted, it is inferred from [backgroundColor], then [base], defaulting
  /// to [Brightness.light].
  ThemeData toThemeData({
    Brightness? brightness,
    ThemeData? base,
    Color? secondary,
    List<ThemeExtension<dynamic>> extensions = const [],
  }) {
    final resolvedBrightness =
        brightness ??
        (backgroundColor != null ? ThemeData.estimateBrightnessForColor(backgroundColor!) : null) ??
        base?.brightness ??
        Brightness.light;
    final isDark = resolvedBrightness == Brightness.dark;
    final defaults = isDark ? _defaultDark : _defaultLight;
    final effectiveBase = base ?? (isDark ? ThemeData.dark() : ThemeData.light());

    final effectivePrimary = primaryColor ?? defaults.primaryColor!;
    final effectiveError = errorColor ?? defaults.errorColor!;
    final bg = backgroundColor ?? defaults.backgroundColor!;
    final surface = surfaceColor ?? defaults.surfaceColor!;
    final surfaceSubtle = surfaceSubtleColor ?? defaults.surfaceSubtleColor!;
    final textPrimary = textPrimaryColor ?? defaults.textPrimaryColor!;
    final textSecondary = textSecondaryColor ?? defaults.textSecondaryColor!;
    final border = borderColor ?? defaults.borderColor!;
    final hairline = borderSubtleColor ?? defaults.borderSubtleColor!;

    final baseScheme = base != null && base.brightness == resolvedBrightness
        ? base.colorScheme
        : (isDark ? const ColorScheme.dark() : const ColorScheme.light());

    final overrideTypes = <Object>{type, for (final ext in extensions) ext.type};
    final hasExplicitAITheme = extensions.any((ext) => ext.type == type);

    return effectiveBase.copyWith(
      brightness: resolvedBrightness,
      colorScheme: baseScheme.copyWith(
        brightness: resolvedBrightness,
        primary: effectivePrimary,
        onPrimary: onPrimaryColor ?? _contrastOn(effectivePrimary),
        secondary: secondary ?? (isDark ? const Color(0xFFFFFFFF) : const Color(0xFF1A1B25)),
        onSecondary: secondary != null
            ? _contrastOn(secondary)
            : (isDark ? const Color(0xFF000000) : const Color(0xFFFFFFFF)),
        surface: bg,
        onSurface: textPrimary,
        onSurfaceVariant: textSecondary,
        surfaceContainerLow: surfaceSubtle,
        surfaceContainer: surface,
        surfaceContainerHighest: surface,
        outline: border,
        outlineVariant: hairline,
        error: effectiveError,
        onError: _contrastOn(effectiveError),
      ),
      scaffoldBackgroundColor: bg,
      appBarTheme: AppBarTheme(
        backgroundColor: bg,
        foregroundColor: textPrimary,
        surfaceTintColor: Colors.transparent,
        elevation: 0,
        scrolledUnderElevation: 0,
        centerTitle: true,
        titleTextStyle: TextStyle(
          color: textPrimary,
          fontSize: 16,
          fontWeight: FontWeight.w500,
          letterSpacing: -0.1,
        ),
        shape: Border(bottom: BorderSide(color: hairline)),
      ),
      dividerTheme: DividerThemeData(color: border, thickness: 1, space: 1),
      extensions: [
        for (final ext in effectiveBase.extensions.values)
          if (!overrideTypes.contains(ext.type)) ext,
        if (!hasExplicitAITheme) this,
        ...extensions,
      ],
    );
  }

  @override
  AITheme copyWith({
    Color? backgroundColor,
    Color? surfaceColor,
    Color? surfaceSubtleColor,
    Color? borderColor,
    Color? borderSubtleColor,
    Color? primaryColor,
    Color? onPrimaryColor,
    Color? textPrimaryColor,
    Color? textSecondaryColor,
    Color? textTertiaryColor,
    Color? errorColor,
    Color? successColor,
    Color? warningColor,
    Color? userBubbleColor,
    TextStyle? userBubbleTextStyle,
    TextStyle? assistantTextStyle,
    Color? composerFillColor,
    Color? composerBorderColor,
    Color? composerIconColor,
    Color? composerSendColor,
    Color? composerStopColor,
    Color? composerActionForegroundColor,
    Color? codeBlockBackgroundColor,
    Color? codeBlockHeaderColor,
    Color? codeBlockTextColor,
    Color? codeBlockLabelColor,
    Color? reasoningRuleColor,
    Color? reasoningAccentColor,
    double? reasoningMaxExpandedHeight,
    Color? suggestionBackgroundColor,
    Color? suggestionBorderColor,
    TextStyle? suggestionTextStyle,
  }) => AITheme(
    backgroundColor: backgroundColor ?? this.backgroundColor,
    surfaceColor: surfaceColor ?? this.surfaceColor,
    surfaceSubtleColor: surfaceSubtleColor ?? this.surfaceSubtleColor,
    borderColor: borderColor ?? this.borderColor,
    borderSubtleColor: borderSubtleColor ?? this.borderSubtleColor,
    primaryColor: primaryColor ?? this.primaryColor,
    onPrimaryColor: onPrimaryColor ?? this.onPrimaryColor,
    textPrimaryColor: textPrimaryColor ?? this.textPrimaryColor,
    textSecondaryColor: textSecondaryColor ?? this.textSecondaryColor,
    textTertiaryColor: textTertiaryColor ?? this.textTertiaryColor,
    errorColor: errorColor ?? this.errorColor,
    successColor: successColor ?? this.successColor,
    warningColor: warningColor ?? this.warningColor,
    userBubbleColor: userBubbleColor ?? this.userBubbleColor,
    userBubbleTextStyle: userBubbleTextStyle ?? this.userBubbleTextStyle,
    assistantTextStyle: assistantTextStyle ?? this.assistantTextStyle,
    composerFillColor: composerFillColor ?? this.composerFillColor,
    composerBorderColor: composerBorderColor ?? this.composerBorderColor,
    composerIconColor: composerIconColor ?? this.composerIconColor,
    composerSendColor: composerSendColor ?? this.composerSendColor,
    composerStopColor: composerStopColor ?? this.composerStopColor,
    composerActionForegroundColor:
        composerActionForegroundColor ?? this.composerActionForegroundColor,
    codeBlockBackgroundColor: codeBlockBackgroundColor ?? this.codeBlockBackgroundColor,
    codeBlockHeaderColor: codeBlockHeaderColor ?? this.codeBlockHeaderColor,
    codeBlockTextColor: codeBlockTextColor ?? this.codeBlockTextColor,
    codeBlockLabelColor: codeBlockLabelColor ?? this.codeBlockLabelColor,
    reasoningRuleColor: reasoningRuleColor ?? this.reasoningRuleColor,
    reasoningAccentColor: reasoningAccentColor ?? this.reasoningAccentColor,
    reasoningMaxExpandedHeight: reasoningMaxExpandedHeight ?? this.reasoningMaxExpandedHeight,
    suggestionBackgroundColor: suggestionBackgroundColor ?? this.suggestionBackgroundColor,
    suggestionBorderColor: suggestionBorderColor ?? this.suggestionBorderColor,
    suggestionTextStyle: suggestionTextStyle ?? this.suggestionTextStyle,
  );

  @override
  AITheme lerp(covariant AITheme? other, double t) {
    if (other == null || identical(this, other)) return this;
    return AITheme(
      backgroundColor: Color.lerp(backgroundColor, other.backgroundColor, t),
      surfaceColor: Color.lerp(surfaceColor, other.surfaceColor, t),
      surfaceSubtleColor: Color.lerp(surfaceSubtleColor, other.surfaceSubtleColor, t),
      borderColor: Color.lerp(borderColor, other.borderColor, t),
      borderSubtleColor: Color.lerp(borderSubtleColor, other.borderSubtleColor, t),
      primaryColor: Color.lerp(primaryColor, other.primaryColor, t),
      onPrimaryColor: Color.lerp(onPrimaryColor, other.onPrimaryColor, t),
      textPrimaryColor: Color.lerp(textPrimaryColor, other.textPrimaryColor, t),
      textSecondaryColor: Color.lerp(textSecondaryColor, other.textSecondaryColor, t),
      textTertiaryColor: Color.lerp(textTertiaryColor, other.textTertiaryColor, t),
      errorColor: Color.lerp(errorColor, other.errorColor, t),
      successColor: Color.lerp(successColor, other.successColor, t),
      warningColor: Color.lerp(warningColor, other.warningColor, t),
      userBubbleColor: Color.lerp(userBubbleColor, other.userBubbleColor, t),
      userBubbleTextStyle: TextStyle.lerp(userBubbleTextStyle, other.userBubbleTextStyle, t),
      assistantTextStyle: TextStyle.lerp(assistantTextStyle, other.assistantTextStyle, t),
      composerFillColor: Color.lerp(composerFillColor, other.composerFillColor, t),
      composerBorderColor: Color.lerp(composerBorderColor, other.composerBorderColor, t),
      composerIconColor: Color.lerp(composerIconColor, other.composerIconColor, t),
      composerSendColor: Color.lerp(composerSendColor, other.composerSendColor, t),
      composerStopColor: Color.lerp(composerStopColor, other.composerStopColor, t),
      composerActionForegroundColor: Color.lerp(
        composerActionForegroundColor,
        other.composerActionForegroundColor,
        t,
      ),
      codeBlockBackgroundColor: Color.lerp(
        codeBlockBackgroundColor,
        other.codeBlockBackgroundColor,
        t,
      ),
      codeBlockHeaderColor: Color.lerp(codeBlockHeaderColor, other.codeBlockHeaderColor, t),
      codeBlockTextColor: Color.lerp(codeBlockTextColor, other.codeBlockTextColor, t),
      codeBlockLabelColor: Color.lerp(codeBlockLabelColor, other.codeBlockLabelColor, t),
      reasoningRuleColor: Color.lerp(reasoningRuleColor, other.reasoningRuleColor, t),
      reasoningAccentColor: Color.lerp(reasoningAccentColor, other.reasoningAccentColor, t),
      reasoningMaxExpandedHeight: lerpDouble(
        reasoningMaxExpandedHeight,
        other.reasoningMaxExpandedHeight,
        t,
      ),
      suggestionBackgroundColor: Color.lerp(
        suggestionBackgroundColor,
        other.suggestionBackgroundColor,
        t,
      ),
      suggestionBorderColor: Color.lerp(suggestionBorderColor, other.suggestionBorderColor, t),
      suggestionTextStyle: TextStyle.lerp(suggestionTextStyle, other.suggestionTextStyle, t),
    );
  }

  @override
  bool operator ==(Object other) =>
      identical(this, other) ||
      other is AITheme &&
          other.backgroundColor == backgroundColor &&
          other.surfaceColor == surfaceColor &&
          other.surfaceSubtleColor == surfaceSubtleColor &&
          other.borderColor == borderColor &&
          other.borderSubtleColor == borderSubtleColor &&
          other.primaryColor == primaryColor &&
          other.onPrimaryColor == onPrimaryColor &&
          other.textPrimaryColor == textPrimaryColor &&
          other.textSecondaryColor == textSecondaryColor &&
          other.textTertiaryColor == textTertiaryColor &&
          other.errorColor == errorColor &&
          other.successColor == successColor &&
          other.warningColor == warningColor &&
          other.userBubbleColor == userBubbleColor &&
          other.userBubbleTextStyle == userBubbleTextStyle &&
          other.assistantTextStyle == assistantTextStyle &&
          other.composerFillColor == composerFillColor &&
          other.composerBorderColor == composerBorderColor &&
          other.composerIconColor == composerIconColor &&
          other.composerSendColor == composerSendColor &&
          other.composerStopColor == composerStopColor &&
          other.composerActionForegroundColor == composerActionForegroundColor &&
          other.codeBlockBackgroundColor == codeBlockBackgroundColor &&
          other.codeBlockHeaderColor == codeBlockHeaderColor &&
          other.codeBlockTextColor == codeBlockTextColor &&
          other.codeBlockLabelColor == codeBlockLabelColor &&
          other.reasoningRuleColor == reasoningRuleColor &&
          other.reasoningAccentColor == reasoningAccentColor &&
          other.reasoningMaxExpandedHeight == reasoningMaxExpandedHeight &&
          other.suggestionBackgroundColor == suggestionBackgroundColor &&
          other.suggestionBorderColor == suggestionBorderColor &&
          other.suggestionTextStyle == suggestionTextStyle;

  @override
  int get hashCode => Object.hashAll([
    backgroundColor,
    surfaceColor,
    surfaceSubtleColor,
    borderColor,
    borderSubtleColor,
    primaryColor,
    onPrimaryColor,
    textPrimaryColor,
    textSecondaryColor,
    textTertiaryColor,
    errorColor,
    successColor,
    warningColor,
    userBubbleColor,
    userBubbleTextStyle,
    assistantTextStyle,
    composerFillColor,
    composerBorderColor,
    composerIconColor,
    composerSendColor,
    composerStopColor,
    composerActionForegroundColor,
    codeBlockBackgroundColor,
    codeBlockHeaderColor,
    codeBlockTextColor,
    codeBlockLabelColor,
    reasoningRuleColor,
    reasoningAccentColor,
    reasoningMaxExpandedHeight,
    suggestionBackgroundColor,
    suggestionBorderColor,
    suggestionTextStyle,
  ]);

  static Color _contrastOn(Color background) =>
      ThemeData.estimateBrightnessForColor(background) == Brightness.dark
      ? Colors.white
      : Colors.black;
}
