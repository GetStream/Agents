import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:stream_agents_a2ui/src/catalog/a2ui_component_scope.dart';
import 'package:stream_agents_a2ui/src/catalog/a2ui_theme.dart';
import 'package:stream_agents_a2ui/src/catalog/basic/a2ui_input.dart';
import 'package:stream_agents_a2ui/src/catalog/basic/a2ui_modal.dart';
import 'package:stream_agents_a2ui/src/catalog/controls/a2ui_controls.dart';
import 'package:stream_agents_a2ui/src/surface/a2ui_surface_scope.dart';

/// Builds a `Button`: its child in a Material button of its `variant`, which
/// runs its action when the person taps it.
///
/// A `primary` button is a filled button in [A2UIThemeData.accent], a `borderless`
/// one shows its child in the accent color with no background, and any other
/// is a filled button on [A2UIThemeData.subtleSurface]. While one of its checks fails and blocks it, it is disabled, and the
/// messages of its failing checks show below it.
///
/// A button of only an `Icon` is an icon button, with the agent's
/// accessibility label as its tooltip.
///
/// A tap closes the keyboard of a field being typed in and runs the action,
/// which also opens the `Modal` the button is the trigger of, if any.
///
/// Internal to the package.
@internal
Widget buildA2UIButton(BuildContext context, A2UIComponentScope scope) {
  final theme = A2UISurfaceScope.of(context).theme;
  final failures = a2uiCheckFailuresOf(scope);
  final child = scope.child();
  // Each tap runs the action, as on iOS and Android: a second tap while the
  // first one's action runs sends a second event, so an agent that books
  // something treats a repeated event as a repeat.
  void handleTap() {
    FocusManager.instance.primaryFocus?.unfocus();
    unawaited(scope.performAction());
  }

  final isEnabled = !a2uiBlocks(failures);
  final (kind, padding) = switch (scope.hint('variant')) {
    'primary' => (A2UIButtonKind.filled, null),
    // A borderless button's child lines up with the text beside and above
    // it, as a link does.
    'borderless' => (A2UIButtonKind.text, EdgeInsets.zero),
    _ => (A2UIButtonKind.tonal, null),
  };
  final onPressed = isEnabled ? handleTap : null;
  // An icon on its own is an icon button, read by the agent's label as its
  // tooltip. Any other child is read as it is.
  final button = child != null && a2uiTypeOf(child) == 'Icon'
      ? a2uiIconButton(
          theme,
          kind: kind,
          onPressed: onPressed,
          tooltip: a2uiAccessibilityOf(scope).label,
          icon: A2UIModalOpener(onOpen: null, child: scope.build(child)),
        )
      : a2uiButton(
          kind: kind,
          style: a2uiButtonStyle(theme, kind: kind, padding: padding),
          onPressed: onPressed,
          // What the button holds doesn't open the modal again.
          child: A2UIModalOpener(onOpen: null, child: child == null ? const SizedBox.shrink() : scope.build(child)),
        );
  return Column(
    mainAxisSize: MainAxisSize.min,
    crossAxisAlignment: CrossAxisAlignment.start,
    children: [
      // The button needs a Material around it, which a surface may not have.
      Material(type: MaterialType.transparency, child: button),
      A2UIValidationMessages(failures: failures, theme: theme),
    ],
  );
}
