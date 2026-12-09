import 'package:flutter/material.dart';
import 'package:meta/meta.dart';
import 'package:stream_agents_openui/src/library/openui_resolved_theme.dart';
import 'package:stream_agents_openui/src/view/openui_view_scope.dart';

/// The decoration of a [TextField] drawn with [theme]: filled with the
/// surface, outlined with the border, the accent when focused and the error
/// color when [hasError].
///
/// [errorText] shows under the field; [hasError] without it only colors the
/// outline. [small] makes the field denser.
///
/// Internal to the package.
@internal
InputDecoration openUIInputDecoration(
  OpenUIResolvedTheme theme, {
  String? labelText,
  String? hintText,
  String? helperText,
  String? errorText,
  bool hasError = false,
  Widget? suffixIcon,
  bool small = false,
}) {
  OutlineInputBorder outline(Color color, [double width = 1]) => OutlineInputBorder(
    borderRadius: BorderRadius.circular(theme.mediumCornerRadius),
    borderSide: BorderSide(color: color, width: width),
  );
  final text = small ? theme.bodySmall : theme.body;
  return InputDecoration(
    labelText: labelText,
    hintText: hintText,
    helperText: helperText,
    errorText: errorText,
    // An empty error shows the error outline without a line under the field.
    error: hasError && errorText == null ? const SizedBox.shrink() : null,
    suffixIcon: suffixIcon,
    isDense: small,
    filled: true,
    fillColor: theme.surface,
    hoverColor: Colors.transparent,
    contentPadding: EdgeInsets.symmetric(horizontal: theme.mSpacing, vertical: small ? theme.sSpacing : theme.mSpacing),
    labelStyle: text.copyWith(color: theme.secondaryText),
    floatingLabelStyle: theme.caption.copyWith(color: theme.secondaryText),
    hintStyle: text.copyWith(color: theme.tertiaryText),
    helperStyle: theme.caption.copyWith(color: theme.secondaryText),
    errorStyle: theme.caption.copyWith(color: theme.error),
    suffixIconColor: theme.secondaryText,
    border: outline(theme.border),
    enabledBorder: outline(theme.border),
    disabledBorder: outline(theme.border.withValues(alpha: 0.5)),
    focusedBorder: outline(theme.accent, 1.5),
    errorBorder: outline(theme.error),
    focusedErrorBorder: outline(theme.error, 1.5),
  );
}

/// The style of what is typed in a field drawn with [theme].
///
/// Internal to the package.
@internal
TextStyle openUIFieldTextStyle(OpenUIResolvedTheme theme, {bool small = false}) =>
    (small ? theme.bodySmall : theme.body).copyWith(color: theme.text);

/// A line of help under a field, in the error color when [error].
///
/// Internal to the package.
@internal
class OpenUIHelperText extends StatelessWidget {
  /// Creates the help [text] of a field.
  const OpenUIHelperText(this.text, {super.key, this.error = false});

  /// What it says.
  final String text;

  /// Whether it is an error.
  final bool error;

  @override
  Widget build(BuildContext context) {
    final theme = OpenUIViewScope.of(context).theme;
    return Text(text, style: theme.caption.copyWith(color: error ? theme.error : theme.secondaryText));
  }
}
