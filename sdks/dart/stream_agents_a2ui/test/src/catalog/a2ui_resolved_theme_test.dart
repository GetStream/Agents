import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_a2ui/src/catalog/a2ui_resolved_theme.dart';
import 'package:stream_agents_a2ui/stream_agents_a2ui.dart';
import 'package:stream_agents_ui/stream_agents_ui.dart';

// A theme that sets nothing takes each value from the defaults
// (A2UIThemeData.fromAITheme); a value the theme sets wins.
void main() {
  test('a value the theme sets wins over the default', () {
    final theme = A2UIResolvedTheme.fromData(
      A2UIThemeData(accent: const Color(0xFFE65100), cornerRadius: 3),
      _defaults(),
    );

    expect((theme.accent, theme.cornerRadius), (const Color(0xFFE65100), 3.0));
  });

  test('heading styles the theme sets win over the default ones', () {
    const style = TextStyle(fontSize: 40);

    expect(A2UIResolvedTheme.fromData(A2UIThemeData(headings: const [style]), _defaults()).headings, [style]);
  });

  test('heading 1 is the first heading style', () {
    final theme = _resolve();

    expect(theme.heading(1), theme.headings.first);
  });

  test('heading 3 is the third heading style', () {
    final theme = _resolve();

    expect(theme.heading(3), theme.headings[2]);
  });

  test('a level below 1 gives the first heading style', () {
    final theme = _resolve();

    expect(theme.heading(0), theme.headings.first);
  });

  test('a level past the last gives the last heading style', () {
    final theme = _resolve();

    expect(theme.heading(9), theme.headings.last);
  });

  testWidgets('resolve layers the override over the nearest A2UITheme over the AITheme', (tester) async {
    late A2UIResolvedTheme theme;
    await tester.pumpWidget(
      MaterialApp(
        theme: ThemeData(extensions: [AITheme.light()]),
        home: A2UITheme(
          data: A2UIThemeData(accent: const Color(0xFF000001), cornerRadius: 3),
          child: Builder(
            builder: (context) {
              theme = A2UIResolvedTheme.resolve(context, override: A2UIThemeData(cornerRadius: 5));
              return const SizedBox();
            },
          ),
        ),
      ),
    );

    expect(
      (theme.accent, theme.cornerRadius, theme.text),
      (
        const Color(0xFF000001),
        5.0,
        AITheme.light().textPrimaryColor,
      ),
    );
  });

  test('a theme that sets nothing takes every value from the defaults', () {
    final defaults = _defaults();
    final theme = _resolve();

    expect(
      [
        theme.accent,
        theme.onAccent,
        theme.text,
        theme.secondaryText,
        theme.surface,
        theme.subtleSurface,
        theme.border,
        theme.error,
        theme.warning,
        theme.body,
        theme.caption,
        theme.label,
        theme.headings,
        theme.cornerRadius,
        theme.buttonCornerRadius,
        theme.controlCornerRadius,
      ],
      [
        defaults.accent,
        defaults.onAccent,
        defaults.text,
        defaults.secondaryText,
        defaults.surface,
        defaults.subtleSurface,
        defaults.border,
        defaults.error,
        defaults.warning,
        defaults.body,
        defaults.caption,
        defaults.label,
        defaults.headings,
        defaults.cornerRadius,
        defaults.buttonCornerRadius,
        defaults.controlCornerRadius,
      ],
    );
  });

  test("a text style keeps every value of the AITheme's style but its color", () {
    final style = _styleWithEveryValue();
    final defaults = A2UIThemeData.fromAITheme(AITheme(assistantTextStyle: style), ThemeData());

    expect(A2UIResolvedTheme.fromData(const A2UIThemeData.empty(), defaults).body, _sameButColor(style));
  });

  test('the dark AITheme gives a dark surface', () {
    final dark = A2UIResolvedTheme.fromData(
      const A2UIThemeData.empty(),
      A2UIThemeData.fromAITheme(AITheme.dark(), ThemeData(brightness: Brightness.dark)),
    );

    expect(dark.surface, AITheme.dark().surfaceSubtleColor);
    expect(dark.surface, isNot(_resolve().surface));
  });

  test('an AITheme with a custom primary color gives that accent', () {
    final custom = A2UIResolvedTheme.fromData(
      const A2UIThemeData.empty(),
      A2UIThemeData.fromAITheme(AITheme.brand(primary: const Color(0xFFE65100)), ThemeData()),
    );

    expect(custom.accent, const Color(0xFFE65100));
  });
}

A2UIResolvedTheme _resolve() => A2UIResolvedTheme.fromData(const A2UIThemeData.empty(), _defaults());

A2UIThemeData _defaults() =>
    A2UIThemeData.fromAITheme(AITheme.light(), ThemeData.localize(ThemeData(), ThemeData().typography.englishLike));

// A style equal to [style] once given its color: the theme's copy of a style
// keeps all of it but the color.
Matcher _sameButColor(TextStyle style) {
  return isA<TextStyle>().having((it) => it.copyWith(color: style.color), 'the style with its color', style);
}

// A style that sets every value a text style has but a foreground and a
// background paint, which a style with a color can't have.
TextStyle _styleWithEveryValue() {
  return const TextStyle(
    inherit: false,
    color: Color(0xFF101010),
    backgroundColor: Color(0xFF202020),
    fontSize: 15,
    fontWeight: FontWeight.w500,
    fontStyle: FontStyle.italic,
    letterSpacing: 0.5,
    wordSpacing: 2,
    textBaseline: TextBaseline.ideographic,
    height: 1.4,
    leadingDistribution: TextLeadingDistribution.even,
    locale: Locale('mk'),
    shadows: [Shadow(blurRadius: 3)],
    fontFeatures: [FontFeature.tabularFigures()],
    fontVariations: [FontVariation.weight(500)],
    decoration: TextDecoration.underline,
    decorationColor: Color(0xFF303030),
    decorationStyle: TextDecorationStyle.dotted,
    decorationThickness: 2,
    debugLabel: 'every value',
    fontFamily: 'Serif',
    fontFamilyFallback: ['Sans'],
    overflow: TextOverflow.fade,
  );
}
