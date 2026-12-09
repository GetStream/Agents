import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_openui/src/library/openui_library.dart';
import 'package:stream_agents_openui/src/library/openui_theme.dart';
import 'package:stream_agents_openui/src/view/openui_view.dart';
import 'package:stream_agents_ui/stream_agents_ui.dart';

import '../openui_test_app.dart';

const _brand = Color(0xFF8E24AA);
const _red = Color(0xFFFF0000);
const _green = Color(0xFF00FF00);

// A card with a header, a link and a primary button.
const _card = '''
root = Card([CardHeader("Title"), TextContent("Read [go](https://getstream.io)"), Buttons([Button("Send", @ToAssistant("Send"))])])
''';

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

// The style of the text span that holds [text], merged into its paragraph's.
TextStyle _styleOf(WidgetTester tester, String text) {
  final paragraph = tester.widget<RichText>(
    find.byWidgetPredicate((widget) => widget is RichText && widget.text.toPlainText().contains(text)).first,
  );
  TextStyle? found;
  paragraph.text.visitChildren((span) {
    if (span is TextSpan && span.text != null && span.text!.contains(text)) {
      found = span.style;
      return false;
    }
    return true;
  });
  return paragraph.text.style!.merge(found);
}

// The fill of the primary button.
Color? _buttonColor(WidgetTester tester) =>
    tester.widget<FilledButton>(find.byType(FilledButton)).style!.backgroundColor!.resolve({});

// The decoration of the card.
BoxDecoration _cardDecoration(WidgetTester tester) =>
    tester.widget<DecoratedBox>(find.byType(DecoratedBox).first).decoration as BoxDecoration;

Future<void> _pumpCard(WidgetTester tester, {ThemeData? appTheme, OpenUIThemeData? theme}) async {
  final runtime = testRuntime();
  addTearDown(runtime.dispose);
  await pumpOpenUI(tester, runtime, program: _card, appTheme: appTheme, theme: theme);
}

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
      expect(data.surface, ai.surfaceColor);
      expect(data.sunkenSurface, ai.backgroundColor);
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
      expect(dark.surface, AITheme.dark().surfaceColor);
      expect(dark.text, AITheme.dark().textPrimaryColor);
      expect(OpenUIThemeData.fromAITheme(const AITheme(), ThemeData.light()).surface, AITheme.light().surfaceColor);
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

  group('a card under AITheme.brand', () {
    testWidgets('draws its button, link, text, surface and border with the AITheme', (tester) async {
      final ai = AITheme.brand(primary: _brand);
      await _pumpCard(tester, appTheme: ai.toThemeData());

      expect(_buttonColor(tester), _brand);
      expect(_styleOf(tester, 'go').color, _brand);
      expect(_styleOf(tester, 'Title').color, ai.textPrimaryColor);
      final card = _cardDecoration(tester);
      expect(card.color, ai.surfaceColor);
      final border = ai.borderColor!;
      expect((card.border! as Border).top.color, border.withValues(alpha: border.a * 0.6));
    });

    testWidgets('draws with the OpenUI theme where the app sets one', (tester) async {
      await _pumpCard(
        tester,
        appTheme: AITheme.brand(primary: _brand).toThemeData(),
        theme: OpenUIThemeData(accent: _red, text: _red, surface: _green),
      );

      expect(_buttonColor(tester), _red);
      expect(_styleOf(tester, 'go').color, _red);
      expect(_styleOf(tester, 'Title').color, _red);
      expect(_cardDecoration(tester).color, _green);
    });

    testWidgets('an enclosing OpenUITheme wins over the AITheme too', (tester) async {
      final runtime = testRuntime();
      addTearDown(runtime.dispose);
      runtime.update(_card, isStreaming: false);
      await tester.pumpWidget(
        testApp(
          OpenUITheme(
            data: OpenUIThemeData(accent: _red),
            child: OpenUIView(runtime: runtime, library: OpenUILibrary.chat),
          ),
          appTheme: AITheme.brand(primary: _brand).toThemeData(),
        ),
      );

      expect(_buttonColor(tester), _red);
    });

    testWidgets('follows the app into dark mode', (tester) async {
      final light = AITheme.brand(primary: _brand);
      final dark = AITheme.brand(primary: _brand, brightness: Brightness.dark);
      await _pumpCard(tester, appTheme: light.toThemeData());
      expect(_cardDecoration(tester).color, light.surfaceColor);

      await _pumpCard(tester, appTheme: dark.toThemeData());
      // The app animates to its new theme.
      await tester.pump(const Duration(seconds: 1));

      expect(_cardDecoration(tester).color, dark.surfaceColor);
      expect(_styleOf(tester, 'Title').color, dark.textPrimaryColor);
      expect(_buttonColor(tester), _brand);
      expect(dark.surfaceColor, isNot(light.surfaceColor));
    });

    testWidgets('follows a dark Material theme without an AITheme', (tester) async {
      await _pumpCard(tester, appTheme: ThemeData.dark());

      expect(_cardDecoration(tester).color, AITheme.dark().surfaceColor);
      expect(_buttonColor(tester), AITheme.dark().primaryColor);
    });
  });
}
