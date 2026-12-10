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

// The corner radius of a checkbox's box.
const _checkboxRadius = 4.0;
