// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents/src/ui/ui.dart';

void main() {
  group('AgentVoiceTheme', () {
    testWidgets(
      'resolves defaults and overrides via maybeOf/of, supports copyWith, lerp, and equality',
      (tester) async {
        // Fallback resolution without registering extensions.
        late AgentVoiceTheme resolved;
        AgentVoiceTheme? maybe;

        await tester.pumpWidget(
          MaterialApp(
            home: Builder(
              builder: (context) {
                maybe = AgentVoiceTheme.maybeOf(context);
                resolved = AgentVoiceTheme.of(context);
                return const SizedBox.shrink();
              },
            ),
          ),
        );

        expect(maybe, isNull);
        expect(resolved.agentColors, isNotNull);
        expect(resolved.agentColors, isNotEmpty);
        expect(resolved.userColors, AgentVoiceTheme.defaultUserColors);
        expect(resolved.captionBackgroundColor, isNotNull);
        expect(resolved.captionTextStyle, isNotNull);
        expect(resolved.captionSpeakerStyle, isNotNull);
        expect(resolved.controlBackgroundColor, isNotNull);
        expect(resolved.controlForegroundColor, isNotNull);
        expect(resolved.activeControlBackgroundColor, isNotNull);
        expect(resolved.activeControlForegroundColor, isNotNull);
        expect(resolved.endCallBackgroundColor, isNotNull);
        expect(resolved.endCallForegroundColor, isNotNull);
        expect(resolved.contentPadding, isNotNull);
        expect(resolved.controlSpacing, 24);

        // Registered extension merges overrides over defaults.
        const override = AgentVoiceTheme(agentColors: [Color(0xFF112233)], controlSpacing: 12);
        await tester.pumpWidget(
          MaterialApp(
            theme: ThemeData(extensions: const [override]),
            home: Builder(
              builder: (context) {
                maybe = AgentVoiceTheme.maybeOf(context);
                resolved = AgentVoiceTheme.of(context);
                return const SizedBox.shrink();
              },
            ),
          ),
        );
        await tester.pumpAndSettle();

        expect(maybe, override);
        expect(resolved.agentColors, const [Color(0xFF112233)]);
        expect(resolved.controlSpacing, 12);
        expect(resolved.userColors, AgentVoiceTheme.defaultUserColors);
        expect(resolved.captionBackgroundColor, isNotNull);

        // copyWith updates only provided fields.
        const base = AgentVoiceTheme(
          agentColors: [Colors.blue],
          userColors: [Colors.red],
          captionBackgroundColor: Colors.black,
          controlSpacing: 20,
        );
        final updated = base.copyWith(userColors: const [Colors.orange], controlSpacing: 32);
        expect(updated.agentColors, const [Colors.blue]);
        expect(updated.userColors, const [Colors.orange]);
        expect(updated.captionBackgroundColor, Colors.black);
        expect(updated.controlSpacing, 32);

        // lerp interpolates at 0, 0.5, and 1, and returns self when other is null.
        const a = AgentVoiceTheme(
          agentColors: [Color(0xFF000000)],
          userColors: [Color(0xFF000000)],
          captionBackgroundColor: Color(0xFF000000),
          captionTextStyle: TextStyle(fontSize: 12, color: Color(0xFF000000)),
          captionSpeakerStyle: TextStyle(fontSize: 10, color: Color(0xFF000000)),
          controlBackgroundColor: Color(0xFF000000),
          controlForegroundColor: Color(0xFF000000),
          activeControlBackgroundColor: Color(0xFF000000),
          activeControlForegroundColor: Color(0xFF000000),
          endCallBackgroundColor: Color(0xFF000000),
          endCallForegroundColor: Color(0xFF000000),
          contentPadding: EdgeInsets.all(8),
          controlSpacing: 10,
        );
        const b = AgentVoiceTheme(
          agentColors: [Color(0xFFFFFFFF)],
          userColors: [Color(0xFFFFFFFF)],
          captionBackgroundColor: Color(0xFFFFFFFF),
          captionTextStyle: TextStyle(fontSize: 20, color: Color(0xFFFFFFFF)),
          captionSpeakerStyle: TextStyle(fontSize: 14, color: Color(0xFFFFFFFF)),
          controlBackgroundColor: Color(0xFFFFFFFF),
          controlForegroundColor: Color(0xFFFFFFFF),
          activeControlBackgroundColor: Color(0xFFFFFFFF),
          activeControlForegroundColor: Color(0xFFFFFFFF),
          endCallBackgroundColor: Color(0xFFFFFFFF),
          endCallForegroundColor: Color(0xFFFFFFFF),
          contentPadding: EdgeInsets.all(24),
          controlSpacing: 30,
        );

        expect(a.lerp(b, 0.0), equals(a));
        expect(a.lerp(b, 1.0), equals(b));
        expect(a.lerp(a, 0.5), same(a));
        final mid = a.lerp(b, 0.5);
        expect(mid.controlSpacing, 20);
        expect(mid.contentPadding, const EdgeInsets.all(16));
        expect(mid.captionTextStyle?.fontSize, 16);
        expect(mid.captionSpeakerStyle?.fontSize, 12);
        expect(
          mid.agentColors?.single,
          Color.lerp(const Color(0xFF000000), const Color(0xFFFFFFFF), 0.5),
        );
        expect(a.lerp(null, 0.5), same(a));
        expect(const AgentVoiceTheme().lerp(b, 0.6).agentColors, b.agentColors);
        expect(
          a.lerp(const AgentVoiceTheme(agentColors: [Colors.red, Colors.blue]), 0.4).agentColors,
          a.agentColors,
        );

        // Equality and hashCode compare value fields including color lists.
        final first = AgentVoiceTheme(
          agentColors: [const Color(0xFF005FFF)],
          userColors: [const Color(0xFFFF2626)],
          controlSpacing: 16,
        );
        final second = AgentVoiceTheme(
          agentColors: [const Color(0xFF005FFF)],
          userColors: [const Color(0xFFFF2626)],
          controlSpacing: 16,
        );
        final different = first.copyWith(controlSpacing: 24);

        expect(first, equals(second));
        expect(first.hashCode, equals(second.hashCode));
        expect(first, isNot(equals(different)));
      },
    );
  });
}
