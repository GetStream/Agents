import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_openui/src/core/openui_node.dart';
import 'package:stream_agents_openui/src/library/controls/controls.dart';
import 'package:stream_agents_openui/src/library/openui_library.dart';
import 'package:stream_agents_openui/src/library/openui_theme.dart';
import 'package:stream_agents_openui/src/view/openui_view.dart';
import 'package:stream_agents_ui/stream_agents_ui.dart';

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
    expect(inside.color, resolvedTheme().text);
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
      final spinner = find.byType(OpenUISpinner);
      expect(spinner, findsOneWidget);
      expect(tester.getSize(spinner), const Size(16, 16));
      final view = tester.getRect(find.byType(OpenUIView));
      final spacing = resolvedTheme().sSpacing;
      expect(tester.getTopRight(spinner), view.topRight + Offset(-spacing, spacing));

      tools.calls.single.answer.complete(const OpenUINumber(1));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 300));
      expect(runtime.isQueryLoading.value, isFalse);
      expect(tester.widget<AnimatedOpacity>(find.byType(AnimatedOpacity)).opacity, 1);
      expect(find.byType(OpenUISpinner), findsNothing);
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

      final spacing = resolvedTheme().sSpacing;
      expect(
        tester.getTopLeft(find.byType(OpenUISpinner)),
        tester.getTopLeft(find.byType(OpenUIView)) + Offset(spacing, spacing),
      );
    });
  });

  testWidgets('a change of the app theme reaches the components inside', (tester) async {
    final runtime = testRuntime();
    addTearDown(runtime.dispose);
    await pumpOpenUI(tester, runtime, program: '$_card\nq = Query("list", {}, null)');
    expect(_spinnerColor(tester), AITheme.light().primaryColor);

    await pumpOpenUI(tester, runtime, appTheme: darkAppTheme);
    // The app animates to its new theme.
    await tester.pump(const Duration(seconds: 1));
    expect(_spinnerColor(tester), AITheme.dark().primaryColor);
  });

  testWidgets('the view theme restyles the components inside', (tester) async {
    final runtime = testRuntime();
    addTearDown(runtime.dispose);
    const teal = Color(0xFF008080);
    await pumpOpenUI(
      tester,
      runtime,
      theme: OpenUIThemeData(accent: teal),
      program: '$_card\nq = Query("list", {}, null)',
    );

    expect(_spinnerColor(tester), teal);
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

// The color the loading spinner is drawn in.
Color? _spinnerColor(WidgetTester tester) =>
    tester.widget<CircularProgressIndicator>(find.byType(CircularProgressIndicator)).color;
