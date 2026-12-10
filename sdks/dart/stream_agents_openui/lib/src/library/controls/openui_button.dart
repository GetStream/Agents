import 'package:flutter/material.dart';
import 'package:meta/meta.dart';
import 'package:stream_agents_openui/src/library/openui_resolved_theme.dart';
import 'package:stream_agents_openui/src/view/openui_view_scope.dart';

/// Which Material button an [OpenUIButton] is.
///
/// Internal to the package.
@internal
enum OpenUIButtonKind {
  /// A [FilledButton] in the accent color, or the error color when
  /// destructive.
  filled,

  /// An [OutlinedButton] with the theme's border.
  outlined,

  /// A [TextButton], with no fill or border.
  text,
}

/// How tall an [OpenUIButton] is at least.
///
/// Internal to the package.
@internal
enum OpenUIButtonSize {
  /// 32 points.
  small(32, 16),

  /// 40 points.
  medium(40, 20),

  /// 48 points.
  large(48, 24);

  const OpenUIButtonSize(this.height, this.iconSize);

  /// The least height, and the width of an icon button.
  final double height;

  /// The size of the button's icon.
  final double iconSize;
}

/// The style of a Material button of [kind] and [size] drawn with [theme]: its
/// height, padding, shape, label style and the colors of each state.
///
/// [destructive] draws it in the error color. [iconOnly] makes it a square of
/// its height with no padding. [shape] replaces the default pill.
///
/// Internal to the package.
@internal
ButtonStyle openUIButtonStyle(
  OpenUIResolvedTheme theme, {
  OpenUIButtonKind kind = OpenUIButtonKind.filled,
  OpenUIButtonSize size = OpenUIButtonSize.medium,
  bool destructive = false,
  bool iconOnly = false,
  OutlinedBorder? shape,
}) {
  final tone = destructive ? theme.error : theme.accent;
  final foreground = switch (kind) {
    OpenUIButtonKind.filled => theme.onAccent,
    _ => destructive ? theme.error : theme.text,
  };
  final background = kind == OpenUIButtonKind.filled ? tone : Colors.transparent;
  final disabledBackground = kind == OpenUIButtonKind.filled ? theme.subtleFill : Colors.transparent;
  return ButtonStyle(
    minimumSize: WidgetStatePropertyAll(Size.square(size.height)),
    fixedSize: iconOnly ? WidgetStatePropertyAll(Size.square(size.height)) : null,
    padding: WidgetStatePropertyAll(
      iconOnly
          ? EdgeInsets.zero
          : EdgeInsets.symmetric(
              horizontal: size == OpenUIButtonSize.small ? theme.mSpacing : theme.lSpacing,
              vertical: theme.xsSpacing,
            ),
    ),
    tapTargetSize: MaterialTapTargetSize.shrinkWrap,
    visualDensity: VisualDensity.standard,
    shape: WidgetStatePropertyAll(
      shape ?? RoundedSuperellipseBorder(borderRadius: BorderRadius.circular(theme.pillCornerRadius)),
    ),
    textStyle: WidgetStatePropertyAll(
      (size == OpenUIButtonSize.small ? theme.bodySmall : theme.body).copyWith(fontWeight: FontWeight.w600),
    ),
    iconSize: WidgetStatePropertyAll(size.iconSize),
    backgroundColor: WidgetStateProperty.resolveWith(
      (states) => states.contains(WidgetState.disabled) ? disabledBackground : background,
    ),
    foregroundColor: WidgetStateProperty.resolveWith(
      (states) => states.contains(WidgetState.disabled) ? theme.tertiaryText : foreground,
    ),
    iconColor: WidgetStateProperty.resolveWith(
      (states) => states.contains(WidgetState.disabled) ? theme.tertiaryText : foreground,
    ),
    overlayColor: WidgetStateProperty.resolveWith(
      (states) => states.contains(WidgetState.pressed)
          ? foreground.withValues(alpha: 0.12)
          : states.contains(WidgetState.hovered) || states.contains(WidgetState.focused)
          ? foreground.withValues(alpha: 0.08)
          : null,
    ),
    side: kind == OpenUIButtonKind.outlined
        ? WidgetStateProperty.resolveWith(
            (states) => BorderSide(
              color: states.contains(WidgetState.disabled)
                  ? theme.border.withValues(alpha: 0.5)
                  : destructive
                  ? theme.error
                  : theme.border,
            ),
          )
        : null,
    elevation: const WidgetStatePropertyAll(0),
  );
}

/// A Material button styled with [openUIButtonStyle] from the theme of the
/// OpenUI around it: a [FilledButton], [OutlinedButton] or [TextButton] by
/// [kind].
///
/// Internal to the package.
@internal
class OpenUIButton extends StatelessWidget {
  /// Creates a button labelled [child].
  const OpenUIButton({
    super.key,
    this.kind = OpenUIButtonKind.filled,
    this.size = OpenUIButtonSize.medium,
    this.destructive = false,
    this.shape,
    required this.onPressed,
    required Widget this.child,
  }) : icon = null,
       tooltip = null;

  /// Creates a square button that shows [icon], with [tooltip] on a long
  /// press or hover.
  const OpenUIButton.icon({
    super.key,
    this.kind = OpenUIButtonKind.filled,
    this.size = OpenUIButtonSize.medium,
    this.destructive = false,
    this.shape,
    required this.onPressed,
    required Widget this.icon,
    this.tooltip,
  }) : child = null;

  /// Which Material button it is.
  final OpenUIButtonKind kind;

  /// How tall it is at least.
  final OpenUIButtonSize size;

  /// Whether it is drawn in the error color.
  final bool destructive;

  /// The shape in place of the pill, such as a [CircleBorder].
  final OutlinedBorder? shape;

  /// Called on a tap; `null` disables the button.
  final VoidCallback? onPressed;

  /// The label, or `null` for an icon button.
  final Widget? child;

  /// The icon of an icon button.
  final Widget? icon;

  /// The tooltip of an icon button.
  final String? tooltip;

  @override
  Widget build(BuildContext context) {
    final style = openUIButtonStyle(
      OpenUIViewScope.of(context).theme,
      kind: kind,
      size: size,
      destructive: destructive,
      iconOnly: icon != null,
      shape: shape,
    );
    final content = icon ?? child!;
    final Widget button = switch (kind) {
      OpenUIButtonKind.filled => FilledButton(style: style, onPressed: onPressed, child: content),
      OpenUIButtonKind.outlined => OutlinedButton(style: style, onPressed: onPressed, child: content),
      OpenUIButtonKind.text => TextButton(style: style, onPressed: onPressed, child: content),
    };
    // An icon button keeps its own size, at the start, where its parent would
    // stretch it (a card's column), as it does on Android.
    final sized = icon == null
        ? button
        : Align(alignment: AlignmentDirectional.centerStart, widthFactor: 1, heightFactor: 1, child: button);
    if (tooltip case final message?) return Tooltip(message: message, child: sized);
    return sized;
  }
}
