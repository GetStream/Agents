// ignore: deprecated_member_use
import 'package:flutter/material.dart';

import 'ai_theme.dart';
import 'ai_voice_theme.dart';

/// Unified Material 3 theme configuration for Stream Agents UI widgets.
///
/// Combines Material [ColorScheme], flat [AppBarTheme], [AITheme], and [AIVoiceTheme] into a
/// single immutable configuration aligned with Stream's Monochrome + Blue Spark palette
/// (`#005FFF` light / `#4586FF` dark, `#FFFFFF` / `#000000` canvases, `#F6F8FA` / `#1C1C1C` user
/// bubbles, and Stream Video red `#D90D10` / `#FC526A` mute and end-call controls).
@immutable
final class StreamAgentsThemeData {
  /// Creates a [StreamAgentsThemeData].
  const StreamAgentsThemeData({
    this.brightness = Brightness.light,
    this.aiTheme,
    this.voiceTheme,
    this.backgroundColor,
    this.surfaceColor,
    this.primaryColor,
    this.secondaryColor,
    this.errorColor,
  });

  /// Stream Blue primary accent in light mode (`--blue-500`).
  static const Color streamBlue = Color(0xFF005FFF);

  /// Stream Blue primary accent in dark mode (`--blue-400`).
  static const Color streamBlueDark = Color(0xFF4586FF);

  /// Stream Video error / muted / end-call red in light mode (`--red-500`).
  static const Color streamRed = Color(0xFFD90D10);

  /// Stream Video error / muted / end-call red in dark mode.
  static const Color streamRedDark = Color(0xFFFC526A);

  /// Curated light palette aligned with Stream's Monochrome + Blue Spark UI Kit.
  factory StreamAgentsThemeData.light({
    Color primary = streamBlue,
    Color? secondary,
    Color background = const Color(0xFFFFFFFF),
    Color surface = const Color(0xFFEBEEF1),
    Color error = streamRed,
    AITheme? aiTheme,
    AIVoiceTheme? voiceTheme,
  }) => StreamAgentsThemeData(
    brightness: Brightness.light,
    aiTheme: aiTheme,
    voiceTheme: voiceTheme,
    backgroundColor: background,
    surfaceColor: surface,
    primaryColor: primary,
    secondaryColor: secondary,
    errorColor: error,
  );

  /// Curated dark palette aligned with Stream's Monochrome + Blue Spark UI Kit.
  factory StreamAgentsThemeData.dark({
    Color primary = streamBlueDark,
    Color? secondary,
    Color background = const Color(0xFF000000),
    Color surface = const Color(0xFF323232),
    Color error = streamRedDark,
    AITheme? aiTheme,
    AIVoiceTheme? voiceTheme,
  }) => StreamAgentsThemeData(
    brightness: Brightness.dark,
    aiTheme: aiTheme,
    voiceTheme: voiceTheme,
    backgroundColor: background,
    surfaceColor: surface,
    primaryColor: primary,
    secondaryColor: secondary,
    errorColor: error,
  );

  /// One-call brand theme factory that tints Material [ColorScheme], [AITheme], and
  /// [AIVoiceTheme] consistently from a single [primary] color.
  factory StreamAgentsThemeData.brand({
    required Color primary,
    Brightness brightness = Brightness.light,
    Color? secondary,
    Color? background,
    Color? surface,
    Color? error,
    List<Color>? voiceAgentColors,
    List<Color>? voiceUserColors,
    AITheme? aiTheme,
    AIVoiceTheme? voiceTheme,
  }) {
    final isDark = brightness == Brightness.dark;
    final effectiveError = error ?? (isDark ? streamRedDark : streamRed);
    final effectiveBg = background ?? (isDark ? const Color(0xFF000000) : const Color(0xFFFFFFFF));
    final effectiveSurface =
        surface ?? (isDark ? const Color(0xFF323232) : const Color(0xFFEBEEF1));

    final resolvedVoice = voiceTheme != null
        ? voiceTheme.copyWith(
            agentColors: voiceAgentColors ?? voiceTheme.agentColors,
            userColors: voiceUserColors ?? voiceTheme.userColors,
          )
        : _buildVoiceTheme(
            brightness: brightness,
            primary: primary,
            secondary: secondary,
            error: effectiveError,
            agentColors: voiceAgentColors,
            userColors: voiceUserColors,
          );

    return StreamAgentsThemeData(
      brightness: brightness,
      aiTheme: aiTheme,
      voiceTheme: resolvedVoice,
      backgroundColor: effectiveBg,
      surfaceColor: effectiveSurface,
      primaryColor: primary,
      secondaryColor: secondary,
      errorColor: effectiveError,
    );
  }

