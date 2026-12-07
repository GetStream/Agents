import 'dart:ui' show lerpDouble;

import 'package:flutter/foundation.dart';
// ignore: deprecated_member_use
import 'package:flutter/material.dart';

import 'ai_theme.dart';

/// Theme overrides for Stream Agents voice UI widgets such as `AIVoiceView` and `AICaptionView`.
///
/// Registering [AIVoiceTheme] on [ThemeData.extensions] is completely optional: [AIVoiceTheme.of]
/// resolves defaults cleanly from the ambient [AITheme] and Material [ThemeData].
@immutable
class AIVoiceTheme extends ThemeExtension<AIVoiceTheme> {
  /// Creates an [AIVoiceTheme].
  const AIVoiceTheme({
    this.agentColors,
    this.userColors,
    this.captionBackgroundColor,
    this.captionTextStyle,
    this.captionSpeakerStyle,
    this.controlBackgroundColor,
    this.controlForegroundColor,
    this.activeControlBackgroundColor,
    this.activeControlForegroundColor,
    this.endCallBackgroundColor,
    this.endCallForegroundColor,
    this.contentPadding,
    this.controlSpacing,
  });

  /// Default visualizer palette when the local user is speaking in light mode.
  static const List<Color> defaultUserColors = [
    Color(0xFF142F63),
    Color(0xFF1B53BD),
    Color(0xFF4586FF),
  ];

  /// Default visualizer palette when the local user is speaking in dark mode.
  static const List<Color> defaultDarkUserColors = [
    Color(0xFF30313D),
    Color(0xFF687385),
    Color(0xFFA3ACBA),
  ];

  /// Default multi-stop Stream Blue visualizer palette for the agent in light mode.
  static const List<Color> defaultAgentColors = [
    Color(0xFF005FFF),
    Color(0xFF4586FF),
    Color(0xFFA5C5FF),
  ];

  /// Default multi-stop Stream Blue visualizer palette for the agent in dark mode.
  static const List<Color> defaultDarkAgentColors = [
    Color(0xFF4586FF),
    Color(0xFF78A8FF),
    Color(0xFFC3D9FF),
  ];

  /// One to five colors used by the voice visualizer while the agent is idle, listening, thinking,
  /// or speaking.
  final List<Color>? agentColors;

  /// One to five colors used by the voice visualizer while the local user is speaking.
  final List<Color>? userColors;

  /// Background fill color of the closed-caption surface.
  final Color? captionBackgroundColor;

  /// Text style for closed-caption transcript lines.
  final TextStyle? captionTextStyle;

  /// Text style for the optional speaker label shown above the caption text.
  final TextStyle? captionSpeakerStyle;

  /// Background color for standard inactive voice control buttons.
  final Color? controlBackgroundColor;

  /// Icon/foreground color for standard inactive voice control buttons.
  final Color? controlForegroundColor;

  /// Background color for toggled-on / active voice control buttons.
  final Color? activeControlBackgroundColor;

  /// Icon/foreground color for toggled-on / active voice control buttons.
  final Color? activeControlForegroundColor;

  /// Background color for the destructive end/leave call button.
  final Color? endCallBackgroundColor;

  /// Icon/foreground color for the destructive end/leave call button.
  final Color? endCallForegroundColor;

  /// Outer content padding applied inside voice screens.
  final EdgeInsetsGeometry? contentPadding;

  /// Horizontal spacing between voice control buttons.
  final double? controlSpacing;

  /// Returns the registered [AIVoiceTheme] on the nearest [Theme], or `null` if none was
  /// registered.
  static AIVoiceTheme? maybeOf(BuildContext context) => Theme.of(context).extension<AIVoiceTheme>();

  /// Returns a resolved [AIVoiceTheme] from the nearest [Theme], filling unset fields from the
  /// ambient [AITheme] and Material [ThemeData].
  static AIVoiceTheme of(BuildContext context) {
    final theme = Theme.of(context);
    final isDark = theme.brightness == Brightness.dark;
    final aiThemeOverride = AITheme.maybeOf(context);
    final aiTheme = AITheme.of(context);
    final override = theme.extension<AIVoiceTheme>();

    final customPrimary = aiThemeOverride?.primaryColor;
    final defaultAgent = customPrimary != null
        ? [
            customPrimary,
            Color.lerp(customPrimary, Colors.white, 0.35)!,
            Color.lerp(customPrimary, Colors.white, 0.65)!,
          ]
        : (isDark ? defaultDarkAgentColors : defaultAgentColors);

    return AIVoiceTheme(
      agentColors: override?.agentColors ?? defaultAgent,
      userColors: override?.userColors ?? (isDark ? defaultDarkUserColors : defaultUserColors),
      captionBackgroundColor:
          override?.captionBackgroundColor ??
          (isDark ? const Color(0xE01C1C1C) : const Color(0xC71A1B25)),
      captionTextStyle:
          override?.captionTextStyle ??
          const TextStyle(color: Colors.white, fontSize: 15, fontWeight: FontWeight.w400),
      captionSpeakerStyle:
          override?.captionSpeakerStyle ??
          const TextStyle(color: Colors.white70, fontSize: 12, fontWeight: FontWeight.w500),
      controlBackgroundColor:
          override?.controlBackgroundColor ??
          (isDark ? const Color(0xFF323232) : const Color(0xFFEBEEF1)),
      controlForegroundColor: override?.controlForegroundColor ?? aiTheme.textPrimaryColor,
      activeControlBackgroundColor: override?.activeControlBackgroundColor ?? aiTheme.primaryColor,
      activeControlForegroundColor:
          override?.activeControlForegroundColor ?? aiTheme.onPrimaryColor,
      endCallBackgroundColor:
          override?.endCallBackgroundColor ??
          aiTheme.errorColor ??
          (isDark ? const Color(0xFFFC526A) : const Color(0xFFD90D10)),
      endCallForegroundColor: override?.endCallForegroundColor ?? Colors.white,
      contentPadding: override?.contentPadding ?? const EdgeInsets.all(16),
      controlSpacing: override?.controlSpacing ?? 24,
    );
  }

