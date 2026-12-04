// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';

import 'agent_voice_theme.dart';

/// Unified theme configuration for Stream Agents UI widgets.
///
/// Combines Material [ColorScheme], [StreamTheme], [AITheme], and [AgentVoiceTheme] into a single
/// immutable configuration object so applications can theme chat, voice, and agent components
/// consistently with one call.
///
/// Register [extensions] directly on a [MaterialApp]'s [ThemeData], convert with [toThemeData],
/// or wrap a subtree in [StreamAgentsTheme]:
///
/// ```dart
/// final agentsTheme = StreamAgentsThemeData.brand(
///   primary: const Color(0xFF6C5CE7),
///   brightness: Brightness.dark,
/// );
///
/// MaterialApp(
///   theme: agentsTheme.toThemeData(),
///   home: const MyHomePage(),
/// );
/// ```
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

  /// Curated light palette aligned with Stream AI defaults.
  ///
  /// Pre-wires [StreamTheme], [AITheme], and [AgentVoiceTheme] using neutral light surfaces
  /// (`Colors.white`), Stream primary blue (`#0169CC`), and error red (`#E02E2A`).
  factory StreamAgentsThemeData.light({
    Color primary = _defaultLightPrimary,
    Color? secondary,
    Color background = Colors.white,
    Color surface = Colors.white,
    Color error = _defaultError,
    StreamTheme? streamTheme,
    AITheme? aiTheme,
    AgentVoiceTheme? voiceTheme,
  }) {
    final onPrimary = _contrastColor(primary);
    final resolvedStreamTheme =
        streamTheme ??
        StreamTheme(
          brightness: Brightness.light,
          colorScheme: StreamColorScheme.light(
            accentPrimary: primary,
            accentError: error,
            textLink: primary,
            textOnAccent: onPrimary,
            backgroundApp: background,
            backgroundSurface: surface,
            borderActive: primary,
            borderError: error,
          ),
        );
    final resolvedVoiceTheme =
        voiceTheme ??
        AgentVoiceTheme(
          agentColors: [primary, ?secondary],
          activeControlBackgroundColor: primary,
          activeControlForegroundColor: onPrimary,
          endCallBackgroundColor: error,
          endCallForegroundColor: _contrastColor(error),
        );
    return StreamAgentsThemeData(
      brightness: Brightness.light,
      streamTheme: resolvedStreamTheme,
      aiTheme: aiTheme ?? const AITheme(),
      voiceTheme: resolvedVoiceTheme,
      backgroundColor: background,
      surfaceColor: surface,
      primaryColor: primary,
      secondaryColor: secondary,
      errorColor: error,
    );
  }

  /// Curated dark palette aligned with Stream AI defaults.
  ///
  /// Pre-wires [StreamTheme], [AITheme], and [AgentVoiceTheme] using neutral dark surfaces
  /// (`#212121`), Stream dark-mode blue (`#339CFF`), and error red (`#E02E2A`).
  factory StreamAgentsThemeData.dark({
    Color primary = _defaultDarkPrimary,
    Color? secondary,
    Color background = _defaultDarkSurface,
    Color surface = _defaultDarkSurface,
    Color error = _defaultError,
    StreamTheme? streamTheme,
    AITheme? aiTheme,
    AgentVoiceTheme? voiceTheme,
  }) {
    final onPrimary = _contrastColor(primary);
    final resolvedStreamTheme =
        streamTheme ??
        StreamTheme(
          brightness: Brightness.dark,
          colorScheme: StreamColorScheme.dark(
            accentPrimary: primary,
            accentError: error,
            textLink: primary,
            textOnAccent: onPrimary,
            backgroundApp: background,
            backgroundSurface: surface,
            borderActive: primary,
            borderError: error,
          ),
        );
    final resolvedVoiceTheme =
        voiceTheme ??
        AgentVoiceTheme(
          agentColors: [primary, ?secondary],
          activeControlBackgroundColor: primary,
          activeControlForegroundColor: onPrimary,
          endCallBackgroundColor: error,
          endCallForegroundColor: _contrastColor(error),
        );
    return StreamAgentsThemeData(
      brightness: Brightness.dark,
      streamTheme: resolvedStreamTheme,
      aiTheme: aiTheme ?? const AITheme(),
      voiceTheme: resolvedVoiceTheme,
      backgroundColor: background,
      surfaceColor: surface,
      primaryColor: primary,
      secondaryColor: secondary,
      errorColor: error,
    );
  }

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
    final onPrimary = _contrastColor(primary);
    final seeded = StreamColorScheme.fromSeed(brand: primary, brightness: brightness);
    final colorScheme = seeded.copyWith(
      accentPrimary: primary,
      accentError: effectiveError,
      textLink: primary,
      textOnAccent: onPrimary,
      backgroundApp: background ?? seeded.backgroundApp,
      backgroundSurface: surface ?? seeded.backgroundSurface,
      borderActive: primary,
      borderError: effectiveError,
    );
    final resolvedStreamTheme = StreamTheme(brightness: brightness, colorScheme: colorScheme);
    final defaultAgentColors = voiceAgentColors ?? [primary, ?secondary];
    final resolvedVoiceTheme = voiceTheme != null
        ? voiceTheme.copyWith(
            agentColors: voiceAgentColors ?? voiceTheme.agentColors,
            userColors: voiceUserColors ?? voiceTheme.userColors,
          )
        : AgentVoiceTheme(
            agentColors: defaultAgentColors,
            userColors: voiceUserColors,
            activeControlBackgroundColor: primary,
            activeControlForegroundColor: onPrimary,
            endCallBackgroundColor: effectiveError,
            endCallForegroundColor: _contrastColor(effectiveError),
          );

    return StreamAgentsThemeData(
      brightness: brightness,
      streamTheme: resolvedStreamTheme,
      aiTheme: aiTheme ?? const AITheme(),
      voiceTheme: resolvedVoiceTheme,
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
    final isDark = brightness == Brightness.dark;
    final baseScheme = isDark ? StreamColorScheme.dark() : StreamColorScheme.light();
    final primary = primaryColor;
    final error = errorColor;
    final scheme = baseScheme.copyWith(
      accentPrimary: primary ?? baseScheme.accentPrimary,
      accentError: error ?? baseScheme.accentError,
      textLink: primary ?? baseScheme.textLink,
      textOnAccent: primary != null ? _contrastColor(primary) : baseScheme.textOnAccent,
      backgroundApp: backgroundColor ?? baseScheme.backgroundApp,
      backgroundSurface: surfaceColor ?? baseScheme.backgroundSurface,
      borderActive: primary ?? baseScheme.borderActive,
      borderError: error ?? baseScheme.borderError,
    );
    return StreamTheme(brightness: brightness, colorScheme: scheme);
  }

  /// The resolved [AITheme] extension derived from this configuration.
  AITheme get resolvedAiTheme => aiTheme ?? const AITheme();

  /// The resolved [AgentVoiceTheme] extension derived from this configuration.
  AgentVoiceTheme get resolvedVoiceTheme {
    if (voiceTheme case final explicit?) return explicit;
    final primary = primaryColor;
    final error = errorColor;
    return AgentVoiceTheme(
      agentColors: primary != null ? [primary, ?secondaryColor] : null,
      activeControlBackgroundColor: primary,
      activeControlForegroundColor: primary != null ? _contrastColor(primary) : null,
      endCallBackgroundColor: error,
      endCallForegroundColor: error != null ? _contrastColor(error) : null,
    );
  }

  /// Theme extensions (`StreamTheme`, `AITheme`, and `AgentVoiceTheme`) ready to spread into
  /// `ThemeData(extensions: [...theme.extensions])`.
  List<ThemeExtension<dynamic>> get extensions => <ThemeExtension<dynamic>>[
    resolvedStreamTheme,
    resolvedAiTheme,
    resolvedVoiceTheme,
  ];

  /// Merges this theme's [ColorScheme] and [extensions] onto [base] (or a fresh light/dark
  /// [ThemeData] matching [brightness]), preserving any existing extensions not overridden by
  /// Stream Agents.
  ThemeData toThemeData({ThemeData? base}) {
    final effectiveBase =
        base ?? (brightness == Brightness.dark ? ThemeData.dark() : ThemeData.light());
    final resolvedStream = resolvedStreamTheme;
    final streamColors = resolvedStream.colorScheme;

    final effectivePrimary = primaryColor ?? streamColors.accentPrimary;
    final effectiveError = errorColor ?? streamColors.accentError;
    final effectiveSurface = surfaceColor ?? streamColors.backgroundSurface;
    final effectiveBackground = backgroundColor ?? streamColors.backgroundApp;

    final seededScheme = base != null && base.brightness == brightness
        ? base.colorScheme
        : ColorScheme.fromSeed(seedColor: effectivePrimary, brightness: brightness);

    final mergedColorScheme = seededScheme.copyWith(
      brightness: brightness,
      primary: effectivePrimary,
      onPrimary: _contrastColor(effectivePrimary),
      secondary: secondaryColor ?? seededScheme.secondary,
      onSecondary: secondaryColor != null
          ? _contrastColor(secondaryColor!)
          : seededScheme.onSecondary,
      surface: effectiveSurface,
      error: effectiveError,
      onError: _contrastColor(effectiveError),
    );

    final mergedExtensions = <Object, ThemeExtension<dynamic>>{
      ...effectiveBase.extensions,
      for (final ext in extensions) ext.type: ext,
    };

    return effectiveBase.copyWith(
      brightness: brightness,
      colorScheme: mergedColorScheme,
      scaffoldBackgroundColor: effectiveBackground,
      extensions: mergedExtensions.values.toList(growable: false),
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
  bool operator ==(Object other) {
    if (identical(this, other)) return true;
    return other is StreamAgentsThemeData &&
        other.brightness == brightness &&
        other.streamTheme == streamTheme &&
        other.aiTheme == aiTheme &&
        other.voiceTheme == voiceTheme &&
        other.backgroundColor == backgroundColor &&
        other.surfaceColor == surfaceColor &&
        other.primaryColor == primaryColor &&
        other.secondaryColor == secondaryColor &&
        other.errorColor == errorColor;
  }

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

  static Color _contrastColor(Color background) =>
      ThemeData.estimateBrightnessForColor(background) == Brightness.dark
      ? Colors.white
      : Colors.black;
}

/// Convenience widget that applies a [StreamAgentsThemeData] and optional Stream component
/// builders to a subtree.
///
/// Merges [data] (defaulting to [StreamAgentsThemeData.light] or [StreamAgentsThemeData.dark]
/// according to [brightness] or the ambient [ThemeData.brightness]) onto the enclosing [Theme],
/// preserving unrelated [ThemeExtension]s. When [componentBuilders] is provided, also wraps
/// [child] in a [StreamComponentFactory] carrying those builder extensions.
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

    Widget content = child;
    final builders = componentBuilders;
    if (builders != null) {
      final list = builders.toList(growable: false);
      if (list.isNotEmpty) {
        final existing = context
            .dependOnInheritedWidgetOfExactType<StreamComponentFactory>()
            ?.builders;
        final mergedBuilders = existing != null
            ? existing.copyWith(
                extensions: <Object, StreamComponentBuilderExtension<Object>>{
                  ...existing.extensions,
                  for (final ext in list) ext.type: ext,
                },
              )
            : StreamComponentBuilders(extensions: list);
        content = StreamComponentFactory(builders: mergedBuilders, child: content);
      }
    }

    return Theme(
      data: effectiveData.toThemeData(base: ambient),
      child: content,
    );
  }
}
