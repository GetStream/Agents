// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter_demo/voice_view.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_voice/stream_agents_voice.dart';

void main() {
  testWidgets('VoiceView renders orb visualizer and idle Talk button', (
    tester,
  ) async {
    final agents = StreamAgents(
      url: Uri.parse('http://127.0.0.1:1'),
      customerId: 'examples',
    );
    final voice = AIVoiceController.standalone(
      agents: agents,
      agent: 'swift_demo',
    );

    await tester.pumpWidget(
      _testApp(VoiceView(style: AIVoiceStyle.orb, voice: voice)),
    );
    await tester.pump();

    expect(find.byType(AIVoiceView), findsOneWidget);
    expect(find.byType(AIVoiceGlowView), findsOneWidget);
    expect(find.byType(AIVoiceWaveView), findsNothing);
    expect(find.text('Talk to the agent'), findsOneWidget);

    await tester.pumpWidget(const SizedBox.shrink());
    voice.dispose();
    agents.close();
  });

  testWidgets('VoiceView switches to wave visualizer for AIVoiceStyle.wave', (
    tester,
  ) async {
    final agents = StreamAgents(
      url: Uri.parse('http://127.0.0.1:1'),
      customerId: 'examples',
    );
    final voice = AIVoiceController.standalone(
      agents: agents,
      agent: 'swift_demo',
    );

    await tester.pumpWidget(
      _testApp(VoiceView(style: AIVoiceStyle.wave, voice: voice)),
    );
    await tester.pump();

    expect(find.byType(AIVoiceWaveView), findsOneWidget);
    expect(find.byType(AIVoiceGlowView), findsNothing);
    expect(find.text('Talk to the agent'), findsOneWidget);

    await tester.pumpWidget(const SizedBox.shrink());
    voice.dispose();
    agents.close();
  });

  testWidgets(
    'VoiceStyleSheet displays Orb and Wave options and reports selection',
    (tester) async {
      AIVoiceStyle? selected;

      await tester.pumpWidget(
        _testApp(
          Align(
            alignment: Alignment.bottomCenter,
            child: SizedBox(
              width: 400,
              child: VoiceStyleSheet(
                style: AIVoiceStyle.orb,
                onChanged: (style) => selected = style,
              ),
            ),
          ),
        ),
      );
      await tester.pump();

      expect(find.text('Voice style'), findsOneWidget);
      expect(find.text('Orb'), findsOneWidget);
      expect(find.text('Wave'), findsOneWidget);

      await tester.tap(find.text('Wave'));
      await tester.pump();

      expect(selected, AIVoiceStyle.wave);

      await tester.pumpWidget(const SizedBox.shrink());
    },
  );
}

Widget _testApp(Widget body) => MaterialApp(
  theme: StreamAgentsThemeData.light().toThemeData(),
  home: Scaffold(body: body),
);
