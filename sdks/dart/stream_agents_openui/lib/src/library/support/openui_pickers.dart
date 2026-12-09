import 'package:flutter/material.dart';
import 'package:meta/meta.dart';
import 'package:stream_agents_openui/src/library/controls/controls.dart';
import 'package:stream_agents_openui/src/view/openui_view_scope.dart';

/// [date] as `yyyy-MM-dd`.
///
/// Internal to the package.
@internal
String openUIDateString(DateTime date) {
  String two(int value) => value.toString().padLeft(2, '0');
  return '${date.year.toString().padLeft(4, '0')}-${two(date.month)}-${two(date.day)}';
}

/// The day [text] starts with, written `yyyy-MM-dd`, or `null` when it holds
/// none.
///
/// Anything after the day must start with `T` or a space, as in a date-time,
/// or [text] holds no day.
///
/// Internal to the package.
@internal
DateTime? openUIParseDate(String? text) {
  if (text == null || text.length < 10) return null;
  if (text.length > 10 && text[10] != 'T' && text[10] != ' ') return null;
  final match = RegExp(r'^(\d{4})-(\d{2})-(\d{2})$').firstMatch(text.substring(0, 10));
  if (match == null) return null;
  final (year, month, day) = (int.parse(match[1]!), int.parse(match[2]!), int.parse(match[3]!));
  // A year before 1000 is a typo, not a day a date picker can show.
  if (year < 1000) return null;
  final date = DateTime(year, month, day);
  // Rolled over, such as February 30th: no such day.
  if (date.month != month || date.day != day) return null;
  return date;
}

/// The day the person picks in a date picker drawn with the reply's theme,
/// starting at [initial] and no earlier than [first]; `null` when they
/// cancel.
///
/// Internal to the package.
@internal
Future<DateTime?> pickOpenUIDate(BuildContext context, {DateTime? initial, DateTime? first}) {
  final theme = OpenUIViewScope.of(context).theme;
  final colors = theme;
  final firstDate = first ?? DateTime(1900);
  var start = initial ?? DateTime.now();
  if (start.isBefore(firstDate)) start = firstDate;
  // Never before [firstDate]: a model may send a `from` after the fixed end.
  final lastDate = firstDate.isAfter(DateTime(2200)) ? firstDate : DateTime(2200);
  if (start.isAfter(lastDate)) start = lastDate;
  final base = Theme.of(context);
  final brightness = ThemeData.estimateBrightnessForColor(colors.surface);
  final picker = base.copyWith(
    colorScheme: ColorScheme(
      brightness: brightness,
      primary: colors.accent,
      onPrimary: colors.onAccent,
      secondary: colors.accent,
      onSecondary: colors.onAccent,
      error: colors.error,
      onError: colors.onAccent,
      surface: colors.surface,
      onSurface: colors.text,
      onSurfaceVariant: colors.secondaryText,
      outline: colors.border,
      outlineVariant: colors.border,
      surfaceContainerHigh: colors.surface,
    ),
    datePickerTheme: DatePickerThemeData(
      backgroundColor: colors.surface,
      headerBackgroundColor: colors.surface,
      headerForegroundColor: colors.text,
      surfaceTintColor: const Color(0x00000000),
      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(theme.cornerRadius)),
    ),
  );
  return showDatePicker(
    context: context,
    initialDate: start,
    firstDate: firstDate,
    lastDate: lastDate,
    builder: (context, child) => Theme(data: picker, child: child!),
  );
}

/// The value of the option the person picks in a sheet of [options], each a
/// value and its label, with [selected] checked; `null` when they close it.
///
/// Internal to the package.
@internal
Future<String?> pickOpenUIOption(
  BuildContext context, {
  required List<(String, String)> options,
  required String? selected,
}) {
  return showOpenUISheet<String>(
    context,
    isDismissible: true,
    builder: (context, scrollController) {
      final theme = OpenUIViewScope.of(context).theme;
      return ListView(
        controller: scrollController,
        shrinkWrap: true,
        padding: EdgeInsets.symmetric(vertical: theme.mSpacing),
        children: [
          for (final (value, label) in options)
            OpenUIListTile(
              selected: value == selected,
              onTap: () => Navigator.of(context).pop(value),
              title: Text(label),
              trailing: value == selected ? const Icon(Icons.check_rounded) : null,
            ),
        ],
      );
    },
  );
}
