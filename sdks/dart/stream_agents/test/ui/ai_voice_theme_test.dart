// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents/src/ui/ui.dart';

void main() {
  group('AIVoiceTheme', () {
    testWidgets('resolves defaults/overrides via maybeOf/of and interpolates cleanly via lerp', (
      tester,
    ) async {
      late AIVoiceTheme resolved;
      AIVoiceTheme? maybe;

      await tester.pumpWidget(
        MaterialApp(
          home: Builder(
            builder: (context) {
              maybe = AIVoiceTheme.maybeOf(context);
              resolved = AIVoiceTheme.of(context);
              return const SizedBox.shrink();
            },
          ),
        ),
      );

      expect(maybe, isNull);
      expect(resolved.agentColors, AIVoiceTheme.defaultAgentColors);
      expect(resolved.userColors, AIVoiceTheme.defaultUserColors);
      expect(resolved.controlSpacing, 24);

      const override = AIVoiceTheme(agentColors: [Color(0xFF112233)], controlSpacing: 12);
      await tester.pumpWidget(
        MaterialApp(
          theme: ThemeData(extensions: const [override]),
          home: Builder(
            builder: (context) {
              maybe = AIVoiceTheme.maybeOf(context);
              resolved = AIVoiceTheme.of(context);
              return const SizedBox.shrink();
            },
          ),
        ),
      );
      await tester.pumpAndSettle();

      expect(maybe, override);
      expect(resolved.agentColors, const [Color(0xFF112233)]);
      expect(resolved.controlSpacing, 12);
      expect(resolved.userColors, AIVoiceTheme.defaultUserColors);
      expect(resolved.captionBackgroundColor, isNotNull);

      const a = AIVoiceTheme(
        agentColors: [Color(0xFF000000)],
        contentPadding: EdgeInsets.all(8),
        controlSpacing: 10,
      );
      const b = AIVoiceTheme(
        agentColors: [Color(0xFFFFFFFF)],
        contentPadding: EdgeInsets.all(24),
        controlSpacing: 30,
      );

      final mid = a.lerp(b, 0.5);
      expect(mid.controlSpacing, 20);
      expect(mid.contentPadding, const EdgeInsets.all(16));
      expect(
        mid.agentColors?.single,
        Color.lerp(const Color(0xFF000000), const Color(0xFFFFFFFF), 0.5),
      );
      expect(a.lerp(null, 0.5), same(a));
      expect(
        a.lerp(const AIVoiceTheme(agentColors: [Colors.red, Colors.blue]), 0.4).agentColors,
        a.agentColors,
      );
    });
  });
}
