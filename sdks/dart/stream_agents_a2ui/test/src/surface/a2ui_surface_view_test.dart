import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_a2ui/src/core/a2ui_adapter.dart';
import 'package:stream_agents_a2ui/src/surface/a2ui_surface_scope.dart';
import 'package:stream_agents_a2ui/src/surface/a2ui_surface_view.dart';
import 'package:stream_agents_a2ui/stream_agents_a2ui.dart';
import 'package:stream_agents_ui/stream_agents_ui.dart';

import '../a2ui_test_app.dart';

void main() {
  testWidgets('a surface shows in an app with no AITheme of its own', (tester) async {
    final processor = A2UIProcessor(catalogs: A2UICatalogs());
    addTearDown(processor.dispose);
    processor.apply([
      createSurface([
        {'id': 'root', 'component': 'Text', 'text': 'Ohrid'},
      ]),
    ]);

    await tester.pumpWidget(MaterialApp(home: A2UISurfaceView(surface: processor.surface('s')!)));

    expect(tester.takeException(), isNull);
    expect(find.text('Ohrid'), findsOneWidget);
  });

  testWidgets("a surface takes the app's colors again when the app switches from light to dark", (tester) async {
    final processor = A2UIProcessor(catalogs: A2UICatalogs());
    addTearDown(processor.dispose);
    processor.apply([
      createSurface([
        {'id': 'root', 'component': 'Text', 'text': 'Ohrid'},
      ]),
    ]);
    Widget app(Brightness brightness) => surfaceApp(processor.surface('s')!, brightness: brightness);
    Color? color() => DefaultTextStyle.of(tester.element(find.text('Ohrid'))).style.color;

    await tester.pumpWidget(app(Brightness.light));
    final light = color();
    await tester.pumpWidget(app(Brightness.dark));
    await tester.pumpAndSettle();

    expect(light, AITheme.light().textPrimaryColor);
    expect(color(), AITheme.dark().textPrimaryColor);
  });

  testWidgets("the test app's light theme is the one a surface under the light AITheme is drawn with", (tester) async {
    await pumpSurface(
      tester,
      components: [
        {'id': 'root', 'component': 'Text', 'text': 'Ohrid'},
      ],
    );

    expect(A2UISurfaceScope.of(tester.element(find.text('Ohrid'))).theme, lightTheme());
  });

  testWidgets('a surface shows nothing before its root arrives', (tester) async {
    await pumpSurface(
      tester,
      components: [
        {'id': 'title', 'component': 'Text', 'text': 'Ohrid'},
      ],
    );

    expect(find.text('Ohrid'), findsNothing);
  });

  testWidgets('a surface shows its root once it arrives', (tester) async {
    final processor = await pumpSurface(tester, components: const []);

    processor.apply([
      updateComponents([
        {'id': 'root', 'component': 'Text', 'text': 'Ohrid'},
      ]),
    ]);
    await tester.pump();

    expect(find.text('Ohrid'), findsOneWidget);
  });

  testWidgets('a component of a type the agent made up shows nothing', (tester) async {
    await pumpSurface(
      tester,
      components: inColumn([
        {'id': 'map', 'component': 'TripMap'},
        {'id': 'title', 'component': 'Text', 'text': 'Ohrid'},
      ]),
    );

    expect(find.byType(AIUIEntrance), findsNWidgets(2));
  });

  testWidgets('a child that has not arrived shows once it arrives', (tester) async {
    final processor = await pumpSurface(
      tester,
      components: [
        {'id': 'root', 'component': 'Card', 'child': 'title'},
      ],
    );

    processor.apply([
      updateComponents([
        {'id': 'title', 'component': 'Text', 'text': 'Ohrid'},
      ]),
    ]);
    await tester.pump();

    expect(find.text('Ohrid'), findsOneWidget);
  });

  testWidgets('every component comes in with an entrance', (tester) async {
    await pumpSurface(
      tester,
      components: inColumn([
        {'id': 'a', 'component': 'Text', 'text': 'a'},
        {'id': 'b', 'component': 'Divider'},
      ]),
    );

    expect(find.byType(AIUIEntrance), findsNWidgets(3));
  });

  testWidgets("a replaced builder's component also comes in with an entrance", (tester) async {
    await pumpSurface(
      tester,
      components: [
        {'id': 'root', 'component': 'Text', 'text': 'Ohrid'},
      ],
      catalog: A2UICatalog.basic.replacing('Text', (context, scope) => const Text('replaced')),
    );

    expect(find.ancestor(of: find.text('replaced'), matching: find.byType(AIUIEntrance)), findsOneWidget);
  });

  testWidgets('without a theme, text takes the primary text color of the AITheme', (tester) async {
    await pumpSurface(
      tester,
      components: [
        {'id': 'root', 'component': 'Text', 'text': 'Ohrid'},
      ],
    );

    expect(_colorOf(tester, 'Ohrid'), AITheme.light().textPrimaryColor);
  });

  testWidgets('without a theme, a dark AITheme gives dark colors', (tester) async {
    await pumpSurface(
      tester,
      components: [
        {'id': 'root', 'component': 'Text', 'text': 'Ohrid'},
      ],
      brightness: Brightness.dark,
    );

    expect(_colorOf(tester, 'Ohrid'), AITheme.dark().textPrimaryColor);
  });

  testWidgets("a given theme's values are used instead of the AITheme's", (tester) async {
    await pumpSurface(
      tester,
      components: [
        {'id': 'root', 'component': 'Text', 'text': 'Ohrid'},
      ],
      theme: A2UIThemeData(text: const Color(0xFF123456)),
    );

    expect(_colorOf(tester, 'Ohrid'), const Color(0xFF123456));
  });

  testWidgets("a given theme's unset values follow a dark AITheme", (tester) async {
    await pumpSurface(
      tester,
      components: [
        {'id': 'root', 'component': 'Text', 'text': 'Ohrid'},
      ],
      theme: A2UIThemeData(cornerRadius: 3),
      brightness: Brightness.dark,
    );

    expect(_colorOf(tester, 'Ohrid'), AITheme.dark().textPrimaryColor);
  });

  testWidgets('an A2UITheme above the surface is used', (tester) async {
    final processor = A2UIProcessor(catalogs: A2UICatalogs());
    addTearDown(processor.dispose);
    processor.apply([
      createSurface([
        {'id': 'root', 'component': 'Text', 'text': 'Ohrid'},
      ]),
    ]);
    await tester.pumpWidget(
      A2UITheme(
        data: A2UIThemeData(text: const Color(0xFF654321)),
        child: surfaceApp(processor.surface('s')!),
      ),
    );

    expect(_colorOf(tester, 'Ohrid'), const Color(0xFF654321));
  });

  testWidgets('a surface whose tree is released shows nothing', (tester) async {
    final processor = await pumpSurface(
      tester,
      components: [
        {'id': 'root', 'component': 'Text', 'text': 'Ohrid'},
      ],
    );

    processor.apply([
      updateComponents([
        {'id': 'root', 'component': 'Column', 'children': List.filled(5000, 'leaf')},
        {'id': 'leaf', 'component': 'Text', 'text': 'x'},
      ]),
    ]);
    await tester.pump();

    expect(find.byType(Text), findsNothing);
  });

  testWidgets('a deleted surface shows nothing', (tester) async {
    final processor = await pumpSurface(
      tester,
      components: [
        {'id': 'root', 'component': 'Text', 'text': 'Ohrid'},
      ],
    );

    processor.apply([_deleteSurface]);
    await tester.pump();

    expect(find.text('Ohrid'), findsNothing);
  });

  for (final (name, color, value) in [
    ('primary', (ColorScheme colors) => colors.primary, _overrides.accent),
    ('color on primary', (ColorScheme colors) => colors.onPrimary, _overrides.onAccent),
    ('surface', (ColorScheme colors) => colors.surface, _overrides.surface),
    ('color on the surface', (ColorScheme colors) => colors.onSurface, _overrides.text),
    ('quieter color on the surface', (ColorScheme colors) => colors.onSurfaceVariant, _overrides.secondaryText),
    ('outline', (ColorScheme colors) => colors.outline, _overrides.border),
    ('error color', (ColorScheme colors) => colors.error, _overrides.error),
  ]) {
    testWidgets("the Material $name in a surface is the A2UI theme's", (tester) async {
      await pumpSurface(tester, components: _text, theme: _overrides);

      expect(color(Theme.of(tester.element(find.text('Ohrid'))).colorScheme), value);
    });
  }

  testWidgets("a surface in a Material 2 app draws under Material 3 and keeps the app's theme extensions", (
    tester,
  ) async {
    final processor = A2UIProcessor(catalogs: A2UICatalogs());
    addTearDown(processor.dispose);
    processor.apply([createSurface(_text)]);
    await tester.pumpWidget(
      MaterialApp(
        // ignore: deprecated_member_use
        theme: ThemeData(useMaterial3: false, extensions: [AITheme.light(), const _AppExtension()]),
        home: Material(child: A2UISurfaceView(surface: processor.surface('s')!)),
      ),
    );

    final inside = Theme.of(tester.element(find.text('Ohrid')));
    expect(inside.useMaterial3, isTrue);
    expect(inside.extension<_AppExtension>(), isNotNull);
  });

  testWidgets("fields in a surface have the A2UI theme's control corners", (tester) async {
    await pumpSurface(
      tester,
      components: [
        {'id': 'root', 'component': 'TextField', 'label': 'Name', 'value': ''},
      ],
      theme: A2UIThemeData(controlCornerRadius: 3, cornerRadius: 17),
    );

    final decoration = tester.widget<TextField>(find.byType(TextField)).decoration!;
    for (final border in [decoration.enabledBorder, decoration.focusedBorder, decoration.errorBorder]) {
      expect((border! as OutlineInputBorder).borderRadius, BorderRadius.circular(3));
    }
  });

  testWidgets("sheets in a surface have the A2UI theme's corners at their top", (tester) async {
    await pumpSurface(
      tester,
      components: [
        {'id': 'root', 'component': 'Modal', 'trigger': 'trigger', 'content': 'content'},
        {'id': 'trigger', 'component': 'Text', 'text': 'Details'},
        {'id': 'content', 'component': 'Text', 'text': 'Open daily.'},
      ],
      theme: A2UIThemeData(controlCornerRadius: 3, cornerRadius: 17),
    );

    await tester.tap(find.text('Details'));
    await tester.pumpAndSettle();

    final shape = tester.widget<BottomSheet>(find.byType(BottomSheet)).shape! as RoundedRectangleBorder;
    expect(shape.borderRadius, const BorderRadius.vertical(top: Radius.circular(17)));
  });
}

const _text = [
  {'id': 'root', 'component': 'Text', 'text': 'Ohrid'},
];

// A theme whose every color differs from the SDK's light AITheme's.
final _overrides = A2UIThemeData(
  accent: const Color(0xFF000001),
  onAccent: const Color(0xFF000002),
  text: const Color(0xFF000003),
  secondaryText: const Color(0xFF000004),
  surface: const Color(0xFF000005),
  border: const Color(0xFF000006),
  error: const Color(0xFF000007),
);

// A theme extension of the app's own.
class _AppExtension extends ThemeExtension<_AppExtension> {
  const _AppExtension();

  @override
  _AppExtension copyWith() => this;

  @override
  _AppExtension lerp(_AppExtension? other, double t) => this;
}

const _deleteSurface = '{"version": "1.0", "deleteSurface": {"surfaceId": "s"}}';

Color? _colorOf(WidgetTester tester, String text) {
  final element = tester.element(find.text(text));
  final widget = element.widget as Text;
  return DefaultTextStyle.of(element).style.merge(widget.style).color;
}