  /// Overall light or dark mode for this theme.
  final Brightness brightness;

  /// Optional explicit [AITheme] override.
  final AITheme? aiTheme;

  /// Optional explicit [AIVoiceTheme] override.
  final AIVoiceTheme? voiceTheme;

  /// Optional scaffold and app background color.
  final Color? backgroundColor;

  /// Optional card and elevated surface color.
  final Color? surfaceColor;

  /// Optional primary brand accent color.
  final Color? primaryColor;

  /// Optional secondary brand accent color.
  final Color? secondaryColor;

  /// Optional error accent color.
  final Color? errorColor;

  /// The resolved [AITheme] extension derived from this configuration.
  AITheme get resolvedAiTheme {
    if (aiTheme case final explicit?) return explicit;
    final isDark = brightness == Brightness.dark;
    final accent = primaryColor ?? (isDark ? streamBlueDark : streamBlue);
    final danger = errorColor ?? (isDark ? streamRedDark : streamRed);
    final base = isDark ? AITheme.dark(primary: accent) : AITheme.light(primary: accent);
    return base.copyWith(
      backgroundColor: backgroundColor ?? base.backgroundColor,
      surfaceColor: surfaceColor ?? base.surfaceColor,
      errorColor: danger,
      composerStopColor: danger,
    );
  }

  /// The resolved [AIVoiceTheme] extension derived from this configuration.
  AIVoiceTheme get resolvedVoiceTheme =>
      voiceTheme ??
      _buildVoiceTheme(
        brightness: brightness,
        primary: primaryColor,
        secondary: secondaryColor,
        error: errorColor,
      );

  /// Theme extensions (`AITheme` and `AIVoiceTheme`) ready to spread into
  /// `ThemeData(extensions: [...theme.extensions])`.
  List<ThemeExtension<dynamic>> get extensions => [resolvedAiTheme, resolvedVoiceTheme];

  /// Merges this theme's [ColorScheme], flat [AppBarTheme], and [extensions] onto [base] (or a
  /// fresh light/dark [ThemeData] matching [brightness]), preserving unrelated [ThemeExtension]s.
  ThemeData toThemeData({ThemeData? base}) {
    final isDark = brightness == Brightness.dark;
    final effectiveBase = base ?? (isDark ? ThemeData.dark() : ThemeData.light());
    final effectivePrimary = primaryColor ?? (isDark ? streamBlueDark : streamBlue);
    final effectiveError = errorColor ?? (isDark ? streamRedDark : streamRed);
    final bg = backgroundColor ?? (isDark ? const Color(0xFF000000) : const Color(0xFFFFFFFF));
    final surface = surfaceColor ?? (isDark ? const Color(0xFF323232) : const Color(0xFFEBEEF1));
    final surfaceSubtle = isDark ? const Color(0xFF1C1C1C) : const Color(0xFFF6F8FA);
    final textPrimary = isDark ? const Color(0xFFF8F8F8) : const Color(0xFF1A1B25);
    final textSecondary = isDark ? const Color(0xFFD8D8D8) : const Color(0xFF414552);
    final border = isDark ? const Color(0xFF323232) : const Color(0xFFD5DBE1);
    final hairline = isDark ? const Color(0xFF1C1C1C) : const Color(0xFFEBEEF1);

    final baseScheme = base != null && base.brightness == brightness
        ? base.colorScheme
        : (isDark ? const ColorScheme.dark() : const ColorScheme.light());

    final overrideTypes = {for (final ext in extensions) ext.type};
    return effectiveBase.copyWith(
      brightness: brightness,
      colorScheme: baseScheme.copyWith(
        brightness: brightness,
        primary: effectivePrimary,
        onPrimary: _contrastColor(effectivePrimary),
        secondary: secondaryColor ?? (isDark ? const Color(0xFFFFFFFF) : const Color(0xFF1A1B25)),
        onSecondary: secondaryColor != null
            ? _contrastColor(secondaryColor!)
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
        onError: _contrastColor(effectiveError),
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
        ...extensions,
      ],
    );
  }

