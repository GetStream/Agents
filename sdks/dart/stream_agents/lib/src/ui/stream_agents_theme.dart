// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';

import '_stream_theme_scope.dart';
import 'agent_voice_theme.dart';

/// Unified theme configuration for Stream Agents UI widgets.
///
/// Combines Material [ColorScheme], flat [AppBarTheme], [StreamTheme], [AITheme], and
/// [AgentVoiceTheme] into a single immutable configuration object aligned with Stream's SDK UI Kit
/// ("Monochrome + Blue Spark": Stream Blue `#005FFF` light / `#4586FF` dark, crisp
/// `#FFFFFF`/`#000000` canvases, subtle slate monochrome bubbles, weights 400 & 500, and Stream
/// Video red `#D90D10`/`#FC526A` mute and end-call controls).
///
/// Register [extensions] directly on a [MaterialApp]'s [ThemeData], convert with [toThemeData],
/// or wrap a subtree in [StreamAgentsTheme].
@immutable
final class StreamAgentsThemeData {
  /// Creates a [StreamAgentsThemeData].
  const StreamAgentsThemeData({
    this.brightness = Brightness.light,
    this.streamTheme,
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

  /// Curated light palette aligned with Stream's monochrome + blue spark SDK UI Kit (`#005FFF`
  /// primary, `#FFFFFF` canvas, `#F6F8FA` user bubbles, `#EBEEF1` surfaces).
  factory StreamAgentsThemeData.light({
    Color primary = streamBlue,
    Color? secondary,
    Color background = const Color(0xFFFFFFFF),
    Color surface = const Color(0xFFEBEEF1),
    Color error = streamRed,
    StreamTheme? streamTheme,
    AITheme? aiTheme,
    AgentVoiceTheme? voiceTheme,
  }) => StreamAgentsThemeData(
    brightness: Brightness.light,
    streamTheme: streamTheme,
    aiTheme: aiTheme,
    voiceTheme: voiceTheme,
    backgroundColor: background,
    surfaceColor: surface,
    primaryColor: primary,
    secondaryColor: secondary,
    errorColor: error,
  );

  /// Curated dark palette aligned with Stream's monochrome + blue spark SDK UI Kit (`#4586FF`
  /// primary, `#000000` canvas, `#1C1C1C` user bubbles, `#323232` surfaces).
  factory StreamAgentsThemeData.dark({
    Color primary = streamBlueDark,
    Color? secondary,
    Color background = const Color(0xFF000000),
    Color surface = const Color(0xFF323232),
    Color error = streamRedDark,
    StreamTheme? streamTheme,
    AITheme? aiTheme,
    AgentVoiceTheme? voiceTheme,
  }) => StreamAgentsThemeData(
    brightness: Brightness.dark,
    streamTheme: streamTheme,
    aiTheme: aiTheme,
    voiceTheme: voiceTheme,
    backgroundColor: background,
    surfaceColor: surface,
    primaryColor: primary,
    secondaryColor: secondary,
    errorColor: error,
  );

  /// One-call brand theme factory that tints [StreamColorScheme], Material [ColorScheme], and
  /// [AgentVoiceTheme] consistently from a single [primary] color.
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
    AgentVoiceTheme? voiceTheme,
  }) {
    final isDark = brightness == Brightness.dark;
    final effectiveError = error ?? (isDark ? streamRedDark : streamRed);
    final seeded = StreamColorScheme.fromSeed(brand: primary, brightness: brightness);
    final colorScheme = _applyPalette(
      seeded,
      brightness: brightness,
      primary: primary,
      error: effectiveError,
      background: background,
      surface: surface,
    );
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
      streamTheme: StreamTheme(brightness: brightness, colorScheme: colorScheme),
      aiTheme: aiTheme,
      voiceTheme: resolvedVoice,
      backgroundColor: background ?? colorScheme.backgroundApp,
      surfaceColor: surface ?? colorScheme.backgroundSurface,
      primaryColor: primary,
      secondaryColor: secondary,
      errorColor: effectiveError,
    );
  }

  /// Overall light or dark mode for this theme.
  final Brightness brightness;

  /// Optional explicit [StreamTheme] override.
  final StreamTheme? streamTheme;

  /// Optional explicit [AITheme] override.
  final AITheme? aiTheme;

  /// Optional explicit [AgentVoiceTheme] override.
  final AgentVoiceTheme? voiceTheme;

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

  /// The resolved [StreamTheme] extension derived from this configuration.
  StreamTheme get resolvedStreamTheme {
    if (streamTheme case final explicit?) return explicit;
    final isDark = brightness == Brightness.dark;
    final baseScheme = isDark ? StreamColorScheme.dark() : StreamColorScheme.light();
    return StreamTheme(
      brightness: brightness,
      colorScheme: _applyPalette(
        baseScheme,
        brightness: brightness,
        primary: primaryColor ?? (isDark ? streamBlueDark : streamBlue),
        error: errorColor ?? (isDark ? streamRedDark : streamRed),
        background: backgroundColor ?? (isDark ? const Color(0xFF000000) : const Color(0xFFFFFFFF)),
        surface: surfaceColor ?? (isDark ? const Color(0xFF323232) : const Color(0xFFEBEEF1)),
      ),
    );
  }

  /// The resolved [AITheme] extension derived from this configuration (monochrome user bubbles,
  /// outlined composer and chips, and Stream Blue send actions).
  AITheme get resolvedAiTheme {
    if (aiTheme case final explicit?) return explicit;
    final isDark = brightness == Brightness.dark;
    final accent = primaryColor ?? (isDark ? streamBlueDark : streamBlue);
    final danger = errorColor ?? (isDark ? streamRedDark : streamRed);
    return AITheme(
      conversationTheme: ConversationThemeData(
        userMessageBackgroundColor: isDark ? const Color(0xFF1C1C1C) : const Color(0xFFF6F8FA),
        userMessageTextStyle: TextStyle(
          color: isDark ? const Color(0xFFF8F8F8) : const Color(0xFF1A1B25),
          fontWeight: FontWeight.w400,
        ),
      ),
      composerTheme: ComposerThemeData(
        fillColor: isDark ? const Color(0xFF1C1C1C) : const Color(0xFFFFFFFF),
        borderColor: isDark ? const Color(0xFF323232) : const Color(0xFFD5DBE1),
        iconColor: isDark ? const Color(0xFFF8F8F8) : const Color(0xFF1A1B25),
        sendButtonColor: accent,
        stopButtonColor: danger,
        recordingButtonColor: danger,
        actionButtonForegroundColor: _contrastColor(accent),
      ),
      suggestionsTheme: SuggestionsThemeData(
        backgroundColor: isDark ? const Color(0xFF000000) : const Color(0xFFFFFFFF),
        borderColor: isDark ? const Color(0xFF323232) : const Color(0xFFD5DBE1),
        textStyle: TextStyle(
          color: isDark ? const Color(0xFFD8D8D8) : const Color(0xFF414552),
          fontWeight: FontWeight.w400,
        ),
      ),
    );
  }

  /// The resolved [AgentVoiceTheme] extension derived from this configuration.
  AgentVoiceTheme get resolvedVoiceTheme =>
      voiceTheme ??
      _buildVoiceTheme(
        brightness: brightness,
        primary: primaryColor,
        secondary: secondaryColor,
        error: errorColor,
      );

  /// Theme extensions (`StreamTheme`, `AITheme`, and `AgentVoiceTheme`) ready to spread into
  /// `ThemeData(extensions: [...theme.extensions])`.
  List<ThemeExtension<dynamic>> get extensions => [
    resolvedStreamTheme,
    resolvedAiTheme,
    resolvedVoiceTheme,
  ];

  /// Merges this theme's [ColorScheme], flat [AppBarTheme], and [extensions] onto [base] (or a
  /// fresh light/dark [ThemeData] matching [brightness]), preserving unrelated [ThemeExtension]s.
  ThemeData toThemeData({ThemeData? base}) {
    final isDark = brightness == Brightness.dark;
    final effectiveBase = base ?? (isDark ? ThemeData.dark() : ThemeData.light());
    final streamColors = resolvedStreamTheme.colorScheme;
    final effectivePrimary = primaryColor ?? streamColors.accentPrimary;
    final effectiveError = errorColor ?? streamColors.accentError;
    final bg = backgroundColor ?? streamColors.backgroundApp;
    final surface = surfaceColor ?? streamColors.backgroundSurface;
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
    StreamTheme? streamTheme,
    AITheme? aiTheme,
    AgentVoiceTheme? voiceTheme,
    Color? backgroundColor,
    Color? surfaceColor,
    Color? primaryColor,
    Color? secondaryColor,
    Color? errorColor,
  }) => StreamAgentsThemeData(
    brightness: brightness ?? this.brightness,
    streamTheme: streamTheme ?? this.streamTheme,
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
          other.streamTheme == streamTheme &&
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
    streamTheme,
    aiTheme,
    voiceTheme,
    backgroundColor,
    surfaceColor,
    primaryColor,
    secondaryColor,
    errorColor,
  );

  static StreamColorScheme _applyPalette(
    StreamColorScheme base, {
    required Brightness brightness,
    Color? primary,
    Color? error,
    Color? background,
    Color? surface,
  }) {
    final isDark = brightness == Brightness.dark;
    return base.copyWith(
      accentPrimary: primary ?? base.accentPrimary,
      accentError: error ?? base.accentError,
      textLink: primary ?? (isDark ? const Color(0xFFA5C5FF) : streamBlue),
      textOnAccent: primary != null ? _contrastColor(primary) : base.textOnAccent,
      backgroundApp: background ?? base.backgroundApp,
      backgroundSurface: surface ?? base.backgroundSurface,
      backgroundSurfaceSubtle: isDark ? const Color(0xFF1C1C1C) : const Color(0xFFF6F8FA),
      backgroundSurfaceCard: isDark ? const Color(0xFF1C1C1C) : const Color(0xFFF6F8FA),
      borderDefault: isDark ? const Color(0xFF323232) : const Color(0xFFD5DBE1),
      borderSubtle: isDark ? const Color(0xFF1C1C1C) : const Color(0xFFEBEEF1),
      borderActive: primary ?? base.borderActive,
      borderError: error ?? base.borderError,
    );
  }

  static AgentVoiceTheme _buildVoiceTheme({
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
                        ? AgentVoiceTheme.defaultDarkAgentColors
                        : AgentVoiceTheme.defaultAgentColors)));

    return AgentVoiceTheme(
      agentColors: resolvedAgentColors,
      userColors:
          userColors ??
          (isDark ? AgentVoiceTheme.defaultDarkUserColors : AgentVoiceTheme.defaultUserColors),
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

/// Convenience widget that applies a [StreamAgentsThemeData] and optional Stream component
/// builders to a subtree.
class StreamAgentsTheme extends StatelessWidget {
  /// Creates a [StreamAgentsTheme] wrapping [child].
  const StreamAgentsTheme({
    super.key,
    this.data,
    this.brightness,
    this.componentBuilders,
    required this.child,
  });

  /// Theme data to merge onto the ambient [Theme].
  ///
  /// When `null`, resolves to [StreamAgentsThemeData.light] or [StreamAgentsThemeData.dark]
  /// matching [brightness] or the ambient [ThemeData.brightness].
  final StreamAgentsThemeData? data;

  /// Optional brightness override used when [data] is omitted.
  final Brightness? brightness;

  /// Optional Stream component builder extensions registered via [StreamComponentFactory].
  final Iterable<StreamComponentBuilderExtension<Object>>? componentBuilders;

  /// The widget subtree receiving the merged theme and component builders.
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
      child: wrapMergedComponentFactory(context, overrides: componentBuilders, child: child),
    );
  }
}
