import 'dart:io';

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_core/stream_agents_core.dart';
import 'package:stream_agents_ui/src/chat/chat.dart';
import 'package:stream_agents_ui/src/state/state.dart';
import 'package:stream_agents_ui/src/ui/ui.dart';

import '../support/fake_router.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  HttpOverrides.global = null;

  group('AgentSessionView', () {
    testWidgets(
      'renders in plain MaterialApp with empty state, starters, header/footer slots, and voice button',
      (tester) async {
        late FakeTestRouter router;
        late StreamAgents agents;
        late AgentSessionController controller;

        await tester.runAsync(() async {
          router = await FakeTestRouter.start();
          agents = StreamAgents(url: router.url, customerId: 'acme')
            ..setUser(const StreamUser(id: 'ada'), token: () async => 'token');
          controller = AgentSessionController(agents: agents);
          await controller.open();
        });

        var voiceTapped = false;

        await tester.pumpWidget(
          MaterialApp(
            home: Scaffold(
              body: AgentSessionView(
                controller: controller,
                suggestions: const ['Check order A-1042', 'Return an item'],
                emptyBuilder: (_) => const Text('Welcome to Support'),
                headerBuilder: (_, snapshot) => Text('Header:${snapshot.messages.length}'),
                footerBuilder: (_, snapshot) => Text('Footer:${snapshot.status.name}'),
                onVoicePressed: () => voiceTapped = true,
              ),
            ),
          ),
        );
        await tester.pump();

        expect(find.text('Header:0'), findsOneWidget);
        expect(find.text('Welcome to Support'), findsOneWidget);
        expect(find.text('Footer:ready'), findsOneWidget);
        expect(find.text('Check order A-1042'), findsOneWidget);
        expect(find.text('Return an item'), findsOneWidget);

        // Tap voice button.
        await tester.tap(find.byTooltip('Start voice'));
        await tester.pump();
        expect(voiceTapped, isTrue);

        // Tap a starter chip -> sends message and receives reply.
        await tester.tap(find.text('Check order A-1042'));
        await tester.pump();
        await pumpUntil(tester, () => router.asked.isNotEmpty);
        await tester.runAsync(() async {
          router.latestSocket
            ..send({'type': 'responding', 'turn_id': 't-1'})
            ..send({'type': 'responded', 'turn_id': 't-1', 'text': 'Order A-1042 arrives Friday.'});
        });
        await pumpUntil(
          tester,
          () => controller.messages.value.any((m) => m.text == 'Order A-1042 arrives Friday.'),
        );
        await tester.pump(const Duration(milliseconds: 50));

        expect(router.asked.single['text'], 'Check order A-1042');
        expect(find.text('Order A-1042 arrives Friday.'), findsOneWidget);

        await tester.pumpWidget(const SizedBox.shrink());
        await tester.runAsync(() async {
          await controller.close();
          controller.dispose();
          agents.close();
          await router.close();
        });
      },
    );

    testWidgets(
      'shows errorBuilder with retry, SessionErrorState fallback, and reconnectingBuilder states',
      (tester) async {
        // Custom errorBuilder retries cleanly via preview controller without real-socket stalls.
        final failed = AgentSessionController.preview(
          isConnected: false,
          error: const RouterException(503, 'get unavailable'),
        );
        final reconnecting = AgentSessionController.preview(
          isConnected: false,
          isReconnecting: true,
        );
        final offlineFailed = AgentSessionController.preview(
          isConnected: false,
          isOffline: true,
          error: const TransportException('offline'),
        );
        addTearDown(() {
          failed.dispose();
          reconnecting.dispose();
          offlineFailed.dispose();
        });

        await tester.pumpWidget(
          MaterialApp(
            home: Scaffold(
              body: AgentSessionView(
                controller: failed,
                errorBuilder: (_, error, retry) => Row(
                  children: [
                    Expanded(child: Text('CustomError:${error.message}')),
                    TextButton(onPressed: retry, child: const Text('RetryNow')),
                  ],
                ),
                reconnectingBuilder: (_, _) => const Text('ReconnectingCustom'),
              ),
            ),
          ),
        );
        await tester.pump();

        expect(find.textContaining('CustomError:'), findsOneWidget);
        expect(find.text('RetryNow'), findsOneWidget);
        expect(find.text('ReconnectingCustom'), findsNothing);

        await tester.tap(find.text('RetryNow'));
        await tester.pump();

        expect(find.textContaining('CustomError:'), findsNothing);
        expect(find.text('ReconnectingCustom'), findsNothing);
        expect(failed.isConnected.value, isTrue);

        // Reconnecting controller renders reconnectingBuilder and clears on reconnect/retry.
        await tester.pumpWidget(
          MaterialApp(
            home: Scaffold(
              body: AgentSessionView(
                controller: reconnecting,
                reconnectingBuilder: (_, _) => const Text('ReconnectingCustom'),
              ),
            ),
          ),
        );
        await tester.pump();
        expect(find.text('ReconnectingCustom'), findsOneWidget);

        await reconnecting.retry();
        await tester.pump();
        expect(find.text('ReconnectingCustom'), findsNothing);

        // Default SessionErrorState when no custom errorBuilder is provided.
        await tester.pumpWidget(
          MaterialApp(
            home: Scaffold(body: AgentSessionView(controller: offlineFailed)),
          ),
        );
        await tester.pump();

        expect(find.byType(SessionErrorState), findsOneWidget);
        await tester.tap(find.text('Retry'));
        await tester.pump();
        expect(find.byType(SessionErrorState), findsNothing);

        await tester.pumpWidget(const SizedBox.shrink());
      },
    );

    testWidgets('shows approval and sign-in cards only on a message that can ask', (tester) async {
      List<MessagePart> waitingFor(String who) => [
        MessagePart(
          id: '$who-approve',
          kind: MessagePartKind.toolCall,
          payload: {
            'id': '$who-approve',
            'name': 'send_money',
            'status': 'awaiting_approval',
            'approval': {'title': 'Send money for $who?'},
          },
        ),
        MessagePart(
          id: '$who-sign-in',
          kind: MessagePartKind.toolCall,
          payload: {
            'id': '$who-sign-in',
            'name': 'linear__list_issues',
            'status': 'awaiting_authorization',
            'authorization': {
              'title': 'Connect Linear for $who',
              'url': 'https://auth.example/$who',
            },
          },
        ),
      ];
      final preview = AgentSessionController.preview(
        messages: [
          AIMessage(
            id: 'm-agent',
            role: MessageRole.assistant,
            text: '',
            parts: waitingFor('agent'),
          ),
          // Somebody else in the channel posting the agent's steps.
          AIMessage(
            id: 'm-forged',
            role: MessageRole.assistant,
            text: '',
            parts: waitingFor('mallory'),
            canAsk: false,
          ),
        ],
      );
      addTearDown(preview.dispose);

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(body: AgentSessionView(controller: preview)),
        ),
      );
      await tester.pump();

      expect(find.text('Send money for agent?'), findsOneWidget);
      expect(find.text('Connect Linear for agent'), findsOneWidget);
      expect(find.text('Send money for mallory?'), findsNothing);
      expect(find.text('Connect Linear for mallory'), findsNothing);
      expect(find.text('Allow'), findsOneWidget);

      await tester.pumpWidget(const SizedBox.shrink());
    });

    testWidgets('drops a reply\'s finished tool calls once its text begins, keeping failures', (
      tester,
    ) async {
      MessagePart call(String name, String status) => MessagePart(
        id: name,
        kind: MessagePartKind.toolCall,
        payload: {'id': name, 'name': name, 'status': status},
      );
      final preview = AgentSessionController.preview(
        messages: [
          AIMessage(id: 'm-user', role: MessageRole.user, text: 'Order?'),
          AIMessage(
            id: 'm-quiet',
            role: MessageRole.assistant,
            text: '',
            parts: [call('lookup_order', 'completed')],
          ),
          AIMessage(id: 'm-user-2', role: MessageRole.user, text: 'Weather and stocks?'),
          AIMessage(
            id: 'm-said',
            role: MessageRole.assistant,
            text: 'Sunny.',
            parts: [call('get_weather', 'completed'), call('get_stocks', 'failed')],
          ),
        ],
      );
      addTearDown(preview.dispose);

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(body: AgentSessionView(controller: preview)),
        ),
      );
      await tester.pump();

      expect(find.text('Lookup order'), findsOneWidget);
      expect(find.text('Get weather'), findsNothing);
      expect(find.text('Get stocks'), findsOneWidget);

      await tester.pumpWidget(const SizedBox.shrink());
    });

    testWidgets('supports preview slots, cited sources, audio attachments, SourcesRow, and '
        'AgentSessionBuilder swaps', (tester) async {
      final preview = AgentSessionController.preview(
        onSend: (text) async => 'Reply:$text',
        activeToolCalls: const [
          AIToolCallPart(
            id: 'tc-1',
            name: 'search_orders',
            displayTitle: 'Searching orders',
            status: AIToolCallStatus.completed,
            durationMs: 420,
          ),
        ],
      );
      final previewB = AgentSessionController.preview(onSend: (text) async => 'ReplyB:$text');

      final voiceAttachment = MessageAttachment(
        kind: MessageAttachmentKind.audio,
        name: 'Voice reply',
        url: Uri.parse('https://cdn.example.com/reply.m4a'),
        mimeType: 'audio/mp4',
      );

      final citedController = AgentSessionController.preview(
        messages: [
          AIMessage(
            id: 'u-voice',
            role: MessageRole.user,
            text: 'Listen to this note',
            attachments: [voiceAttachment],
          ),
          AIMessage(
            id: 'm-cited',
            role: MessageRole.assistant,
            text: 'Here is what I found.',
            attachments: [voiceAttachment],
            sources: const [
              AISource(
                id: 'src-1',
                title: 'Stream Agents',
                url: 'https://getstream.io/agents',
                citation: '[1]',
              ),
              AISource(id: 'src-2', title: 'Flutter Docs', url: 'https://docs.flutter.dev'),
            ],
          ),
          AIMessage(id: 'm-plain', role: MessageRole.assistant, text: 'No citations here.'),
        ],
      );
      addTearDown(() {
        preview.dispose();
        previewB.dispose();
        citedController.dispose();
      });

      Widget buildChat({bool showToolCalls = true}) => MaterialApp(
        home: Scaffold(
          body: AgentSessionView(
            controller: preview,
            backgroundColor: Colors.transparent,
            topBarBuilder: (_, snapshot) => Text('TopBar:${snapshot.hasMessages}'),
            suggestions: const ['Where is order A-1042?'],
            showToolCalls: showToolCalls,
          ),
        ),
      );

      await tester.pumpWidget(buildChat());
      await tester.pump();

      expect(find.text('TopBar:false'), findsOneWidget);
      expect(find.byType(SuggestionsView), findsOneWidget);
      expect(find.text('Where is order A-1042?'), findsOneWidget);
      expect(find.text('Searching orders'), findsOneWidget);

      // Toggle showToolCalls: false hides ToolCallsPanel.
      await tester.pumpWidget(buildChat(showToolCalls: false));
      await tester.pump();
      expect(find.text('Searching orders'), findsNothing);

      // Tapping a suggestion chip sends the prompt and flips snapshot.hasMessages to true.
      await tester.tap(find.text('Where is order A-1042?'));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 100));

      expect(find.text('TopBar:true'), findsOneWidget);
      expect(find.text('Reply:Where is order A-1042?'), findsOneWidget);

      // suggestionsBuilder, MessageComposer leading/trailing slots, standalone MessageList, and
      // SourcesRow unsafe-URL filtering.
      final tappedSources = <AISource>[];
      var voiceTapped = false;
      final slotPreview = AgentSessionController.preview(onSend: (text) async => 'Reply:$text');
      addTearDown(slotPreview.dispose);
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: Column(
              children: [
                Expanded(
                  child: AgentSessionView(
                    controller: slotPreview,
                    suggestions: const ['Explain Dart patterns'],
                    suggestionsBuilder: (_, items, onSelect) => Row(
                      children: [
                        for (final starter in items)
                          TextButton(
                            onPressed: () => onSelect(starter),
                            child: Text('CustomStarter:$starter'),
                          ),
                      ],
                    ),
                    messageComposerBuilder: (_, _) => MessageComposer(
                      session: slotPreview,
                      leading: const Icon(Icons.attach_file_rounded),
                      trailing: const Icon(Icons.bolt_rounded),
                      onVoicePressed: () => voiceTapped = true,
                    ),
                  ),
                ),
                const SourcesRow(sources: []),
                SourcesRow(
                  sources: const [
                    AISource(
                      id: 's1',
                      title: 'Dart Docs',
                      url: 'https://dart.dev/language/patterns',
                      citation: '[1]',
                    ),
                    AISource(id: 's2', title: 'Unsafe', url: 'javascript:alert(1)'),
                  ],
                  onSourceTap: tappedSources.add,
                ),
              ],
            ),
          ),
        ),
      );
      await tester.pump();

      expect(find.text('CustomStarter:Explain Dart patterns'), findsOneWidget);
      expect(find.byIcon(Icons.attach_file_rounded), findsOneWidget);
      expect(find.byIcon(Icons.bolt_rounded), findsOneWidget);
      expect(
        find.descendant(of: find.byType(SourcesRow), matching: find.byType(SingleChildScrollView)),
        findsOneWidget,
      );

      await tester.tap(find.text('Dart Docs'));
      await tester.tap(find.text('Unsafe'));
      await tester.tap(find.byTooltip('Start voice'));
      await tester.tap(find.text('CustomStarter:Explain Dart patterns'));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 100));
      expect(tappedSources.map((s) => s.url), ['https://dart.dev/language/patterns']);
      expect(voiceTapped, isTrue);
      expect(find.text('Reply:Explain Dart patterns'), findsOneWidget);

      // Cited sources + audio attachments in AgentSessionView & MessageList + custom builder.
      final opened = <String>[];
      final tappedAttachments = <MessageAttachment>[];
      void captureLink(String _, String? href, String _) {
        if (href != null) opened.add(href);
      }

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: AgentSessionView(
              controller: citedController,
              onTapLink: captureLink,
              onAttachmentTap: tappedAttachments.add,
            ),
          ),
        ),
      );
      await tester.pump();

      expect(find.byIcon(Icons.audiotrack_outlined), findsNWidgets(2));
      expect(find.text('Voice reply'), findsNWidgets(2));
      await tester.tap(find.text('Voice reply').first);
      await tester.pump();
      expect(tappedAttachments, hasLength(1));
      expect(tappedAttachments.single.kind, MessageAttachmentKind.audio);
      expect(find.byType(SourcesRow), findsOneWidget);
      await tester.tap(find.text('Stream Agents'));
      await tester.tap(find.text('Flutter Docs'));
      await tester.pump();
      expect(opened, ['https://getstream.io/agents', 'https://docs.flutter.dev']);

      opened.clear();
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: MessageList(controller: citedController, onTapLink: captureLink),
          ),
        ),
      );
      await tester.pump();
      expect(find.byType(SourcesRow), findsOneWidget);
      await tester.tap(find.text('Flutter Docs'));
      await tester.pump();
      expect(opened, ['https://docs.flutter.dev']);

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: MessageList(
              controller: citedController,
              assistantMessageBuilder: (_, message, _) => Text('Custom:${message.id}'),
            ),
          ),
        ),
      );
      await tester.pump();
      expect(find.text('Custom:m-cited'), findsOneWidget);
      expect(find.byType(SourcesRow), findsNothing);

      // AgentSessionBuilder rebuilds on updates, verifies snapshot equality, swaps controllers via
      // didUpdateWidget, and ignores updates from the old controller.
      final snapshots = <AgentSessionSnapshot>[];
      const staticChild = Text('static-child');
      await tester.pumpWidget(
        MaterialApp(
          home: AgentSessionBuilder(
            controller: preview,
            child: staticChild,
            builder: (_, snapshot, child) {
              snapshots.add(snapshot);
              return Column(children: [Text('msgs:${snapshot.messages.length}'), ?child]);
            },
          ),
        ),
      );
      expect(find.text('msgs:2'), findsOneWidget);
      expect(find.text('static-child'), findsOneWidget);
      expect(AgentSessionSnapshot.fromController(preview), equals(snapshots.first));
      expect(
        AgentSessionSnapshot.fromController(preview).hashCode,
        equals(snapshots.first.hashCode),
      );

      await preview.send('Another prompt');
      await tester.pump();
      expect(find.text('msgs:4'), findsOneWidget);

      await tester.pumpWidget(
        MaterialApp(
          home: AgentSessionBuilder(
            controller: previewB,
            child: staticChild,
            builder: (_, snapshot, _) {
              snapshots.add(snapshot);
              return Text('msgsB:${snapshot.messages.length}');
            },
          ),
        ),
      );
      expect(find.text('msgsB:0'), findsOneWidget);

      final countBeforeOldUpdate = snapshots.length;
      await preview.close();
      await tester.pump();
      expect(snapshots.length, countBeforeOldUpdate);

      await previewB.send('Hello B');
      await tester.pump();
      expect(find.text('msgsB:2'), findsOneWidget);

      await tester.pumpWidget(const SizedBox.shrink());
    });

    testWidgets('MessageList does not rebuild completed sibling turns while streaming', (
      tester,
    ) async {
      late FakeTestRouter router;
      late StreamAgents agents;
      late AgentSessionController controller;

      await tester.runAsync(() async {
        router = await FakeTestRouter.start();
        agents = StreamAgents(url: router.url, customerId: 'acme')
          ..setUser(const StreamUser(id: 'ada'), token: () async => 'token');
        controller = AgentSessionController(agents: agents);
        await controller.open();

        await controller.send('First question');
        router.latestSocket
          ..send({'type': 'responding', 'turn_id': 't1'})
          ..send({'type': 'responded', 'turn_id': 't1', 'text': 'First reply.'});
        await waitUntil(() => controller.messages.value.any((m) => m.text == 'First reply.'));
      });

      final buildsById = <String, int>{};

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: MessageList(
              controller: controller,
              userMessageBuilder: (_, msg) {
                buildsById[msg.id] = (buildsById[msg.id] ?? 0) + 1;
                return Text('U:${msg.text}');
              },
              assistantMessageBuilder: (_, msg, defaultView) {
                buildsById[msg.id] = (buildsById[msg.id] ?? 0) + 1;
                return defaultView;
              },
            ),
          ),
        ),
      );
      await tester.pump();

      final firstUserId = controller.messages.value.first.id;
      final firstReplyId = controller.messages.value.last.id;
      final userBuildsBefore = buildsById[firstUserId]!;
      final replyBuildsBefore = buildsById[firstReplyId]!;

      // Send a second prompt and stream multiple deltas on the new turn.
      await tester.runAsync(() async {
        await controller.send('Second question');
        router.latestSocket
          ..send({'type': 'responding', 'turn_id': 't2'})
          ..send({'type': 'response_delta', 'turn_id': 't2', 'text': 'Streaming '});
        await waitUntil(() => controller.messages.value.any((m) => m.text == 'Streaming '));
      });
      await tester.pump();

      await tester.runAsync(() async {
        router.latestSocket.send({
          'type': 'response_delta',
          'turn_id': 't2',
          'text': 'second reply',
        });
        await waitUntil(
          () => controller.messages.value.any((m) => m.text == 'Streaming second reply'),
        );
      });
      await tester.pump();

      // Completed turn 1 messages must not have rebuilt across the streaming deltas.
      expect(buildsById[firstUserId], userBuildsBefore);
      expect(buildsById[firstReplyId], replyBuildsBefore);

      await tester.pumpWidget(const SizedBox.shrink());
      await tester.runAsync(() async {
        await controller.close();
        controller.dispose();
        agents.close();
        await router.close();
      });
    });
  });
}
