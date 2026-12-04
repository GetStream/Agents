// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';

import '_stream_theme_scope.dart';
import 'agent_voice_theme.dart';

/// Unified theme configuration for Stream Agents UI widgets.
///
/// Combines Material [ColorScheme], [StreamTheme], [AITheme], and [AgentVoiceTheme] into a single
/// immutable configuration object so applications can theme chat, voice, and agent components
/// consistently with one call.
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

  /// Curated light palette aligned with Stream AI defaults (`#0169CC` primary, white surfaces).
  factory StreamAgentsThemeData.light({
    Color primary = _defaultLightPrimary,
    Color? secondary,
    Color background = Colors.white,
    Color surface = Colors.white,
    Color error = _defaultError,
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

  /// Curated dark palette aligned with Stream AI defaults (`#339CFF` primary, `#212121` surfaces).
  factory StreamAgentsThemeData.dark({
    Color primary = _defaultDarkPrimary,
    Color? secondary,
    Color background = _defaultDarkSurface,
    Color surface = _defaultDarkSurface,
    Color error = _defaultError,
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
    final effectiveError = error ?? _defaultError;
    final seeded = StreamColorScheme.fromSeed(brand: primary, brightness: brightness);
    final colorScheme = _applyPalette(
      seeded,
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

  static const Color _defaultLightPrimary = Color(0xFF0169CC);
  static const Color _defaultDarkPrimary = Color(0xFF339CFF);
  static const Color _defaultDarkSurface = Color(0xFF212121);
  static const Color _defaultError = Color(0xFFE02E2A);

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
    final baseScheme = brightness == Brightness.dark
        ? StreamColorScheme.dark()
        : StreamColorScheme.light();
    return StreamTheme(
      brightness: brightness,
      colorScheme: _applyPalette(
        baseScheme,
        primary: primaryColor,
        error: errorColor,
        background: backgroundColor,
        surface: surfaceColor,
      ),
    );
  }

  /// The resolved [AITheme] extension derived from this configuration.
  AITheme get resolvedAiTheme => aiTheme ?? const AITheme();

  /// The resolved [AgentVoiceTheme] extension derived from this configuration.
  AgentVoiceTheme get resolvedVoiceTheme =>
      voiceTheme ??
      _buildVoiceTheme(primary: primaryColor, secondary: secondaryColor, error: errorColor);

  /// Theme extensions (`StreamTheme`, `AITheme`, and `AgentVoiceTheme`) ready to spread into
  /// `ThemeData(extensions: [...theme.extensions])`.
  List<ThemeExtension<dynamic>> get extensions => [
    resolvedStreamTheme,
    resolvedAiTheme,
    resolvedVoiceTheme,
  ];

  /// Merges this theme's [ColorScheme] and [extensions] onto [base] (or a fresh light/dark
  /// [ThemeData] matching [brightness]), preserving unrelated [ThemeExtension]s.
  ThemeData toThemeData({ThemeData? base}) {
    final effectiveBase =
        base ?? (brightness == Brightness.dark ? ThemeData.dark() : ThemeData.light());
    final streamColors = resolvedStreamTheme.colorScheme;
    final effectivePrimary = primaryColor ?? streamColors.accentPrimary;
    final effectiveError = errorColor ?? streamColors.accentError;
    final seededScheme = base != null && base.brightness == brightness
        ? base.colorScheme
        : ColorScheme.fromSeed(seedColor: effectivePrimary, brightness: brightness);

    final overrideTypes = {for (final ext in extensions) ext.type};
    return effectiveBase.copyWith(
      brightness: brightness,
      colorScheme: seededScheme.copyWith(
        brightness: brightness,
        primary: effectivePrimary,
        onPrimary: _contrastColor(effectivePrimary),
        secondary: secondaryColor ?? seededScheme.secondary,
        onSecondary: secondaryColor != null
            ? _contrastColor(secondaryColor!)
            : seededScheme.onSecondary,
        surface: surfaceColor ?? streamColors.backgroundSurface,
        error: effectiveError,
        onError: _contrastColor(effectiveError),
      ),
      scaffoldBackgroundColor: backgroundColor ?? streamColors.backgroundApp,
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
    Color? primary,
    Color? error,
    Color? background,
    Color? surface,
  }) => base.copyWith(
    accentPrimary: primary ?? base.accentPrimary,
    accentError: error ?? base.accentError,
    textLink: primary ?? base.textLink,
    textOnAccent: primary != null ? _contrastColor(primary) : base.textOnAccent,
    backgroundApp: background ?? base.backgroundApp,
    backgroundSurface: surface ?? base.backgroundSurface,
    borderActive: primary ?? base.borderActive,
    borderError: error ?? base.borderError,
  );

  static AgentVoiceTheme _buildVoiceTheme({
    Color? primary,
    Color? secondary,
    Color? error,
    List<Color>? agentColors,
    List<Color>? userColors,
  }) => AgentVoiceTheme(
    agentColors: agentColors ?? (primary != null ? [primary, ?secondary] : null),
    userColors: userColors,
    activeControlBackgroundColor: primary,
    activeControlForegroundColor: primary != null ? _contrastColor(primary) : null,
    endCallBackgroundColor: error,
    endCallForegroundColor: error != null ? _contrastColor(error) : null,
  );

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
