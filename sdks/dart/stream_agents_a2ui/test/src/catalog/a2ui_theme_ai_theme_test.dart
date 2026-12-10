import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_a2ui/stream_agents_a2ui.dart';
import 'package:stream_agents_ui/stream_agents_ui.dart';

// The SDK's card look, as #3277 gives it by default: an app passes it to the
// renderer's `theme:` to have it here.
void main() {
  group('A2UIThemeData.fromAITheme', () {
    for (final (name, ai) in [
      ('the light AITheme', AITheme.light()),
      ('the dark AITheme', AITheme.dark()),
      ('an AITheme that sets nothing', const AITheme()),
    ]) {
      test('leaves no field null from $name', () {
        final data = A2UIThemeData.fromAITheme(ai, _material);

        expect(_fieldsOf(data), everyElement(isNotNull));
      });
    }

    for (final (name, read, token) in <(String, Object? Function(A2UIThemeData), Color? Function(AITheme))>[
      ('accent', (t) => t.accent, (ai) => ai.primaryColor),
      ('color on the accent', (t) => t.onAccent, (ai) => ai.onPrimaryColor),
      ('text color', (t) => t.text, (ai) => ai.textPrimaryColor),
      ('secondary text color', (t) => t.secondaryText, (ai) => ai.textSecondaryColor),
      ('surface', (t) => t.surface, (ai) => ai.surfaceSubtleColor),
      ('subtle surface', (t) => t.subtleSurface, (ai) => ai.surfaceColor),
      ('border', (t) => t.border, (ai) => ai.borderColor),
      ('error color', (t) => t.error, (ai) => ai.errorColor),
      ('warning color', (t) => t.warning, (ai) => ai.warningColor),
    ]) {
      test("the $name is the AITheme's", () {
        expect(read(A2UIThemeData.fromAITheme(_brand, _material)), token(_brand));
      });
    }

    test('the colors an AITheme leaves unset come from the Material color scheme', () {
      final material = ThemeData(colorScheme: ColorScheme.fromSeed(seedColor: _override));

      final data = A2UIThemeData.fromAITheme(const AITheme(), material);

      expect(
        (data.accent, data.text, data.border),
        (
          material.colorScheme.primary,
          material.colorScheme.onSurface,
          material.colorScheme.outline,
        ),
      );
    });

    test("the body style is the AITheme's assistant text style, without its color", () {
      final data = A2UIThemeData.fromAITheme(_brand, _material);

      expect(
        (data.body!.fontSize, data.body!.height, data.body!.color),
        (
          _brand.assistantTextStyle!.fontSize,
          _brand.assistantTextStyle!.height,
          null,
        ),
      );
    });

    test("without an assistant text style, the body style is Material's medium body style", () {
      final material = _material;

      final data = A2UIThemeData.fromAITheme(const AITheme(), material);

      expect(data.body!.fontSize, material.textTheme.bodyMedium!.fontSize);
    });

    test('the caption and the label are the small body and the large label styles', () {
      final text = _material.textTheme;

      final data = A2UIThemeData.fromAITheme(_brand, _material);

      expect((data.caption!.fontSize, data.label!.fontSize), (text.bodySmall!.fontSize, text.labelLarge!.fontSize));
    });

    test('the headings get smaller from level 1 down', () {
      final sizes = A2UIThemeData.fromAITheme(_brand, _material).headings!.map((style) => style.fontSize!).toList();

      expect(sizes, [...sizes]..sort((a, b) => b.compareTo(a)));
      expect(sizes.first, greaterThan(sizes.last));
    });

    test('no text style has a color, so text takes the color around it', () {
      final data = A2UIThemeData.fromAITheme(_brand, _material);

      expect(
        [data.body, data.caption, data.label, ...data.headings!].map((style) => style!.color),
        everyElement(isNull),
      );
    });

    test("the corner radii are those of stream_agents_ui's cards, and buttons are fully rounded", () {
      final data = A2UIThemeData.fromAITheme(_brand, _material);

      expect((data.cornerRadius, data.controlCornerRadius), (14.0, 10.0));
      expect(data.buttonCornerRadius, greaterThanOrEqualTo(1000));
    });
  });
}

const _primary = Color(0xFFE65100);
const _override = Color(0xFF00897B);
final _brand = AITheme.brand(primary: _primary);

// A Material theme with its text sizes, as an app's is under MaterialApp.
final _material = ThemeData.localize(ThemeData(), ThemeData().typography.englishLike);

List<Object?> _fieldsOf(A2UIThemeData data) => [
  data.accent,
  data.onAccent,
  data.text,
  data.secondaryText,
  data.surface,
  data.subtleSurface,
  data.border,
  data.error,
  data.warning,
  data.body,
  data.caption,
  data.label,
  data.headings,
  data.cornerRadius,
  data.buttonCornerRadius,
  data.controlCornerRadius,
];
