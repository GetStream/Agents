// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents/stream_agents.dart';
import 'package:stream_chat/stream_chat.dart' as stream;
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';

/// Mirrors the UI-first Quickstart in `README.md` using only the public
/// `package:stream_agents/stream_agents.dart` entrypoint so README drift fails CI.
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

  testWidgets(
    'AgentChatView and AgentMessageList render cited sources, allow assistantMessage overrides, '
    'and round-trip voiceRecording attachments into AgentAudioNote',
    (tester) async {
      final citedReply = AgentMessage.fromMessage(
        stream.Message(
          id: 'm-cited',
          text: 'Here is what I found.',
          attachments: [
            stream.Attachment(
              type: 'ai_source',
              id: 'src-1',
              title: 'Stream Agents',
              extraData: const {'url': 'https://getstream.io/agents', 'citation': '[1]'},
            ),
            stream.Attachment(
              type: 'voiceRecording',
              title: 'Voice reply',
              assetUrl: 'https://cdn.example.com/reply.m4a',
              extraData: const {
                'duration': 5,
                'waveform_data': [0.3, 0.7, 0.5],
                'mime_type': 'audio/mp4',
              },
            ),
          ],
          extraData: const {
            'ai_generated': true,
            'support_message': {
              'sources': [
                {'id': 'src-2', 'title': 'Flutter Docs', 'url': 'https://docs.flutter.dev'},
              ],
            },
          },
        ),
        LiveReasoning(),
      );
      final plainReply = AgentMessage.fromMessage(
        stream.Message(
          id: 'm-plain',
          text: 'No citations here.',
          extraData: const {'ai_generated': true},
        ),
        LiveReasoning(),
      );

      final parsedNote = AgentAudioNote.tryFromAttachment(citedReply.attachments.single);
      expect(parsedNote?.duration, const Duration(seconds: 5));
      expect(parsedNote?.waveform, const [0.3, 0.7, 0.5]);

      final controller = AISessionController.preview(messages: [citedReply, plainReply]);
      final opened = <String>[];
      void captureLink(String _, String? href, String _) {
        if (href != null) opened.add(href);
      }

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: AgentChatView(controller: controller, onTapLink: captureLink),
          ),
        ),
      );
      await tester.pump();

      expect(find.byType(AIUnsupportedPartView), findsNothing);
      // Only the cited reply renders AgentSourcesRow; plain replies render none.
      expect(find.byType(AgentSourcesRow), findsOneWidget);
      await tester.tap(find.text('Stream Agents'));
      await tester.tap(find.text('Flutter Docs'));
      await tester.pump();
      expect(opened, ['https://getstream.io/agents', 'https://docs.flutter.dev']);

      // Standalone AgentMessageList renders sources identically and honors custom assistantMessage
      // componentBuilders overrides without double-wrapping.
      opened.clear();
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: AgentMessageList(controller: controller, onTapLink: captureLink),
          ),
        ),
      );
      await tester.pump();
      expect(find.byType(AgentSourcesRow), findsOneWidget);
      await tester.tap(find.text('Flutter Docs'));
      await tester.pump();
      expect(opened, ['https://docs.flutter.dev']);

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: AgentMessageList(
              controller: controller,
              componentBuilders: streamAIComponentBuilders(
                assistantMessage: (_, props) => Text('Custom:${props.message.id}'),
              ),
            ),
          ),
        ),
      );
      await tester.pump();
      expect(find.text('Custom:m-cited'), findsOneWidget);
      expect(find.byType(AgentSourcesRow), findsNothing);

      await tester.pumpWidget(const SizedBox.shrink());
      controller.dispose();
    },
  );
}