  @override
  AIVoiceTheme copyWith({
    List<Color>? agentColors,
    List<Color>? userColors,
    Color? captionBackgroundColor,
    TextStyle? captionTextStyle,
    TextStyle? captionSpeakerStyle,
    Color? controlBackgroundColor,
    Color? controlForegroundColor,
    Color? activeControlBackgroundColor,
    Color? activeControlForegroundColor,
    Color? endCallBackgroundColor,
    Color? endCallForegroundColor,
    EdgeInsetsGeometry? contentPadding,
    double? controlSpacing,
  }) => AIVoiceTheme(
    agentColors: agentColors ?? this.agentColors,
    userColors: userColors ?? this.userColors,
    captionBackgroundColor: captionBackgroundColor ?? this.captionBackgroundColor,
    captionTextStyle: captionTextStyle ?? this.captionTextStyle,
    captionSpeakerStyle: captionSpeakerStyle ?? this.captionSpeakerStyle,
    controlBackgroundColor: controlBackgroundColor ?? this.controlBackgroundColor,
    controlForegroundColor: controlForegroundColor ?? this.controlForegroundColor,
    activeControlBackgroundColor: activeControlBackgroundColor ?? this.activeControlBackgroundColor,
    activeControlForegroundColor: activeControlForegroundColor ?? this.activeControlForegroundColor,
    endCallBackgroundColor: endCallBackgroundColor ?? this.endCallBackgroundColor,
    endCallForegroundColor: endCallForegroundColor ?? this.endCallForegroundColor,
    contentPadding: contentPadding ?? this.contentPadding,
    controlSpacing: controlSpacing ?? this.controlSpacing,
  );

  @override
  AIVoiceTheme lerp(covariant AIVoiceTheme? other, double t) {
    if (other == null || identical(this, other)) return this;
    return AIVoiceTheme(
      agentColors: _lerpColorList(agentColors, other.agentColors, t),
      userColors: _lerpColorList(userColors, other.userColors, t),
      captionBackgroundColor: Color.lerp(captionBackgroundColor, other.captionBackgroundColor, t),
      captionTextStyle: TextStyle.lerp(captionTextStyle, other.captionTextStyle, t),
      captionSpeakerStyle: TextStyle.lerp(captionSpeakerStyle, other.captionSpeakerStyle, t),
      controlBackgroundColor: Color.lerp(controlBackgroundColor, other.controlBackgroundColor, t),
      controlForegroundColor: Color.lerp(controlForegroundColor, other.controlForegroundColor, t),
      activeControlBackgroundColor: Color.lerp(
        activeControlBackgroundColor,
        other.activeControlBackgroundColor,
        t,
      ),
      activeControlForegroundColor: Color.lerp(
        activeControlForegroundColor,
        other.activeControlForegroundColor,
        t,
      ),
      endCallBackgroundColor: Color.lerp(endCallBackgroundColor, other.endCallBackgroundColor, t),
      endCallForegroundColor: Color.lerp(endCallForegroundColor, other.endCallForegroundColor, t),
      contentPadding: EdgeInsetsGeometry.lerp(contentPadding, other.contentPadding, t),
      controlSpacing: lerpDouble(controlSpacing, other.controlSpacing, t),
    );
  }

  @override
  bool operator ==(Object other) {
    if (identical(this, other)) return true;
    return other is AIVoiceTheme &&
        listEquals(other.agentColors, agentColors) &&
        listEquals(other.userColors, userColors) &&
        other.captionBackgroundColor == captionBackgroundColor &&
        other.captionTextStyle == captionTextStyle &&
        other.captionSpeakerStyle == captionSpeakerStyle &&
        other.controlBackgroundColor == controlBackgroundColor &&
        other.controlForegroundColor == controlForegroundColor &&
        other.activeControlBackgroundColor == activeControlBackgroundColor &&
        other.activeControlForegroundColor == activeControlForegroundColor &&
        other.endCallBackgroundColor == endCallBackgroundColor &&
        other.endCallForegroundColor == endCallForegroundColor &&
        other.contentPadding == contentPadding &&
        other.controlSpacing == controlSpacing;
  }

  @override
  int get hashCode => Object.hash(
    agentColors == null ? null : Object.hashAll(agentColors!),
    userColors == null ? null : Object.hashAll(userColors!),
    captionBackgroundColor,
    captionTextStyle,
    captionSpeakerStyle,
    controlBackgroundColor,
    controlForegroundColor,
    activeControlBackgroundColor,
    activeControlForegroundColor,
    endCallBackgroundColor,
    endCallForegroundColor,
    contentPadding,
    controlSpacing,
  );
}

List<Color>? _lerpColorList(List<Color>? a, List<Color>? b, double t) {
  if (a == null && b == null) return null;
  if (a == null || b == null) return t < 0.5 ? a : b;
  if (a.length != b.length) return t < 0.5 ? a : b;
  return [for (var i = 0; i < a.length; i++) Color.lerp(a[i], b[i], t) ?? (t < 0.5 ? a[i] : b[i])];
}
