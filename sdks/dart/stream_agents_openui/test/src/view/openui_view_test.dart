import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_openui/src/core/openui_node.dart';
import 'package:stream_agents_openui/src/library/openui_library.dart';
import 'package:stream_agents_openui/src/library/openui_resolved_theme.dart';
import 'package:stream_agents_openui/src/library/openui_theme.dart';
import 'package:stream_agents_openui/src/view/openui_view.dart';
import 'package:stream_agents_ui/stream_agents_ui.dart';
import 'package:stream_core_flutter/core.dart';

import '../core/runtime/fake_tools.dart';
import '../openui_test_app.dart';

// The chat library as a view draws it with the chart builders taken away, so
// their types have none; its runtime still reads them.
final _withoutCharts = OpenUILibrary.chat.removing(['BarChart', 'RadarChart']);

const _card = 'root = Card([CardHeader("Title", "Sub"), TextContent("Body")])';

void main() {
  testWidgets('draws nothing while the program has no root', (tester) async {
    final runtime = testRuntime();
    addTearDown(runtime.dispose);
    await pumpOpenUI(tester, runtime, program: 'root = Ca', isStreaming: true);

    expect(runtime.root.value, isNull);
    expect(find.byType(AIUIEntrance), findsNothing);
    expect(tester.getSize(find.byType(OpenUIView)).height, 0);
  });

  testWidgets('draws the program and follows it as the reply streams', (tester) async {
    final runtime = testRuntime();
    addTearDown(runtime.dispose);
    await pumpOpenUI(tester, runtime, program: 'root = Card([CardHeader("Title")])', isStreaming: true);

    expect(find.text('Title'), findsOneWidget);
    runtime.update(_card, isStreaming: false);
    await tester.pump();
    expect(find.text('Sub'), findsOneWidget);
    expect(find.text('Body', findRichText: true), findsOneWidget);
  });

  testWidgets('each component comes in with its own entrance, and a type without a builder draws nothing', (
    tester,
  ) async {
    final runtime = testRuntime();
    addTearDown(runtime.dispose);
    await pumpOpenUI(
      tester,
      runtime,
      program: 'root = Card([CardHeader("Title"), BarChart([], []), TextContent("Body")])',
      library: _withoutCharts,
    );

    // The card, its header and its text; the chart has no builder.
    expect(find.byType(AIUIEntrance), findsNWidgets(3));
    expect(find.ancestor(of: find.text('Title'), matching: find.byType(AIUIEntrance)), findsNWidgets(2));
  });

  testWidgets('a component keeps its state when an item before it arrives later', (tester) async {
    final runtime = testRuntime();
    addTearDown(runtime.dispose);
    await pumpOpenUI(tester, runtime, program: 'root = Card([a, b])\nb = TextContent("B")', isStreaming: true);
    final before = tester.element(find.byType(AIMarkdownBody));

    runtime.update('root = Card([a, b])\nb = TextContent("B")\na = TextContent("A")', isStreaming: false);
    await tester.pump();

    final markdown = find.byType(AIMarkdownBody);
    expect(markdown, findsNWidgets(2));
    expect(tester.element(markdown.last), same(before));
    expect(find.descendant(of: markdown.last, matching: find.text('B', findRichText: true)), findsOneWidget);
  });

  testWidgets('the same statement placed twice draws twice', (tester) async {
    final runtime = testRuntime();
    addTearDown(runtime.dispose);
    await pumpOpenUI(tester, runtime, program: 'root = Card([h, h])\nh = CardHeader("Twice")');

    expect(find.text('Twice'), findsNWidgets(2));
  });

  testWidgets("keeps the app's icon theme", (tester) async {
    final runtime = testRuntime();
    addTearDown(runtime.dispose);
    late IconThemeData inside;
    final library = OpenUILibrary.chat.replacing('CardHeader', (context, scope) {
      inside = IconTheme.of(context);
      return const SizedBox();
    });
    runtime.update('root = Card([CardHeader("t")])', isStreaming: false);
    await tester.pumpWidget(
      testApp(
        IconTheme(
          data: const IconThemeData(size: 40),
          child: OpenUIView(runtime: runtime, library: library),
        ),
      ),
    );

    expect(inside.size, 40);
    expect(inside.color, OpenUIResolvedTheme.fromData(const OpenUIThemeData.empty(), StreamTheme.light()).text);
  });

  group('a component type without a builder', () {
    testWidgets('is reported once per runtime in debug builds', (tester) async {
      final logs = <String>[];
      final original = debugPrint;
      debugPrint = (message, {wrapWidth}) => logs.add(message ?? '');
      try {
        final runtime = testRuntime();
        addTearDown(runtime.dispose);
        await pumpOpenUI(
          tester,
          runtime,
          program: 'root = Card([BarChart([], []), BarChart([], []), RadarChart([], [])])',
          library: _withoutCharts,
        );
        runtime.update('root = Card([BarChart([], []), RadarChart([], []), TextContent("x")])', isStreaming: false);
        await tester.pump();

        expect(logs.where((log) => log.contains("'BarChart'")), hasLength(1));
        expect(logs.where((log) => log.contains("'RadarChart'")), hasLength(1));
        expect(logs, hasLength(2));

        final other = testRuntime();
        addTearDown(other.dispose);
        await pumpOpenUI(tester, other, program: 'root = Card([BarChart([], [])])', library: _withoutCharts);
        expect(logs.where((log) => log.contains("'BarChart'")), hasLength(2));
      } finally {
        // Restored before the test ends, where Flutter checks it.
        debugPrint = original;
      }
    });
  });

  group('while a query is loading', () {
    const program = '$_card\nq = Query("list", {}, null)';

    testWidgets('dims the view and shows a 16 px spinner at its top end, until it loads', (tester) async {
      final tools = FakeTools();
      final runtime = testRuntime(tools: tools);
      addTearDown(runtime.dispose);
      await pumpOpenUI(tester, runtime, program: program);
      await tester.pump(const Duration(milliseconds: 300));

      expect(runtime.isQueryLoading.value, isTrue);
      expect(tester.widget<AnimatedOpacity>(find.byType(AnimatedOpacity)).opacity, 0.7);
      final spinner = find.byType(StreamLoadingSpinner);
      expect(spinner, findsOneWidget);
      expect(tester.getSize(spinner), const Size(16, 16));
      final view = tester.getRect(find.byType(OpenUIView));
      final spacing = OpenUIResolvedTheme.fromData(const OpenUIThemeData.empty(), StreamTheme.light()).sSpacing;
      expect(tester.getTopRight(spinner), view.topRight + Offset(-spacing, spacing));

      tools.calls.single.answer.complete(const OpenUINumber(1));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 300));
      expect(runtime.isQueryLoading.value, isFalse);
      expect(tester.widget<AnimatedOpacity>(find.byType(AnimatedOpacity)).opacity, 1);
      expect(find.byType(StreamLoadingSpinner), findsNothing);
    });

    testWidgets('puts the spinner at the top left in a right-to-left layout', (tester) async {
      final runtime = testRuntime();
      addTearDown(runtime.dispose);
      runtime.update(program, isStreaming: false);
      await tester.pumpWidget(
        testApp(
          Directionality(
            textDirection: TextDirection.rtl,
            child: OpenUIView(runtime: runtime, library: OpenUILibrary.chat),
          ),
        ),
      );

      final spacing = OpenUIResolvedTheme.fromData(const OpenUIThemeData.empty(), StreamTheme.light()).sSpacing;
      expect(
        tester.getTopLeft(find.byType(StreamLoadingSpinner)),
        tester.getTopLeft(find.byType(OpenUIView)) + Offset(spacing, spacing),
      );
    });
  });

  testWidgets('a change of the Stream theme reaches the design system components inside', (tester) async {
    final runtime = testRuntime();
    addTearDown(runtime.dispose);
    await pumpOpenUI(tester, runtime, program: '$_card\nq = Query("list", {}, null)');
    final light = StreamTheme.light().colorScheme.accentPrimary;
    expect(_spinnerTheme(tester).colorScheme.accentPrimary, light);

    await pumpOpenUI(tester, runtime, stream: StreamTheme.dark());
    // The app animates to its new theme.
    await tester.pump(const Duration(seconds: 1));
    expect(_spinnerTheme(tester).colorScheme.accentPrimary, StreamTheme.dark().colorScheme.accentPrimary);
  });

  testWidgets("the colors an app's AITheme sets reach the design system components inside", (tester) async {
    final runtime = testRuntime();
    addTearDown(runtime.dispose);
    const brand = Color(0xFF8E24AA);
    await pumpOpenUI(
      tester,
      runtime,
      aiTheme: const AITheme(primaryColor: brand),
      program: '$_card\nq = Query("list", {}, null)',
    );

    final colors = _spinnerTheme(tester).colorScheme;
    expect(colors.accentPrimary, brand);
    // What the AITheme leaves unset stays the Stream theme's.
    expect(colors.accentError, StreamTheme.light().colorScheme.accentError);
  });

  testWidgets("an AITheme's brand and dark mode reach the design system components, over an app's own Stream theme", (
    tester,
  ) async {
    final runtime = testRuntime();
    addTearDown(runtime.dispose);
    const brand = Color(0xFF8E24AA);
    const red = Color(0xFFFF0000);
    await pumpOpenUI(
      tester,
      runtime,
      // The app's own dark Stream theme, whose accent and card are red.
      stream: StreamTheme(
        colorScheme: StreamColorScheme.dark(accentPrimary: red, backgroundSurfaceCard: red),
      ),
      aiTheme: const AITheme(primaryColor: brand),
      program: '$_card\nq = Query("list", {}, null)',
    );

    final colors = _spinnerTheme(tester).colorScheme;
    expect(colors.accentPrimary, brand);
    expect(colors.borderActive, brand, reason: "a focused field's outline");
    expect(colors.textLink, brand);
    expect(colors.backgroundSurfaceCard, StreamTheme(brightness: Brightness.dark).colorScheme.backgroundSurfaceCard);
  });

  testWidgets("the view theme's colors win over the AITheme's", (tester) async {
    final runtime = testRuntime();
    addTearDown(runtime.dispose);
    const teal = Color(0xFF008080);
    await pumpOpenUI(
      tester,
      runtime,
      theme: OpenUIThemeData(accent: teal),
      aiTheme: const AITheme(primaryColor: Color(0xFF8E24AA)),
      program: '$_card\nq = Query("list", {}, null)',
    );

    expect(_spinnerTheme(tester).colorScheme.accentPrimary, teal);
    expect(_spinnerTheme(tester).colorScheme.borderActive, teal, reason: "a focused field's outline");
  });

  testWidgets('the view theme restyles the design system components inside', (tester) async {
    final runtime = testRuntime();
    addTearDown(runtime.dispose);
    const teal = Color(0xFF008080);
    final theme = OpenUIThemeData(
      accent: teal,
      border: teal,
      mSpacing: 99,
      pillCornerRadius: 7,
      body: const TextStyle(fontSize: 31),
    );
    await pumpOpenUI(tester, runtime, theme: theme, program: '$_card\nq = Query("list", {}, null)');

    final stream = _spinnerTheme(tester);
    expect(stream.colorScheme.accentPrimary, teal);
    expect(stream.colorScheme.borderDefault, teal);
    expect(stream.spacing.sm, 99);
    expect(stream.radius.max, const Radius.circular(7));
    expect(stream.textTheme.bodyDefault.fontSize, 31);
  });

  testWidgets('a partial text style replaces the design system style as a whole, as it does in OpenUI components', (
    tester,
  ) async {
    final runtime = testRuntime();
    addTearDown(runtime.dispose);
    const style = TextStyle(fontSize: 31);
    final theme = OpenUIThemeData(
      title: style,
      heading: style,
      body: style,
      bodySmall: style,
      caption: style,
    );
    await pumpOpenUI(tester, runtime, theme: theme, program: '$_card\nq = Query("list", {}, null)');

    // The theme the view gives, before StreamTheme.of adds the app's font.
    final text = Theme.of(tester.element(find.byType(StreamLoadingSpinner))).extension<StreamTheme>()!.textTheme;
    final light = StreamTheme.light().textTheme;
    // The design system's own text colors stay.
    expect(text.headingMd, style.copyWith(color: light.headingMd.color));
    expect(text.headingSm, style.copyWith(color: light.headingSm.color));
    expect(text.bodyDefault, style.copyWith(color: light.bodyDefault.color));
    expect(text.captionDefault, style.copyWith(color: light.captionDefault.color));
    expect(text.metadataDefault, style.copyWith(color: light.metadataDefault.color));
    expect(
      text.bodyEmphasis,
      style.copyWith(fontWeight: light.bodyEmphasis.fontWeight, color: light.bodyEmphasis.color),
    );
  });

  testWidgets("without a theme, the design system components inside get the design system's defaults", (
    tester,
  ) async {
    final runtime = testRuntime();
    addTearDown(runtime.dispose);
    await pumpOpenUI(tester, runtime, program: '$_card\nq = Query("list", {}, null)');

    final inside = Theme.of(tester.element(find.byType(StreamLoadingSpinner))).extension<StreamTheme>()!;
    final outside = StreamTheme(brightness: Brightness.light);
    for (final color in [
      (StreamColorScheme c) => c.accentPrimary,
      (StreamColorScheme c) => c.textPrimary,
      (StreamColorScheme c) => c.textSecondary,
      (StreamColorScheme c) => c.backgroundSurfaceCard,
      (StreamColorScheme c) => c.backgroundSurface,
      (StreamColorScheme c) => c.borderDefault,
      (StreamColorScheme c) => c.accentError,
    ]) {
      expect(color(inside.colorScheme), color(outside.colorScheme));
    }
    expect(inside.spacing, outside.spacing);
    expect(inside.radius, outside.radius);
    expect(inside.textTheme.bodyDefault, outside.textTheme.bodyDefault);
    expect(inside.textTheme.headingMd, outside.textTheme.headingMd);
    expect(inside.textTheme.captionDefault, outside.textTheme.captionDefault);
  });

  testWidgets("the app's design system component builders apply inside", (tester) async {
    final runtime = testRuntime();
    addTearDown(runtime.dispose);
    await pumpOpenUI(
      tester,
      runtime,
      program: '$_card\nq = Query("list", {}, null)',
      builders: StreamComponentBuilders(loadingSpinner: (context, props) => const Text('app spinner')),
    );

    expect(find.text('app spinner'), findsOneWidget);
  });

  testWidgets('stops listening to the runtime once it is gone', (tester) async {
    final runtime = testRuntime();
    addTearDown(runtime.dispose);
    await pumpOpenUI(tester, runtime, program: _card);
    await tester.pumpWidget(const SizedBox());

    // A listener left behind would rebuild a widget that is gone and throw.
    runtime.update('root = Card([CardHeader("Other")])', isStreaming: false);
    await tester.pump();
    expect(tester.takeException(), isNull);
    // ignore: invalid_use_of_protected_member, the test checks what the view leaves behind.
    expect((runtime.root as ChangeNotifier).hasListeners, isFalse);
  });

  testWidgets('each component is its own node for assistive technologies', (tester) async {
    final handle = tester.ensureSemantics();
    final runtime = testRuntime();
    addTearDown(runtime.dispose);
    await pumpOpenUI(tester, runtime, program: _card);

    final header = tester.getSemantics(find.byType(MergeSemantics));
    expect(header.label, 'Title\nSub');
    expect(header.flagsCollection.isHeader, isTrue);
    final body = tester.getSemantics(find.text('Body', findRichText: true));
    expect(body.label, contains('Body'));
    expect(body, isNot(header));
    handle.dispose();
  });
}

// The design system's theme the loading spinner is drawn with.
StreamTheme _spinnerTheme(WidgetTester tester) => StreamTheme.of(tester.element(find.byType(StreamLoadingSpinner)));
