// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_voice/stream_agents_voice.dart';

/// Mirrors the UI-first Chat + Voice Quickstart in `stream_agents_voice/README.md` using only the
/// public `package:stream_agents_voice/stream_agents_voice.dart` entrypoint so README drift fails
/// CI.
class _QuickstartApp extends StatefulWidget {
  const _QuickstartApp({required this.session});

  final AISessionController session;

  @override
  State<_QuickstartApp> createState() => _QuickstartAppState();
}

class _QuickstartAppState extends State<_QuickstartApp> {
  void _openVoice(BuildContext context) {
    Navigator.of(context).push<void>(
      MaterialPageRoute<void>(
        builder: (route) => Scaffold(
          body: AgentVoiceView(
            voice: widget.session.voice,
            style: AgentVoiceStyle.orb,
            onClose: () => Navigator.pop(route),
          ),
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) => MaterialApp(
    home: Builder(
      builder: (context) => Scaffold(
        appBar: AppBar(title: const Text('Support')),
        body: AgentChatView(
          controller: widget.session,
          starters: const ['Where is order A-1042?', 'I need a refund'],
          onVoicePressed: () => _openVoice(context),
        ),
      ),
    ),
  );
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  testWidgets(
    'UI-first quickstart renders AgentChatView and transitions cleanly to AgentVoiceView',
    (tester) async {
      StreamAgentsFlutter.ensureInitialized();

      final agents = StreamAgents(
        apiKey: 'test_api_key',
        user: const StreamUser(id: 'jlahey', name: 'Jim Lahey'),
        token: () async => 'test_token',
      );
      final session = AISessionController(agents: agents, autoOpen: false);

      await tester.pumpWidget(_QuickstartApp(session: session));
      await tester.pump();

      expect(tester.takeException(), isNull);
      expect(find.byType(AgentChatView), findsOneWidget);
      expect(find.text('Where is order A-1042?'), findsOneWidget);
      expect(find.text('I need a refund'), findsOneWidget);
      expect(find.byTooltip('Start voice'), findsOneWidget);

      // Tap the voice button to navigate to AgentVoiceView. Do not use pumpAndSettle because the
      // voice orb runs a continuous repeating animation.
      await tester.tap(find.byTooltip('Start voice'));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 600));
      await tester.pump();

      expect(tester.takeException(), isNull);
      expect(find.byType(AgentVoiceView), findsOneWidget);
      expect(
        find.byWidgetPredicate((widget) => widget.runtimeType.toString() == 'AIVoiceGlowView'),
        findsOneWidget,
      );
      expect(find.byTooltip('Mute'), findsOneWidget);
      expect(find.byTooltip('Turn camera on'), findsOneWidget);
      expect(find.byTooltip('End call'), findsOneWidget);

      // Toggle mute through the default voice controls.
      await tester.tap(find.byTooltip('Mute'));
      await tester.pump();
      expect(session.voice.isMuted.value, isTrue);
      expect(find.byTooltip('Unmute'), findsOneWidget);

      // Close voice view and verify we return cleanly to AgentChatView.
      await tester.tap(find.byTooltip('End call'));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 600));
      await tester.pump();

      expect(tester.takeException(), isNull);
      expect(find.byType(AgentVoiceView), findsNothing);
      expect(find.byType(AgentChatView), findsOneWidget);

      // Unmount and dispose cleanly without leaking listeners or timers.
      await tester.pumpWidget(const SizedBox.shrink());
      await tester.pump();
      await session.close();
      session.dispose();
      await agents.dispose();
      expect(tester.takeException(), isNull);
    },
  );
}
