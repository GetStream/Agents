import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:stream_agents_a2ui/src/catalog/a2ui_resolved_theme.dart';

/// The colors and shape of a [Checkbox] in [theme]: filled with
/// [A2UIResolvedTheme.accent] and checked in [A2UIResolvedTheme.onAccent]
/// when checked, outlined in [A2UIResolvedTheme.border] when not.
///
/// Give it to the checkbox through a [CheckboxTheme].
///
/// Internal to the package.
@internal
CheckboxThemeData a2uiCheckboxTheme(A2UIResolvedTheme theme) {
  return CheckboxThemeData(
    materialTapTargetSize: MaterialTapTargetSize.shrinkWrap,
    visualDensity: VisualDensity.compact,
    shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(_checkboxRadius)),
    fillColor: WidgetStateProperty.resolveWith((states) {
      if (!states.contains(WidgetState.selected)) return Colors.transparent;
      if (states.contains(WidgetState.disabled)) return theme.accent.withValues(alpha: 0.38);
      return theme.accent;
    }),
    checkColor: WidgetStatePropertyAll(theme.onAccent),
    side: WidgetStateBorderSide.resolveWith((states) {
      if (states.contains(WidgetState.selected)) return const BorderSide(color: Colors.transparent);
      return BorderSide(color: theme.border, width: 1.5);
    }),
    overlayColor: WidgetStatePropertyAll(theme.accent.withValues(alpha: 0.08)),
  );
}

/// The colors of a [Switch] in [theme]: its track in
/// [A2UIResolvedTheme.accent] and its thumb in [A2UIResolvedTheme.onAccent]
/// when on, its track in [A2UIResolvedTheme.subtleSurface] outlined in
/// [A2UIResolvedTheme.border] when off.
///
/// Give it to the switch through a [SwitchTheme].
///
/// Internal to the package.
@internal
SwitchThemeData a2uiSwitchTheme(A2UIResolvedTheme theme) {
  return SwitchThemeData(
    materialTapTargetSize: MaterialTapTargetSize.shrinkWrap,
    thumbColor: WidgetStateProperty.resolveWith(
      (states) => states.contains(WidgetState.selected) ? theme.onAccent : theme.secondaryText,
    ),
    trackColor: WidgetStateProperty.resolveWith(
      (states) => states.contains(WidgetState.selected) ? theme.accent : theme.subtleSurface,
    ),
    trackOutlineColor: WidgetStateProperty.resolveWith(
      (states) => states.contains(WidgetState.selected) ? Colors.transparent : theme.border,
    ),
    overlayColor: WidgetStatePropertyAll(theme.accent.withValues(alpha: 0.08)),
  );
}

/// The colors and text of a [ListTile] in [theme]: its title in
/// [A2UIResolvedTheme.body] and [A2UIResolvedTheme.text], its subtitle in
/// [A2UIResolvedTheme.caption] and [A2UIResolvedTheme.secondaryText], and a
/// selected tile in [A2UIResolvedTheme.accent].
///
/// Give it to the tile through a [ListTileTheme].
///
/// Internal to the package.
@internal
ListTileThemeData a2uiListTileTheme(A2UIResolvedTheme theme) {
  return ListTileThemeData(
    dense: true,
    contentPadding: const EdgeInsets.symmetric(horizontal: 12),
    shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(theme.controlCornerRadius)),
    titleTextStyle: theme.body.copyWith(color: theme.text),
    subtitleTextStyle: theme.caption.copyWith(color: theme.secondaryText),
    iconColor: theme.secondaryText,
    textColor: theme.text,
    selectedColor: theme.accent,
    selectedTileColor: theme.accent.withValues(alpha: 0.08),
  );
}

// The corner radius of a checkbox's box.
const _checkboxRadius = 4.0;
