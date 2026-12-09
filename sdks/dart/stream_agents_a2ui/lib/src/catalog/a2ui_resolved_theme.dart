import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:stream_agents_a2ui/src/catalog/a2ui_theme.dart';
import 'package:stream_agents_ui/stream_agents_ui.dart';

/// An [A2UIThemeData] with every field resolved, which the basic components
/// draw with.
///
/// Resolution order is: the surface's own theme, then the nearest
/// [A2UITheme], then the defaults from the app's [AITheme] and Material
/// [ThemeData], so dark mode follows the app.
///
/// Internal to the package.
@immutable
@internal
final class A2UIResolvedTheme {
  /// Creates a theme from its colors, its text styles and its corner radii.
  A2UIResolvedTheme({
    required this.accent,
    required this.onAccent,
    required this.text,
    required this.secondaryText,
    required this.surface,
    required this.subtleSurface,
    required this.border,
    required this.error,
    required this.warning,
    required this.body,
    required this.caption,
    required this.label,
    required List<TextStyle> headings,
    required this.cornerRadius,
    required this.buttonCornerRadius,
    required this.controlCornerRadius,
  }) : assert(headings.isNotEmpty, 'A theme needs at least one heading style.'),
       headings = List.unmodifiable(headings);

  /// Resolves the theme at [context], with [override], the surface's own
  /// theme, layered on top.
  factory A2UIResolvedTheme.resolve(BuildContext context, {A2UIThemeData? override}) {
    return A2UIResolvedTheme.fromData(
      A2UITheme.of(context).merge(override),
      A2UIThemeData.fromAITheme(AITheme.of(context), Theme.of(context)),
    );
  }

  /// Fills [data]'s unset fields from [defaults], which sets every field, as
  /// [A2UIThemeData.fromAITheme] does.
  factory A2UIResolvedTheme.fromData(A2UIThemeData data, A2UIThemeData defaults) {
    final theme = defaults.merge(data);
    return A2UIResolvedTheme(
      accent: theme.accent!,
      onAccent: theme.onAccent!,
      text: theme.text!,
      secondaryText: theme.secondaryText!,
      surface: theme.surface!,
      subtleSurface: theme.subtleSurface!,
      border: theme.border!,
      error: theme.error!,
      warning: theme.warning!,
      body: theme.body!,
      caption: theme.caption!,
      label: theme.label!,
      headings: theme.headings!,
      cornerRadius: theme.cornerRadius!,
      buttonCornerRadius: theme.buttonCornerRadius!,
      controlCornerRadius: theme.controlCornerRadius!,
    );
  }

  /// See [A2UIThemeData.accent].
  final Color accent;

  /// See [A2UIThemeData.onAccent].
  final Color onAccent;

  /// See [A2UIThemeData.text].
  final Color text;

  /// See [A2UIThemeData.secondaryText].
  final Color secondaryText;

  /// See [A2UIThemeData.surface].
  final Color surface;

  /// See [A2UIThemeData.subtleSurface].
  final Color subtleSurface;

  /// See [A2UIThemeData.border].
  final Color border;

  /// See [A2UIThemeData.error].
  final Color error;

  /// See [A2UIThemeData.warning].
  final Color warning;

  /// See [A2UIThemeData.body].
  final TextStyle body;

  /// See [A2UIThemeData.caption].
  final TextStyle caption;

  /// See [A2UIThemeData.label].
  final TextStyle label;

  /// See [A2UIThemeData.headings].
  final List<TextStyle> headings;

  /// See [A2UIThemeData.cornerRadius].
  final double cornerRadius;

  /// See [A2UIThemeData.buttonCornerRadius].
  final double buttonCornerRadius;

  /// See [A2UIThemeData.controlCornerRadius].
  final double controlCornerRadius;

  /// The style of headings of [level], counted from 1.
  ///
  /// A [level] below 1 gives the first of [headings], and one past the last
  /// gives the last.
  TextStyle heading(int level) => headings[level.clamp(1, headings.length) - 1];

  @override
  bool operator ==(Object other) {
    if (identical(other, this)) return true;
    return other is A2UIResolvedTheme &&
        other.accent == accent &&
        other.onAccent == onAccent &&
        other.text == text &&
        other.secondaryText == secondaryText &&
        other.surface == surface &&
        other.subtleSurface == subtleSurface &&
        other.border == border &&
        other.error == error &&
        other.warning == warning &&
        other.body == body &&
        other.caption == caption &&
        other.label == label &&
        listEquals(other.headings, headings) &&
        other.cornerRadius == cornerRadius &&
        other.buttonCornerRadius == buttonCornerRadius &&
        other.controlCornerRadius == controlCornerRadius;
  }

  @override
  int get hashCode => Object.hash(
    accent,
    onAccent,
    text,
    secondaryText,
    surface,
    subtleSurface,
    border,
    error,
    warning,
    body,
    caption,
    label,
    Object.hashAll(headings),
    cornerRadius,
    buttonCornerRadius,
    controlCornerRadius,
  );
}
