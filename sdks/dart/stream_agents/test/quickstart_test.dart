// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents/stream_agents.dart';
import 'package:stream_chat/stream_chat.dart' as stream;

class _QuickstartApp extends StatelessWidget {
  const _QuickstartApp({required this.session});

  final AISessionController session;

  @override
  Widget build(BuildContext context) => MaterialApp(
    home: Scaffold(
      appBar: AppBar(title: const Text('Support')),
      body: AIChatView(
        controller: session,
        starters: const ['Where is order A-1042?', 'I need a refund'],
      ),
    ),
  );
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  testWidgets('text-only quickstart renders AIChatView and disposes cleanly', (tester) async {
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
    expect(find.byType(AIChatView), findsOneWidget);
    expect(find.text('Where is order A-1042?'), findsOneWidget);
    expect(find.text('I need a refund'), findsOneWidget);
    expect(find.byTooltip('Start voice'), findsNothing);

    await tester.pumpWidget(const SizedBox.shrink());
    await tester.pump();
    await session.close();
    session.dispose();
    await agents.dispose();
    expect(tester.takeException(), isNull);
  });

  testWidgets(
    'AIChatView and AIConversationView render cited sources, audio note bubbles, and custom '
    'assistantMessage overrides',
    (tester) async {
      // ignore: invalid_use_of_internal_member
      final citedReply = AIMessage.fromMessage(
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
      // ignore: invalid_use_of_internal_member
      final plainReply = AIMessage.fromMessage(
        stream.Message(
          id: 'm-plain',
          text: 'No citations here.',
          extraData: const {'ai_generated': true},
        ),
        LiveReasoning(),
      );

      final parsedNote = AIAudioNote.tryFromAttachment(citedReply.attachments.single);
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
            body: AIChatView(controller: controller, onTapLink: captureLink),
          ),
        ),
      );
      await tester.pump();

      // Audio attachment auto-renders AIAudioNoteBubble!
      expect(find.byType(AIAudioNoteBubble), findsOneWidget);
      // Only the cited reply renders AISourcesRow.
      expect(find.byType(AISourcesRow), findsOneWidget);
      await tester.tap(find.text('Stream Agents'));
      await tester.tap(find.text('Flutter Docs'));
      await tester.pump();
      expect(opened, ['https://getstream.io/agents', 'https://docs.flutter.dev']);

      // Standalone AIConversationView renders sources and respects assistantMessageBuilder.
      opened.clear();
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: AIConversationView(controller: controller, onTapLink: captureLink),
          ),
        ),
      );
      await tester.pump();
      expect(find.byType(AISourcesRow), findsOneWidget);
      await tester.tap(find.text('Flutter Docs'));
      await tester.pump();
      expect(opened, ['https://docs.flutter.dev']);

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: AIConversationView(
              controller: controller,
              assistantMessageBuilder: (_, message, _) => Text('Custom:${message.id}'),
            ),
          ),
        ),
      );
      await tester.pump();
      expect(find.text('Custom:m-cited'), findsOneWidget);
      expect(find.byType(AISourcesRow), findsNothing);

      await tester.pumpWidget(const SizedBox.shrink());
      controller.dispose();
    },
  );
}
