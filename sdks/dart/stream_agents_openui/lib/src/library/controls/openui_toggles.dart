import 'package:flutter/material.dart';
import 'package:meta/meta.dart';
import 'package:stream_agents_openui/src/view/openui_view_scope.dart';

/// A [Checkbox] in the colors of the OpenUI around it.
///
/// Internal to the package.
@internal
class OpenUICheckbox extends StatelessWidget {
  /// Creates a checkbox ticked when [value].
  const OpenUICheckbox({super.key, required this.value, required this.onChanged});

  /// Whether it is ticked.
  final bool value;

  /// Called with the new value; `null` disables it.
  final ValueChanged<bool>? onChanged;

  @override
  Widget build(BuildContext context) {
    final theme = OpenUIViewScope.of(context).theme;
    final onChanged = this.onChanged;
    return Checkbox(
      value: value,
      onChanged: onChanged == null ? null : (value) => onChanged(value ?? false),
      activeColor: theme.accent,
      checkColor: theme.onAccent,
      side: WidgetStateBorderSide.resolveWith(
        (states) => states.contains(WidgetState.selected)
            ? BorderSide.none
            : BorderSide(color: states.contains(WidgetState.disabled) ? theme.tertiaryText : theme.border, width: 1.5),
      ),
      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(theme.smallCornerRadius)),
      materialTapTargetSize: MaterialTapTargetSize.shrinkWrap,
      visualDensity: VisualDensity.compact,
    );
  }
}

/// A [Switch] in the colors of the OpenUI around it.
///
/// Internal to the package.
@internal
class OpenUISwitch extends StatelessWidget {
  /// Creates a switch that is on when [value].
  const OpenUISwitch({super.key, required this.value, required this.onChanged});

  /// Whether it is on.
  final bool value;

  /// Called with the new value; `null` disables it.
  final ValueChanged<bool>? onChanged;

  @override
  Widget build(BuildContext context) {
    final theme = OpenUIViewScope.of(context).theme;
    return Switch(
      value: value,
      onChanged: onChanged,
      thumbColor: WidgetStateProperty.resolveWith(
        (states) => states.contains(WidgetState.selected) ? theme.onAccent : theme.secondaryText,
      ),
      trackColor: WidgetStateProperty.resolveWith(
        (states) => states.contains(WidgetState.selected) ? theme.accent : theme.subtleFill,
      ),
      trackOutlineColor: WidgetStateProperty.resolveWith(
        (states) => states.contains(WidgetState.selected) ? Colors.transparent : theme.border,
      ),
      materialTapTargetSize: MaterialTapTargetSize.shrinkWrap,
    );
  }
}

/// A [ListTile] in the colors and text styles of the OpenUI around it, with
/// the subtle fill and the accent when [selected].
///
/// Internal to the package.
@internal
class OpenUIListTile extends StatelessWidget {
  /// Creates a list tile.
  const OpenUIListTile({
    super.key,
    required this.title,
    this.subtitle,
    this.leading,
    this.trailing,
    this.selected = false,
    this.onTap,
  });

  /// What it shows.
  final Widget title;

  /// What it shows under [title].
  final Widget? subtitle;

  /// What it shows before [title].
  final Widget? leading;

  /// What it shows at its end.
  final Widget? trailing;

  /// Whether it is the one chosen.
  final bool selected;

  /// Called on a tap; `null` disables it.
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    final theme = OpenUIViewScope.of(context).theme;
    return ListTile(
      title: title,
      subtitle: subtitle,
      leading: leading,
      trailing: trailing,
      selected: selected,
      onTap: onTap,
      titleTextStyle: theme.body.copyWith(color: theme.text),
      subtitleTextStyle: theme.bodySmall.copyWith(color: theme.secondaryText),
      textColor: theme.text,
      iconColor: theme.secondaryText,
      selectedColor: theme.accent,
      selectedTileColor: theme.subtleFill,
      contentPadding: EdgeInsets.symmetric(horizontal: theme.lSpacing),
    );
  }
}
