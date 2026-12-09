import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:stream_agents_a2ui/src/catalog/a2ui_resolved_theme.dart';

/// The [InputDecoration] of a text field in [theme], with no fill: an outline in
/// [A2UIResolvedTheme.border], [A2UIResolvedTheme.accent] while focused and
/// [A2UIResolvedTheme.error] when [hasError] or there is an [errorText], with
/// [A2UIResolvedTheme.controlCornerRadius] corners.
///
/// [helperText] shows below the field, and [errorText] in its place. A
/// [hintText] the screen reader should not read again, such as one the field's
/// label already says, is drawn with [readsHint] false.
///
/// Internal to the package.
@internal
InputDecoration a2uiInputDecoration(
  A2UIResolvedTheme theme, {
  String? hintText,
  bool readsHint = true,
  String? labelText,
  String? helperText,
  String? errorText,
  bool hasError = false,
  Widget? suffixIcon,
}) {
  OutlineInputBorder outline(Color color, [double width = 1]) {
    return OutlineInputBorder(
      borderRadius: BorderRadius.circular(theme.controlCornerRadius),
      borderSide: BorderSide(color: color, width: width),
    );
  }

  final showsError = hasError || errorText != null;
  final border = outline(showsError ? theme.error : theme.border);
  return InputDecoration(
    isDense: true,
    contentPadding: a2uiFieldPadding,
    hintText: readsHint ? hintText : null,
    hintStyle: theme.body.copyWith(color: theme.secondaryText),
    hint: hintText == null || readsHint
        ? null
        : ExcludeSemantics(
            child: Text(hintText, style: theme.body.copyWith(color: theme.secondaryText)),
          ),
    labelText: labelText,
    labelStyle: theme.label.copyWith(color: theme.secondaryText),
    floatingLabelStyle: theme.label.copyWith(color: showsError ? theme.error : theme.accent),
    helperText: helperText,
    helperStyle: theme.caption.copyWith(color: theme.secondaryText),
    errorText: errorText,
    errorStyle: theme.caption.copyWith(color: theme.error),
    suffixIcon: suffixIcon,
    suffixIconColor: theme.secondaryText,
    border: border,
    enabledBorder: border,
    disabledBorder: outline(theme.border.withValues(alpha: 0.38)),
    focusedBorder: outline(showsError ? theme.error : theme.accent, 1.5),
    errorBorder: outline(theme.error),
    focusedErrorBorder: outline(theme.error, 1.5),
  );
}

/// The space between a field's outline and what it holds.
///
/// Internal to the package.
@internal
const a2uiFieldPadding = EdgeInsets.symmetric(horizontal: 12, vertical: 10);

/// A field's outline around [child], for a field that is not a [TextField],
/// such as a date and time input: drawn as [a2uiInputDecoration] draws a
/// text field's.
///
/// Internal to the package.
@internal
class A2UIFieldFrame extends StatelessWidget {
  /// Creates an [A2UIFieldFrame].
  const A2UIFieldFrame({super.key, required this.theme, this.hasError = false, required this.child});

  /// The theme the frame is drawn with.
  final A2UIResolvedTheme theme;

  /// Whether the outline is drawn in [A2UIResolvedTheme.error].
  final bool hasError;

  /// What the frame holds.
  final Widget child;

  @override
  Widget build(BuildContext context) {
    final radius = BorderRadius.circular(theme.controlCornerRadius);
    // The outline is drawn over the padding, as a text field's is, so the frame
    // is as tall as a text field holding the same line.
    return ClipRRect(
      borderRadius: radius,
      child: DecoratedBox(
        decoration: ShapeDecoration(
          shape: RoundedRectangleBorder(
            side: BorderSide(color: hasError ? theme.error : theme.border),
            borderRadius: radius,
          ),
        ),
        child: Padding(padding: a2uiFieldPadding, child: child),
      ),
    );
  }
}
