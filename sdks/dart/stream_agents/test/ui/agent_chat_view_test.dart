import 'dart:async';
import 'dart:io';

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents/src/state/state.dart';
import 'package:stream_agents/src/ui/ui.dart';
import 'package:stream_agents_core/stream_agents_core.dart';

import '../support/fake_router.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  HttpOverrides.global = null;

  group('AgentChatView', () {
    testWidgets(
      'renders in plain MaterialApp with empty state, starters, header/footer slots, and voice button',
      (tester) async {
        late FakeTestRouter router;
        late StreamAgents agents;
        late AISessionController controller;

        await tester.runAsync(() async {
          router = await FakeTestRouter.start();
          agents = StreamAgents(url: router.url, customerId: 'acme')
            ..setUser(const StreamUser(id: 'ada'), token: () async => 'token');
          controller = AISessionController(agents: agents, lazy: false);
          await controller.open();
        });

        var voiceTapped = false;

        await tester.pumpWidget(
          MaterialApp(
            home: Scaffold(
              body: AgentChatView(
                controller: controller,
                starters: const ['Check order A-1042', 'Return an item'],
                emptyBuilder: (_) => const Text('Welcome to Support'),
                headerBuilder: (_, snapshot) => Text('Header:${snapshot.messages.length}'),
                footerBuilder: (_, snapshot) => Text('Footer:${snapshot.status}'),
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
          () =>
              controller.conversation.messages.any((m) => m.text == 'Order A-1042 arrives Friday.'),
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
      'shows errorBuilder with retry and reconnectingBuilder across socket drop and restore',
      (tester) async {
        late FakeTestRouter router;
        late StreamAgents agents;
        late AISessionController controller;

        await tester.runAsync(() async {
          router = await FakeTestRouter.start()
            ..failGet = true;
          agents = StreamAgents(url: router.url, customerId: 'acme')
            ..setUser(const StreamUser(id: 'ada'), token: () async => 'token');
          controller = AISessionController(agents: agents, sessionId: 'existing-1');
          await waitUntil(() => controller.error.value != null);
        });

        await tester.pumpWidget(
          MaterialApp(
            home: Scaffold(
              body: AgentChatView(
                controller: controller,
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

        // Allow router to succeed and tap RetryNow.
        router.failGet = false;
        await tester.tap(find.text('RetryNow'));
        await tester.pump();
        await pumpUntil(
          tester,
          () => controller.isConnected.value && controller.error.value == null,
        );
        await tester.pump();

        expect(find.textContaining('CustomError:'), findsNothing);
        expect(find.text('ReconnectingCustom'), findsNothing);

        // Hold reconnect behind a gate and drop socket so controller enters reconnecting state.
        final gate = router.socketGate = Completer<void>();
        await tester.runAsync(() => router.latestSocket.drop());
        await pumpUntil(tester, () => controller.isReconnecting.value);
        await tester.pump();
        expect(find.text('ReconnectingCustom'), findsOneWidget);

        // Release gate and wait for reconnection.
        gate.complete();
        await pumpUntil(
          tester,
          () => controller.isConnected.value && !controller.isReconnecting.value,
        );
        await tester.pump();
        expect(find.text('ReconnectingCustom'), findsNothing);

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
      'supports preview controller, topBarBuilder, starterCards, showToolCalls, AgentErrorView, '
      'AgentMessageList, and AgentComposer',
      (tester) async {
        final preview = AISessionController.preview(
          onSend: (text) async => 'Reply:$text',
          activeToolCalls: [
            AgentToolCallUIState(
              id: 'tc-1',
              name: 'search_orders',
              title: 'Searching orders',
              status: AgentToolCallUIStatus.completed,
              duration: const Duration(milliseconds: 420),
            ),
          ],
        );

        const starters = [
          AgentStarter(
            title: 'Track package',
            subtitle: 'Check live delivery status',
            prompt: 'Where is order A-1042?',
            icon: Icons.local_shipping_outlined,
          ),
        ];

        Widget buildChat({bool showToolCalls = true}) => MaterialApp(
          home: Scaffold(
            body: AgentChatView(
              controller: preview,
              backgroundColor: Colors.transparent,
              topBarBuilder: (_, snapshot) => Text('TopBar:${snapshot.hasMessages}'),
              starterCards: starters,
              showToolCalls: showToolCalls,
            ),
          ),
        );

        await tester.pumpWidget(buildChat(showToolCalls: true));
        await tester.pump();

        expect(find.text('TopBar:false'), findsOneWidget);
        expect(find.byType(AgentStarterGrid), findsOneWidget);
        expect(find.text('Track package'), findsOneWidget);
        expect(find.text('Searching orders'), findsOneWidget);

        // Toggle showToolCalls: false hides AgentToolCallsPanel.
        await tester.pumpWidget(buildChat(showToolCalls: false));
        await tester.pump();
        expect(find.text('Searching orders'), findsNothing);

        // Tapping a starter card sends starter.prompt and flips snapshot.hasMessages to true.
        await tester.tap(find.text('Track package'));
        await tester.pump();
        await tester.pump(const Duration(milliseconds: 100));

        expect(find.text('TopBar:true'), findsOneWidget);
        expect(find.text('Reply:Where is order A-1042?'), findsOneWidget);

        // Standalone AgentMessageList and AgentComposer work outside AgentChatView.
        var voiceTapped = false;
        await tester.pumpWidget(
          MaterialApp(
            home: Scaffold(
              body: Column(
                children: [
                  Expanded(child: AgentMessageList(controller: preview)),
                  AgentComposer(controller: preview, onVoicePressed: () => voiceTapped = true),
                ],
              ),
            ),
          ),
        );
        await tester.pump();

        expect(find.text('Reply:Where is order A-1042?'), findsOneWidget);
        await tester.tap(find.byTooltip('Start voice'));
        await tester.pump();
        expect(voiceTapped, isTrue);

        // Initial connection failure renders AgentErrorView and retries cleanly.
        final failed = AISessionController.preview(
          isConnected: false,
          isOffline: true,
          error: const TransportException('offline'),
        );
        await tester.pumpWidget(
          MaterialApp(
            home: Scaffold(body: AgentChatView(controller: failed)),
          ),
        );
        await tester.pump();

        expect(find.byType(AgentErrorView), findsOneWidget);
        await tester.tap(find.text('Retry'));
        await tester.pump();
        expect(find.byType(AgentErrorView), findsNothing);

        await tester.pumpWidget(const SizedBox.shrink());
        preview.dispose();
        failed.dispose();
      },
    );
  });
}
