import 'dart:ui' show lerpDouble;

import 'package:flutter/foundation.dart';
// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';

/// Theme overrides for Stream Agents voice UI widgets such as `AgentVoiceView` and
/// `AgentCaptionView`.
///
/// Register an instance on [ThemeData.extensions] to customize the voice visualizer palettes,
/// closed-caption styling, control bar buttons, and layout spacing:
///
/// ```dart
/// MaterialApp(
///   theme: ThemeData(
///     extensions: const [
///       AgentVoiceTheme(
///         agentColors: [Color(0xFF005FFF)],
///         userColors: [Color(0xFFFF2626)],
///       ),
///     ],
///   ),
/// )
/// ```
///
/// Registering [AgentVoiceTheme] is completely optional: [AgentVoiceTheme.of] falls back to
/// defaults derived from the ambient [StreamTheme] and [ThemeData].
@immutable
class AgentVoiceTheme extends ThemeExtension<AgentVoiceTheme> {
  /// Creates an [AgentVoiceTheme].
  const AgentVoiceTheme({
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

  /// Default visualizer palette when the local user is speaking in light mode (deep Stream navy to
  /// blue).
  static const List<Color> defaultUserColors = [
    Color(0xFF142F63),
    Color(0xFF1B53BD),
    Color(0xFF4586FF),
  ];

  /// Default visualizer palette when the local user is speaking in dark mode (refined Stream slate
  /// ramp).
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

  /// Text style for the optional speaker label shown above or beside the caption text.
  final TextStyle? captionSpeakerStyle;

  /// Background color for standard inactive voice control buttons (mute, camera, flip).
  final Color? controlBackgroundColor;

  /// Icon/foreground color for standard inactive voice control buttons.
  final Color? controlForegroundColor;

  /// Background color for toggled-on / active voice control buttons (e.g., muted or camera on).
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

  /// Returns the registered [AgentVoiceTheme] on the nearest [Theme], or `null` if none was
  /// registered.
  static AgentVoiceTheme? maybeOf(BuildContext context) =>
      Theme.of(context).extension<AgentVoiceTheme>();

  /// Returns a resolved [AgentVoiceTheme] from the nearest [Theme], filling any unset fields
  /// from the ambient [StreamTheme] and [ThemeData].
  ///
  /// Never throws even when neither [AgentVoiceTheme] nor [StreamTheme] is registered on
  /// [ThemeData.extensions].
  static AgentVoiceTheme of(BuildContext context) {
    final theme = Theme.of(context);
    final isDark = theme.brightness == Brightness.dark;
    final streamTheme = StreamTheme.of(context);
    final colors = streamTheme.colorScheme;
    final textTheme = streamTheme.textTheme;
    final override = theme.extension<AgentVoiceTheme>();
    final hasCustomStream = theme.extension<StreamTheme>() != null;

    final defaultAgent = hasCustomStream
        ? [
            colors.accentPrimary,
            Color.lerp(colors.accentPrimary, Colors.white, 0.35)!,
            Color.lerp(colors.accentPrimary, Colors.white, 0.65)!,
          ]
        : (isDark ? defaultDarkAgentColors : defaultAgentColors);

    return AgentVoiceTheme(
      agentColors: override?.agentColors ?? defaultAgent,
      userColors: override?.userColors ?? (isDark ? defaultDarkUserColors : defaultUserColors),
      captionBackgroundColor:
          override?.captionBackgroundColor ??
          (isDark ? const Color(0xE01C1C1C) : const Color(0xC71A1B25)),
      captionTextStyle:
          override?.captionTextStyle ??
          textTheme.bodyDefault.copyWith(color: Colors.white, fontWeight: FontWeight.w400),
      captionSpeakerStyle:
          override?.captionSpeakerStyle ??
          textTheme.captionEmphasis.copyWith(color: Colors.white70, fontWeight: FontWeight.w500),
      controlBackgroundColor:
          override?.controlBackgroundColor ??
          (isDark ? const Color(0xFF323232) : const Color(0xFFEBEEF1)),
      controlForegroundColor: override?.controlForegroundColor ?? colors.textPrimary,
      activeControlBackgroundColor: override?.activeControlBackgroundColor ?? colors.accentPrimary,
      activeControlForegroundColor: override?.activeControlForegroundColor ?? colors.textOnAccent,
      endCallBackgroundColor:
          override?.endCallBackgroundColor ??
          (isDark ? const Color(0xFFFC526A) : const Color(0xFFD90D10)),
      endCallForegroundColor: override?.endCallForegroundColor ?? Colors.white,
      contentPadding: override?.contentPadding ?? EdgeInsets.all(streamTheme.spacing.md),
      controlSpacing: override?.controlSpacing ?? 24,
    );
  }

  @override
  AgentVoiceTheme copyWith({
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
  }) => AgentVoiceTheme(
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
  AgentVoiceTheme lerp(covariant AgentVoiceTheme? other, double t) {
    if (other == null || identical(this, other)) return this;
    return AgentVoiceTheme(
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
    return other is AgentVoiceTheme &&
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
