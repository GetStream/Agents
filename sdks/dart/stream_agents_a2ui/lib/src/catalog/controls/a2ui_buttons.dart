import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:stream_agents_a2ui/src/catalog/a2ui_resolved_theme.dart';

/// How a button the basic components draw stands out.
///
/// Internal to the package.
@internal
enum A2UIButtonKind {
  /// Filled with [A2UIResolvedTheme.accent], its label in
  /// [A2UIResolvedTheme.onAccent]: the button of the main action.
  filled,

  /// Filled with [A2UIResolvedTheme.subtleSurface], its label in
  /// [A2UIResolvedTheme.text]: a button beside the main action.
  tonal,

  /// No fill, a [A2UIResolvedTheme.border] outline, its label in
  /// [A2UIResolvedTheme.text].
  outlined,

  /// No fill and no outline, its label in [A2UIResolvedTheme.accent]: a
  /// button that reads as a link.
  text,
}

/// The height of a button the basic components draw.
///
/// Internal to the package.
@internal
enum A2UIButtonSize {
  /// 32 pixels high.
  small(32),

  /// 40 pixels high.
  medium(40),

  /// 48 pixels high.
  large(48);

  const A2UIButtonSize(this.height);

  /// The button's least height, which is also an icon button's width.
  final double height;
}

/// The Material [ButtonStyle] of a button of [kind] and [size] in [theme]:
/// its least size, padding, shape, label style and the colors of each state.
///
/// [padding] replaces the size's own, such as [EdgeInsets.zero] for a text
/// button whose label lines up with the text around it.
///
/// Internal to the package.
@internal
ButtonStyle a2uiButtonStyle(
  A2UIResolvedTheme theme, {
  A2UIButtonKind kind = A2UIButtonKind.filled,
  A2UIButtonSize size = A2UIButtonSize.medium,
  EdgeInsetsGeometry? padding,
}) {
  final (background, foreground) = switch (kind) {
    A2UIButtonKind.filled => (theme.accent, theme.onAccent),
    A2UIButtonKind.tonal => (theme.subtleSurface, theme.text),
    A2UIButtonKind.outlined => (Colors.transparent, theme.text),
    A2UIButtonKind.text => (Colors.transparent, theme.accent),
  };
  final hasFill = kind == A2UIButtonKind.filled || kind == A2UIButtonKind.tonal;
  final disabledForeground = theme.text.withValues(alpha: _disabledAlpha);
  return ButtonStyle(
    minimumSize: WidgetStatePropertyAll(Size(size.height, size.height)),
    padding: WidgetStatePropertyAll(padding ?? EdgeInsets.symmetric(horizontal: size.height / 2.5)),
    tapTargetSize: MaterialTapTargetSize.shrinkWrap,
    visualDensity: VisualDensity.standard,
    elevation: const WidgetStatePropertyAll(0),
    shape: WidgetStatePropertyAll(
      RoundedRectangleBorder(borderRadius: BorderRadius.circular(theme.buttonCornerRadius)),
    ),
    side: kind == A2UIButtonKind.outlined
        ? WidgetStateProperty.resolveWith(
            (states) => BorderSide(
              color: states.contains(WidgetState.disabled)
                  ? theme.border.withValues(alpha: _disabledAlpha)
                  : theme.border,
            ),
          )
        : null,
    textStyle: WidgetStatePropertyAll(theme.body.copyWith(fontWeight: FontWeight.w600)),
    backgroundColor: WidgetStateProperty.resolveWith((states) {
      if (!hasFill) return Colors.transparent;
      if (states.contains(WidgetState.disabled)) return theme.text.withValues(alpha: _disabledFillAlpha);
      return background;
    }),
    foregroundColor: WidgetStateProperty.resolveWith(
      (states) => states.contains(WidgetState.disabled) ? disabledForeground : foreground,
    ),
    iconColor: WidgetStateProperty.resolveWith(
      (states) => states.contains(WidgetState.disabled) ? disabledForeground : foreground,
    ),
    overlayColor: WidgetStateProperty.resolveWith((states) {
      if (states.contains(WidgetState.pressed)) return foreground.withValues(alpha: 0.12);
      if (states.contains(WidgetState.hovered) || states.contains(WidgetState.focused)) {
        return foreground.withValues(alpha: 0.08);
      }
      return null;
    }),
  );
}

/// The Material button of [kind] drawn with [style]: a [FilledButton] for
/// [A2UIButtonKind.filled] and [A2UIButtonKind.tonal], an [OutlinedButton] or
/// a [TextButton]. A `null` [onPressed] draws it disabled.
///
/// Internal to the package.
@internal
Widget a2uiButton({
  required A2UIButtonKind kind,
  required ButtonStyle style,
  required VoidCallback? onPressed,
  required Widget child,
}) {
  return switch (kind) {
    A2UIButtonKind.filled || A2UIButtonKind.tonal => FilledButton(onPressed: onPressed, style: style, child: child),
    A2UIButtonKind.outlined => OutlinedButton(onPressed: onPressed, style: style, child: child),
    A2UIButtonKind.text => TextButton(onPressed: onPressed, style: style, child: child),
  };
}

/// A square [IconButton] of [kind] and [size] holding [icon], read as
/// [tooltip]. A `null` [onPressed] draws it disabled.
///
/// Internal to the package.
@internal
Widget a2uiIconButton(
  A2UIResolvedTheme theme, {
  A2UIButtonKind kind = A2UIButtonKind.tonal,
  A2UIButtonSize size = A2UIButtonSize.medium,
  required VoidCallback? onPressed,
  String? tooltip,
  required Widget icon,
}) {
  return IconButton(
    onPressed: onPressed,
    tooltip: tooltip,
    style: a2uiButtonStyle(theme, kind: kind, size: size, padding: EdgeInsets.zero).copyWith(
      fixedSize: WidgetStatePropertyAll(Size.square(size.height)),
    ),
    icon: icon,
  );
}

// How much of a disabled button's label and outline show.
const _disabledAlpha = 0.38;

// How much of a disabled filled button's fill shows.
const _disabledFillAlpha = 0.12;
