import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_openui/src/library/openui_resolved_theme.dart';
import 'package:stream_agents_openui/src/library/openui_theme.dart';
import 'package:stream_agents_openui/src/view/openui_view_scope.dart';
import 'package:stream_agents_ui/stream_agents_ui.dart' show AIMarkdownBody;

import '../../openui_test_app.dart';

void main() {
  for (final (name, appTheme) in [('light', lightAppTheme), ('dark', darkAppTheme)]) {
    group('drawn with the theme ($name)', () {
      final theme = OpenUIResolvedTheme.fromData(const OpenUIThemeData.empty(), appTheme);

      testWidgets('Card is a bordered surface as wide as its space, with its children in a column', (tester) async {
        final runtime = testRuntime();
        addTearDown(runtime.dispose);
        await pumpOpenUI(
          tester,
          runtime,
          appTheme: appTheme,
          program: 'root = Card([CardHeader("A"), CardHeader("B")])',
        );

        final box = find.byType(DecoratedBox).first;
        final decoration = tester.widget<DecoratedBox>(box).decoration as BoxDecoration;
        expect(decoration.color, theme.surface);
        expect(decoration.borderRadius, BorderRadius.circular(theme.cornerRadius));
        final border = (decoration.border! as Border).top;
        expect(border.width, 0.5);
        expect(border.color, theme.border.withValues(alpha: theme.border.a * 0.6));
        expect(tester.getSize(box).width, 360);
        final padding = theme.lSpacing;
        expect(tester.getTopLeft(find.text('A')), tester.getTopLeft(box) + Offset(padding, padding));
        final gap = tester.getTopLeft(find.text('B')).dy - tester.getBottomLeft(find.text('A')).dy;
        expect(gap, theme.mSpacing);
      });

      testWidgets('CardHeader draws its title and subtitle in their styles', (tester) async {
        final runtime = testRuntime();
        addTearDown(runtime.dispose);
        await pumpOpenUI(tester, runtime, appTheme: appTheme, program: 'root = Card([CardHeader("Title", "Sub")])');

        final title = _styleOf(tester, 'Title');
        expect(title.color, theme.text);
        expect(title.fontSize, theme.title.fontSize);
        expect(title.fontWeight, theme.title.fontWeight);
        final subtitle = _styleOf(tester, 'Sub');
        expect(subtitle.color, theme.secondaryText);
        expect(subtitle.fontSize, theme.bodySmall.fontSize);
        final gap = tester.getTopLeft(find.text('Sub')).dy - tester.getBottomLeft(find.text('Title')).dy;
        expect(gap, theme.xsSpacing);
      });

      testWidgets('TextContent draws its Markdown in body text of the primary color', (tester) async {
        final runtime = testRuntime();
        addTearDown(runtime.dispose);
        await pumpOpenUI(tester, runtime, appTheme: appTheme, program: 'root = Card([TextContent("Hello")])');

        final style = _styleOf(tester, 'Hello');
        expect(style.color, theme.text);
        expect(style.fontSize, theme.body.fontSize);
        expect(style.fontWeight, theme.body.fontWeight);
      });
    });
  }

  testWidgets('a theme given to the view restyles the components', (tester) async {
    const teal = Color(0xFF008080);
    final theme = OpenUIThemeData(
      surface: teal,
      text: teal,
      body: const TextStyle(fontSize: 23),
    );
    final runtime = testRuntime();
    addTearDown(runtime.dispose);
    await pumpOpenUI(tester, runtime, theme: theme, program: 'root = Card([CardHeader("T"), TextContent("Hi")])');

    expect((tester.widget<DecoratedBox>(find.byType(DecoratedBox).first).decoration as BoxDecoration).color, teal);
    expect(_styleOf(tester, 'T').color, teal);
    expect(_styleOf(tester, 'Hi').color, teal);
    expect(_styleOf(tester, 'Hi').fontSize, 23);
  });

  group('CardHeader', () {
    testWidgets('leaves out an empty title or subtitle, and draws nothing with neither', (tester) async {
      final runtime = testRuntime();
      addTearDown(runtime.dispose);
      await pumpOpenUI(tester, runtime, program: 'root = Card([CardHeader("", "Only")])');

      expect(find.byType(AIMarkdownBody), findsOneWidget);
      runtime.update('root = Card([CardHeader("", "")])', isStreaming: false);
      await tester.pump();
      expect(find.byType(AIMarkdownBody), findsNothing);
      expect(find.byType(MergeSemantics), findsNothing);
    });
  });

  group('TextContent', () {
    for (final (size, style, weight) in <(String, TextStyle Function(OpenUIResolvedTheme), FontWeight?)>[
      ('small', (t) => t.bodySmall, null),
      ('large', (t) => t.bodyLarge, null),
      ('small-heavy', (t) => t.bodySmall, FontWeight.w600),
      ('large-heavy', (t) => t.title, FontWeight.w700),
      ('default', (t) => t.body, null),
    ]) {
      testWidgets('the size $size draws in its style', (tester) async {
        final runtime = testRuntime();
        addTearDown(runtime.dispose);
        await pumpOpenUI(tester, runtime, program: 'root = Card([TextContent("Hi", "$size")])');
        final expected = style(_themeOf(tester));

        expect(_styleOf(tester, 'Hi').fontSize, expected.fontSize);
        expect(_styleOf(tester, 'Hi').fontWeight, weight ?? expected.fontWeight);
      });
    }

    testWidgets('draws Markdown', (tester) async {
      final runtime = testRuntime();
      addTearDown(runtime.dispose);
      await pumpOpenUI(tester, runtime, program: 'root = Card([TextContent("a **bold** b")])');

      expect(find.byType(AIMarkdownBody), findsOneWidget);
      expect(_styleOf(tester, 'bold').fontWeight, FontWeight.bold);
    });

    for (final (href, opens) in [
      ('https://getstream.io', true),
      ('http://getstream.io', true),
      ('mailto:hi@getstream.io', true),
      ('tel:+1555', false),
      ('whatsapp://send?text=hi', false),
      ('javascript:alert(1)', false),
      ('intent://scan#Intent;scheme=zxing;end', false),
      ('file:///etc/hosts', false),
      ('HTTPS://getstream.io', true),
      ('getstream.io', false),
      ('/docs', false),
      ('1http://getstream.io', false),
      ('-x://getstream.io', false),
    ]) {
      testWidgets('a link to $href ${opens ? 'goes to the function that opens links' : 'does not open'}', (
        tester,
      ) async {
        final opened = <Uri>[];
        final runtime = testRuntime();
        addTearDown(runtime.dispose);
        await pumpOpenUI(tester, runtime, onOpenLink: opened.add, program: 'root = Card([TextContent("[go]($href)")])');

        await tester.tapOnText(find.textRange.ofSubstring('go'));
        expect(opened, opens ? [Uri.parse(href)] : isEmpty);
      });
    }

    testWidgets('a link takes the accent of a theme that changes it, and the resolved accent otherwise', (
      tester,
    ) async {
      final runtime = testRuntime();
      addTearDown(runtime.dispose);
      const program = 'root = Card([TextContent("[go](https://getstream.io)")])';
      await pumpOpenUI(tester, runtime, program: program);
      expect(_styleOf(tester, 'go').color, _themeOf(tester).accent);

      const red = Color(0xFFFF0000);
      await pumpOpenUI(
        tester,
        runtime,
        theme: OpenUIThemeData(accent: red),
      );
      expect(_styleOf(tester, 'go').color, red);
    });

    testWidgets('a link does nothing when the view has no way to open links', (tester) async {
      final runtime = testRuntime();
      addTearDown(runtime.dispose);
      await pumpOpenUI(tester, runtime, program: 'root = Card([TextContent("[go](https://getstream.io)")])');

      await tester.tapOnText(find.textRange.ofSubstring('go'));
      expect(tester.takeException(), isNull);
    });
  });
}

// The theme the pumped view draws with.
OpenUIResolvedTheme _themeOf(WidgetTester tester) =>
    tester.widget<OpenUIViewScope>(find.byType(OpenUIViewScope).first).theme;

// The style the text [text] is drawn with, inside rich text.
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
