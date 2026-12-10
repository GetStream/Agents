import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_openui/src/library/openui_theme.dart';
import 'package:stream_agents_ui/stream_agents_ui.dart';

const _brand = Color(0xFF8E24AA);
const _red = Color(0xFFFF0000);

// Every value of [data] but the chart palette, by name.
Map<String, Object?> _values(OpenUIThemeData d) => {
  'accent': d.accent,
  'onAccent': d.onAccent,
  'text': d.text,
  'secondaryText': d.secondaryText,
  'tertiaryText': d.tertiaryText,
  'surface': d.surface,
  'sunkenSurface': d.sunkenSurface,
  'subtleFill': d.subtleFill,
  'border': d.border,
  'success': d.success,
  'warning': d.warning,
  'error': d.error,
  'info': d.info,
  'neutral': d.neutral,
  'xsSpacing': d.xsSpacing,
  'sSpacing': d.sSpacing,
  'mSpacing': d.mSpacing,
  'lSpacing': d.lSpacing,
  'xlSpacing': d.xlSpacing,
  'xxlSpacing': d.xxlSpacing,
  'smallCornerRadius': d.smallCornerRadius,
  'mediumCornerRadius': d.mediumCornerRadius,
  'cornerRadius': d.cornerRadius,
  'pillCornerRadius': d.pillCornerRadius,
  'title': d.title,
  'heading': d.heading,
  'body': d.body,
  'bodyLarge': d.bodyLarge,
  'bodySmall': d.bodySmall,
  'caption': d.caption,
  'code': d.code,
  'metric': d.metric,
};

// The SDK's card look, as #3277 gives it by default: an app passes it to the
// renderer's `theme:` to have it here.
void main() {
  group('fromAITheme', () {
    for (final (name, ai) in [
      ('an empty AITheme', const AITheme()),
      ('AITheme.light', AITheme.light()),
      ('AITheme.dark', AITheme.dark()),
    ]) {
      for (final material in [ThemeData.light(), ThemeData.dark()]) {
        test('leaves no value but the chart palette null for $name under ${material.brightness.name}', () {
          final data = OpenUIThemeData.fromAITheme(ai, material);

          for (final MapEntry(:key, :value) in _values(data).entries) {
            expect(value, isNotNull, reason: key);
          }
          expect(data.chartPalette, isNull);
        });
      }
    }

    test('takes the colors of the AITheme', () {
      final ai = AITheme.brand(primary: _brand);
      final data = OpenUIThemeData.fromAITheme(ai, ThemeData.light());

      expect(data.accent, _brand);
      expect(data.onAccent, ai.onPrimaryColor);
      expect(data.text, ai.textPrimaryColor);
      expect(data.secondaryText, ai.textSecondaryColor);
      expect(data.tertiaryText, ai.textTertiaryColor);
      expect(data.surface, ai.surfaceSubtleColor);
      expect(data.sunkenSurface, ai.surfaceColor);
      expect(data.sunkenSurface, isNot(data.subtleFill));
      expect(data.subtleFill, ai.surfaceSubtleColor);
      expect(data.border, ai.borderColor);
      expect(data.success, ai.successColor);
      expect(data.warning, ai.warningColor);
      expect(data.error, ai.errorColor);
      expect(data.info, _brand);
    });

    test('takes what the AITheme leaves unset from the SDK theme of the brightness', () {
      final dark = OpenUIThemeData.fromAITheme(const AITheme(primaryColor: _brand), ThemeData.dark());

      expect(dark.accent, _brand);
      expect(dark.surface, AITheme.dark().surfaceSubtleColor);
      expect(dark.text, AITheme.dark().textPrimaryColor);
      expect(
        OpenUIThemeData.fromAITheme(const AITheme(), ThemeData.light()).surface,
        AITheme.light().surfaceSubtleColor,
      );
    });

    test('takes the body from the assistant text and the other styles from the Material text theme', () {
      final material = ThemeData.light();
      const ai = AITheme(assistantTextStyle: TextStyle(fontSize: 17, height: 1.3, color: _red));
      final data = OpenUIThemeData.fromAITheme(ai, material);

      expect((data.body!.fontSize, data.body!.height, data.body!.color), (17, 1.3, null));
      // A ThemeData made outside a build has no sizes of its own: they come from its typography.
      final sizes = material.typography.englishLike;
      expect(data.title!.fontSize, sizes.titleMedium!.fontSize);
      expect(data.heading!.fontSize, sizes.titleSmall!.fontSize);
      expect(data.bodyLarge!.fontSize, sizes.bodyLarge!.fontSize);
      expect(data.bodySmall!.fontSize, sizes.bodySmall!.fontSize);
      expect(data.caption!.fontSize, sizes.labelSmall!.fontSize);
      expect(data.title!.fontSize, isNot(data.caption!.fontSize));
      for (final MapEntry(:key, :value) in _values(data).entries) {
        if (value is TextStyle) {
          expect((value.color, value.inherit), (null, true), reason: key);
        }
      }
      expect(OpenUIThemeData.fromAITheme(const AITheme(), material).body!.fontSize, sizes.bodyMedium!.fontSize);
    });
  });
}
