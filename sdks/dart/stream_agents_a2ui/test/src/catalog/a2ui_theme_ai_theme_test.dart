import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_a2ui/src/core/a2ui_adapter.dart';
import 'package:stream_agents_a2ui/src/surface/a2ui_surface_view.dart';
import 'package:stream_agents_a2ui/stream_agents_a2ui.dart';
import 'package:stream_agents_ui/stream_agents_ui.dart';

import '../a2ui_test_app.dart';

// A reply's A2UI takes its look from the app's AITheme: a card under a brand
// theme draws with its values, an A2UITheme's values win over them, and dark
// mode follows the app.
void main() {
  group('a card under a brand AITheme', () {
    testWidgets("draws its primary button in the brand's primary color", (tester) async {
      await _pumpCard(tester, aiTheme: _brand);

      expect(_fillOf(tester, FilledButton), _primary);
    });

    testWidgets("draws its primary button's label in the brand's color on primary", (tester) async {
      await _pumpCard(tester, aiTheme: _brand);

      expect(_colorOf(tester, 'Book'), _brand.onPrimaryColor);
    });

    testWidgets("draws its link in the brand's primary color", (tester) async {
      await _pumpCard(tester, aiTheme: _brand);

      expect(_colorOf(tester, 'Details'), _primary);
    });

    testWidgets("draws its text in the brand's primary text color", (tester) async {
      await _pumpCard(tester, aiTheme: _brand);

      expect(_colorOf(tester, 'Ohrid'), _brand.textPrimaryColor);
    });

    testWidgets("draws its surface in the brand's subtle surface color", (tester) async {
      await _pumpCard(tester, aiTheme: _brand);

      expect(_cardColor(tester), _brand.surfaceSubtleColor);
    });

    testWidgets("draws its divider in the brand's border color", (tester) async {
      await _pumpCard(tester, aiTheme: _brand);

      expect(_dividerColor(tester), _brand.borderColor);
    });
  });

  group('an A2UITheme value', () {
    testWidgets("wins over the AITheme's primary color", (tester) async {
      await _pumpCard(
        tester,
        aiTheme: _brand,
        theme: A2UIThemeData(accent: _override),
      );

      expect(_fillOf(tester, FilledButton), _override);
    });

    testWidgets("wins over the AITheme's surface color", (tester) async {
      await _pumpCard(
        tester,
        aiTheme: _brand,
        theme: A2UIThemeData(surface: _override),
      );

      expect(_cardColor(tester), _override);
    });

    testWidgets('leaves the values it does not set to the AITheme', (tester) async {
      await _pumpCard(
        tester,
        aiTheme: _brand,
        theme: A2UIThemeData(surface: _override),
      );

      expect(_fillOf(tester, FilledButton), _primary);
    });
  });

  group('dark mode', () {
    testWidgets("gives a card the dark brand theme's subtle surface", (tester) async {
      final dark = AITheme.brand(primary: _primary, brightness: Brightness.dark);

      await _pumpCard(tester, aiTheme: dark, brightness: Brightness.dark);

      expect(_cardColor(tester), dark.surfaceSubtleColor);
    });

    testWidgets("gives a card's text the dark brand theme's text color", (tester) async {
      final dark = AITheme.brand(primary: _primary, brightness: Brightness.dark);

      await _pumpCard(tester, aiTheme: dark, brightness: Brightness.dark);

      expect(_colorOf(tester, 'Ohrid'), dark.textPrimaryColor);
    });

    testWidgets('follows a dark Material theme with no AITheme of its own', (tester) async {
      await _pumpCard(tester, brightness: Brightness.dark, withAITheme: false);

      expect(_cardColor(tester), AITheme.dark().surfaceSubtleColor);
    });

    testWidgets("outlines a card's field and fills its unpicked chips apart from the card", (tester) async {
      final dark = AITheme.dark();
      final processor = A2UIProcessor(catalogs: A2UICatalogs());
      addTearDown(processor.dispose);
      processor.apply([
        createSurface([
          {'id': 'root', 'component': 'Card', 'child': 'column'},
          {
            'id': 'column',
            'component': 'Column',
            'children': ['name', 'guests'],
          },
          {'id': 'name', 'component': 'TextField', 'label': 'Name', 'value': 'Ana'},
          {
            'id': 'guests',
            'component': 'ChoicePicker',
            'label': 'Guests',
            'displayStyle': 'chips',
            'options': [
              {'label': '2 guests', 'value': '2'},
              {'label': '6 guests', 'value': '6'},
            ],
            'value': <Object?>[],
          },
        ]),
      ]);
      await tester.pumpWidget(surfaceApp(processor.surface('s')!, aiTheme: dark, brightness: Brightness.dark));

      final field = tester.widget<TextField>(find.byType(TextField)).decoration!;
      final chip = tester.widget<DecoratedBox>(
        find.ancestor(of: find.text('6 guests'), matching: find.byType(DecoratedBox)).first,
      );
      // The dark theme's border is its surface's color: on a card of that color
      // the field and the chips would not show.
      expect(_cardColor(tester), dark.surfaceSubtleColor);
      expect(field.enabledBorder!.borderSide.color, dark.borderColor);
      expect((chip.decoration as ShapeDecoration).color, dark.surfaceColor);
      expect(dark.borderColor, isNot(dark.surfaceSubtleColor));
      expect(dark.surfaceColor, isNot(dark.surfaceSubtleColor));
    });

    testWidgets('changes the colors when the app switches from light to dark', (tester) async {
      await _pumpCard(tester, withAITheme: false);
      final light = _cardColor(tester);

      await _pumpCard(tester, brightness: Brightness.dark, withAITheme: false);
      await tester.pumpAndSettle();

      expect((light, _cardColor(tester)), (AITheme.light().surfaceSubtleColor, AITheme.dark().surfaceSubtleColor));
    });
  });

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

// A card holding a text, a primary button, a link and a divider, in an app of
// [brightness] with [aiTheme], or the SDK's own AITheme, or no AITheme at all
// when [withAITheme] is false.
Future<void> _pumpCard(
  WidgetTester tester, {
  AITheme? aiTheme,
  A2UIThemeData? theme,
  Brightness brightness = Brightness.light,
  bool withAITheme = true,
}) async {
  final processor = A2UIProcessor(catalogs: A2UICatalogs());
  addTearDown(processor.dispose);
  processor.apply([
    createSurface([
      {'id': 'root', 'component': 'Card', 'child': 'column'},
      {
        'id': 'column',
        'component': 'Column',
        'children': ['title', 'book', 'details', 'line'],
      },
      {'id': 'title', 'component': 'Text', 'text': 'Ohrid'},
      {'id': 'book', 'component': 'Button', 'variant': 'primary', 'child': 'bookLabel', 'action': _action},
      {'id': 'bookLabel', 'component': 'Text', 'text': 'Book'},
      {'id': 'details', 'component': 'Button', 'variant': 'borderless', 'child': 'detailsLabel', 'action': _action},
      {'id': 'detailsLabel', 'component': 'Text', 'text': 'Details'},
      {'id': 'line', 'component': 'Divider'},
    ]),
  ]);
  final surface = processor.surface('s')!;
  await tester.pumpWidget(
    withAITheme
        ? surfaceApp(surface, aiTheme: aiTheme, theme: theme, brightness: brightness)
        : MaterialApp(
            theme: ThemeData(brightness: brightness),
            home: Material(
              child: A2UISurfaceView(surface: surface, theme: theme),
            ),
          ),
  );
}

const _action = {
  'event': {'name': 'tap'},
};

Color? _colorOf(WidgetTester tester, String text) {
  final element = tester.element(find.text(text));
  return DefaultTextStyle.of(element).style.merge((element.widget as Text).style).color;
}

// The fill of the button of [type].
Color? _fillOf(WidgetTester tester, Type type) {
  final material = find.descendant(of: find.byType(type), matching: find.byType(Material));
  return tester.widget<Material>(material.first).color;
}

// The color of the card's box, the outermost decorated box with a color.
Color? _cardColor(WidgetTester tester) {
  final boxes = tester.widgetList<DecoratedBox>(find.byType(DecoratedBox));
  return boxes.map((box) => box.decoration).whereType<BoxDecoration>().firstWhere((d) => d.color != null).color;
}

Color? _dividerColor(WidgetTester tester) {
  final line = find.descendant(of: find.byType(A2UISurfaceView), matching: find.byType(ColoredBox));
  return tester.widget<ColoredBox>(line.last).color;
}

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
