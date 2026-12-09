import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_openui/src/chart/chart_view.dart';
import 'package:stream_agents_openui/stream_agents_openui.dart';
import 'package:stream_agents_ui/stream_agents_ui.dart';

import 'openui_test_app.dart';

// Chat AI's example app's gallery shows these programs (test/fixtures/README.md), so each must read without a
// problem and draw.
void main() {
  final files = Directory('test/fixtures/gallery').listSync().whereType<File>().toList()
    ..sort((a, b) => a.path.compareTo(b.path));

  test('the gallery has examples, one with every chart type', () {
    expect(files, isNotEmpty);
    final charts = File('test/fixtures/gallery/06_charts.oui').readAsStringSync();
    for (final type in [
      'BarChart',
      'HorizontalBarChart',
      'LineChart',
      'AreaChart',
      'PieChart',
      'SingleStackedBarChart',
      'RadarChart',
      'RadialChart',
      'ScatterChart',
    ]) {
      expect(charts, contains('$type('));
    }
    expect(charts, contains('"semiCircular"'));
  });

  for (final file in files) {
    testWidgets('${file.uri.pathSegments.last} reads without a problem and draws', (tester) async {
      final errors = <OpenUIError>[];
      final host = AIUIHost(
        renderers: [OpenUIRenderer(onError: (error, _) => errors.add(error))],
        send: (_) async {},
      );
      addTearDown(host.dispose);
      final document = AIUIDocument(format: AIUIFormat.openUI, content: file.readAsStringSync());

      // The test font is wider than any real one, so a label that fits on a
      // device can overflow here; anything else reported is a problem.
      final problems = <FlutterErrorDetails>[];
      final previous = FlutterError.onError;
      FlutterError.onError = (details) {
        if (!details.exceptionAsString().contains('overflowed')) problems.add(details);
      };
      try {
        await tester.pumpWidget(testApp(AIUIView(host: host, document: document, messageId: 'r1')));
        await tester.pump(const Duration(seconds: 1));
      } finally {
        FlutterError.onError = previous;
      }

      expect(problems, isEmpty);
      expect(errors, isEmpty);
      expect(find.byType(AIUIView), findsOneWidget);
      if (file.path.endsWith('06_charts.oui')) expect(find.byType(ChartView), findsNWidgets(10));
    });
  }
}
