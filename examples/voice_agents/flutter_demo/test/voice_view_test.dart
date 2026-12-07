// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter_demo/voice_view.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_voice/stream_agents_voice.dart';
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';

void main() {
  testWidgets('VoiceView renders orb visualizer and idle Talk button', (tester) async {
    final agents = StreamAgents(url: Uri.parse('http://127.0.0.1:1'), customerId: 'examples');
    final voice = AIVoiceController.standalone(agents: agents, agent: 'swift_demo');

    await tester.pumpWidget(_testApp(VoiceView(style: AgentVoiceStyle.orb, voice: voice)));
    await tester.pump();

    expect(find.byType(AgentVoiceView), findsOneWidget);
    expect(find.byType(AIVoiceGlowView), findsOneWidget);
    expect(find.byType(AIVoiceWaveView), findsNothing);
    expect(find.text('Talk to the agent'), findsOneWidget);

    await tester.pumpWidget(const SizedBox.shrink());
    voice.dispose();
    agents.close();
  });

  testWidgets('VoiceView switches to wave visualizer for AgentVoiceStyle.wave', (tester) async {
    final agents = StreamAgents(url: Uri.parse('http://127.0.0.1:1'), customerId: 'examples');
    final voice = AIVoiceController.standalone(agents: agents, agent: 'swift_demo');

    await tester.pumpWidget(_testApp(VoiceView(style: AgentVoiceStyle.wave, voice: voice)));
    await tester.pump();

    expect(find.byType(AIVoiceWaveView), findsOneWidget);
    expect(find.byType(AIVoiceGlowView), findsNothing);
    expect(find.text('Talk to the agent'), findsOneWidget);

    await tester.pumpWidget(const SizedBox.shrink());
    voice.dispose();
    agents.close();
  });

  testWidgets('VoiceStyleSheet displays Orb and Wave options and reports selection', (
    tester,
  ) async {
    AgentVoiceStyle? selected;

    await tester.pumpWidget(
      _testApp(
        Align(
          alignment: Alignment.bottomCenter,
          child: SizedBox(
            width: 400,
            child: VoiceStyleSheet(
              style: AgentVoiceStyle.orb,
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

    expect(selected, AgentVoiceStyle.wave);

    await tester.pumpWidget(const SizedBox.shrink());
  });
}

Widget _testApp(Widget body) {
  final light = StreamTheme.light();
  return MaterialApp(
    theme: ThemeData(brightness: Brightness.light, extensions: [light, const AgentVoiceTheme()]),
    home: Scaffold(body: body),
  );
}