  /// Returns a copy of this theme data with the given fields replaced.
  StreamAgentsThemeData copyWith({
    Brightness? brightness,
    AITheme? aiTheme,
    AIVoiceTheme? voiceTheme,
    Color? backgroundColor,
    Color? surfaceColor,
    Color? primaryColor,
    Color? secondaryColor,
    Color? errorColor,
  }) => StreamAgentsThemeData(
    brightness: brightness ?? this.brightness,
    aiTheme: aiTheme ?? this.aiTheme,
    voiceTheme: voiceTheme ?? this.voiceTheme,
    backgroundColor: backgroundColor ?? this.backgroundColor,
    surfaceColor: surfaceColor ?? this.surfaceColor,
    primaryColor: primaryColor ?? this.primaryColor,
    secondaryColor: secondaryColor ?? this.secondaryColor,
    errorColor: errorColor ?? this.errorColor,
  );

  @override
  bool operator ==(Object other) =>
      identical(this, other) ||
      other is StreamAgentsThemeData &&
          other.brightness == brightness &&
          other.aiTheme == aiTheme &&
          other.voiceTheme == voiceTheme &&
          other.backgroundColor == backgroundColor &&
          other.surfaceColor == surfaceColor &&
          other.primaryColor == primaryColor &&
          other.secondaryColor == secondaryColor &&
          other.errorColor == errorColor;

  @override
  int get hashCode => Object.hash(
    brightness,
    aiTheme,
    voiceTheme,
    backgroundColor,
    surfaceColor,
    primaryColor,
    secondaryColor,
    errorColor,
  );

  static AIVoiceTheme _buildVoiceTheme({
    required Brightness brightness,
    Color? primary,
    Color? secondary,
    Color? error,
    List<Color>? agentColors,
    List<Color>? userColors,
  }) {
    final isDark = brightness == Brightness.dark;
    final defaultAccent = isDark ? streamBlueDark : streamBlue;
    final effectivePrimary = primary ?? defaultAccent;
    final effectiveError = error ?? (isDark ? streamRedDark : streamRed);
    final resolvedAgentColors =
        agentColors ??
        (secondary != null
            ? [effectivePrimary, secondary]
            : (primary != null && primary != defaultAccent
                  ? [
                      primary,
                      Color.lerp(primary, Colors.white, 0.35)!,
                      Color.lerp(primary, Colors.white, 0.65)!,
                    ]
                  : (isDark
                        ? AIVoiceTheme.defaultDarkAgentColors
                        : AIVoiceTheme.defaultAgentColors)));

    return AIVoiceTheme(
      agentColors: resolvedAgentColors,
      userColors:
          userColors ??
          (isDark ? AIVoiceTheme.defaultDarkUserColors : AIVoiceTheme.defaultUserColors),
      captionBackgroundColor: isDark ? const Color(0xE01C1C1C) : const Color(0xC71A1B25),
      controlBackgroundColor: isDark ? const Color(0xFF323232) : const Color(0xFFEBEEF1),
      controlForegroundColor: isDark ? const Color(0xFFF8F8F8) : const Color(0xFF1A1B25),
      activeControlBackgroundColor: effectivePrimary,
      activeControlForegroundColor: _contrastColor(effectivePrimary),
      endCallBackgroundColor: effectiveError,
      endCallForegroundColor: _contrastColor(effectiveError),
    );
  }

  static Color _contrastColor(Color background) =>
      ThemeData.estimateBrightnessForColor(background) == Brightness.dark
      ? Colors.white
      : Colors.black;
}

/// Convenience widget that applies a [StreamAgentsThemeData] to a subtree.
class StreamAgentsTheme extends StatelessWidget {
  /// Creates a [StreamAgentsTheme] wrapping [child].
  const StreamAgentsTheme({super.key, this.data, this.brightness, required this.child});

  /// Theme data to merge onto the ambient [Theme].
  final StreamAgentsThemeData? data;

  /// Optional brightness override used when [data] is omitted.
  final Brightness? brightness;

  /// The widget subtree receiving the merged theme.
  final Widget child;

  @override
  Widget build(BuildContext context) {
    final ambient = Theme.of(context);
    final effectiveBrightness = data?.brightness ?? brightness ?? ambient.brightness;
    final effectiveData =
        data ??
        (effectiveBrightness == Brightness.dark
            ? StreamAgentsThemeData.dark()
            : StreamAgentsThemeData.light());

    return Theme(
      data: effectiveData.toThemeData(base: ambient),
      child: child,
    );
  }
}
