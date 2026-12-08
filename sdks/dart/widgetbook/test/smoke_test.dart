// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_voice/stream_agents_voice.dart';
import 'package:stream_agents_widgetbook/main.dart';
import 'package:widgetbook/widgetbook.dart';

List<WidgetbookUseCase> _collectUseCases(List<WidgetbookNode> nodes) {
  final result = <WidgetbookUseCase>[];
  void walk(WidgetbookNode node) {
    if (node is WidgetbookUseCase) {
      result.add(node);
      return;
    }
    for (final child in node.children ?? const <WidgetbookNode>[]) {
      walk(child);
    }
  }

  for (final node in nodes) {
    walk(node);
  }
  return result;
}

void main() {
  testWidgets('StreamAgentsWidgetbookApp boots cleanly', (tester) async {
    tester.view.physicalSize = const Size(1440, 900);
    tester.view.devicePixelRatio = 1.0;
    addTearDown(tester.view.reset);

    await tester.pumpWidget(const StreamAgentsWidgetbookApp());
    await tester.pump();

    expect(find.byType(Widgetbook), findsOneWidget);
    expect(tester.takeException(), isNull);
  });

  final directories = buildWidgetbookDirectories();
  final useCases = _collectUseCases(directories);

  test('catalog exposes every planned use case', () {
    expect(useCases.length, greaterThanOrEqualTo(35));
  });

  for (final themeEntry in <({String name, ThemeData data})>[
    (name: 'Stream Light', data: StreamAgentsThemeData.light().toVoiceThemeData()),
    (name: 'Stream Dark', data: StreamAgentsThemeData.dark().toVoiceThemeData()),
  ]) {
    testWidgets('all ${useCases.length} use cases render cleanly in ${themeEntry.name}', (
      tester,
    ) async {
      tester.view.physicalSize = const Size(1280, 900);
      tester.view.devicePixelRatio = 1.0;
      addTearDown(tester.view.reset);

      for (final useCase in useCases) {
        final route = '/?path=${Uri.encodeQueryComponent(useCase.path)}&preview=true';
        await tester.pumpWidget(
          Widgetbook.material(
            key: ValueKey('${themeEntry.name}:${useCase.path}'),
            initialRoute: route,
            directories: buildWidgetbookDirectories(),
            addons: [
              MaterialThemeAddon(
                themes: [WidgetbookTheme(name: themeEntry.name, data: themeEntry.data)],
              ),
            ],
          ),
        );
        await tester.pump();
        await tester.pump(const Duration(milliseconds: 50));

        expect(
          tester.takeException(),
          isNull,
          reason: 'Use case "${useCase.path}" threw in ${themeEntry.name}',
        );
      }

      // Unmount final tree cleanly so tickers/controllers dispose before test teardown.
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump();
    });
  }
}
