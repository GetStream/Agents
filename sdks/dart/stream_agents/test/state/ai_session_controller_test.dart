import 'dart:async';
import 'dart:io';
import 'dart:typed_data';

import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents/src/chat/chat.dart';
import 'package:stream_agents/src/state/state.dart';
import 'package:stream_agents_core/stream_agents_core.dart';

import '../support/fake_router.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  HttpOverrides.global = null;

  group('AISessionController', () {
    late FakeTestRouter router;
    late StreamAgents agents;

    setUp(() async {
      router = await FakeTestRouter.start();
      agents = StreamAgents(url: router.url, customerId: 'acme')
        ..setUser(const StreamUser(id: 'ada'), token: () async => 'token');
    });

    tearDown(() async {
      agents.close();
      await router.close();
    });

    test(
      'eager open streams replies and keeps session on close, and sendUIAction sends payloads',
      () async {
        final startedIds = <String>[];
        final ratings = <(String, AIMessageRating?)>[];
        final controller = AISessionController(
          agents: agents,
          agent: 'support',
          lazy: false,
          requestBuilder: (request) => const AgentRequestOptions(reasoningEffort: 'high'),
          onRate: (message, rating) async => ratings.add((message.id, rating)),
          onSessionStarted: startedIds.add,
        );

        // Synchronous messages & composer are ready on frame 1 before open finishes.
        expect(controller.messages.value, isEmpty);
        expect(controller.composer, isNotNull);
        expect(controller.canSend, isTrue);

        final session = await controller.open();
        expect(session.id, 's1');
        expect(controller.session, same(session));
        expect(controller.activeSessionId.value, 's1');
        expect(controller.isOpening.value, isFalse);
        expect(controller.isConnected.value, isTrue);
        expect(controller.isReconnecting.value, isFalse);
        expect(startedIds, ['s1']);

        await controller.send('Where is my order?');
        expect(router.asked.single['text'], 'Where is my order?');
        expect(router.asked.single['reasoning_effort'], 'high');

        router.latestSocket
          ..send({'type': 'responding', 'turn_id': 't1'})
          ..send({'type': 'responded', 'turn_id': 't1', 'text': 'It arrives tomorrow.'});

        await waitUntil(() => controller.messages.value.lastOrNull?.text == 'It arrives tomorrow.');

        // Direct rating updates optimistic ratings map and forwards to onRate.
        final reply = controller.messages.value.last;
        await controller.rate(reply, AIMessageRating.positive);
        expect(controller.ratingOf(reply.id), AIMessageRating.positive);
        expect(ratings, [(reply.id, AIMessageRating.positive)]);

        await controller.rate(reply, null);
        expect(controller.ratingOf(reply.id), isNull);
        expect(ratings, [(reply.id, AIMessageRating.positive), (reply.id, null)]);

        await controller.close();
        controller.dispose();

        // Eager sessions are never deleted on close.
        expect(router.deletedIds, isEmpty);

        // sendUIAction opens a lazy session, marks it used, and sends the ui_action payload.
        final uiActionController = AISessionController(agents: agents, lazy: true);
        const action = AIUIAction(
          messageId: 'm1',
          format: AIUIFormat.openUI,
          name: 'pick_seat',
          label: 'Pick seat A1',
          payload: {'seat': 'A1'},
        );

        await uiActionController.sendUIAction(action);

        expect(uiActionController.activeSessionId.value, 's2');
        expect(router.asked.last['text'], 'Pick seat A1');
        expect(router.asked.last['ui_action'], action.toJson());

        await uiActionController.close();
        uiActionController.dispose();
        expect(router.deletedIds, isEmpty);
      },
    );

    test(
      'lazy open pre-opens on draft and deletes unused session, or marks used on send and keeps it',
      () async {
        final unusedStarted = <String>[];
        final unused = AISessionController(
          agents: agents,
          agent: 'support',
          lazy: true,
          onSessionStarted: unusedStarted.add,
        );

        await pumpEventQueue();
        expect(router.createdBodies, isEmpty);
        expect(unused.activeSessionId.value, isNull);
        expect(unused.isOpening.value, isFalse);

        // Typing into the composer warms up the session in the background.
        unused.composer.textEditingController.text = 'Draft message';
        await waitUntil(() => unused.session != null);

        expect(router.createdBodies, hasLength(1));
        // Still not marked used until a message is sent or voice starts.
        expect(unused.activeSessionId.value, isNull);
        expect(unusedStarted, isEmpty);

        // Closing without sending deletes the unused lazy session.
        await unused.close();
        unused.dispose();
        expect(router.deletedIds, ['s1']);

        // Sending marks a lazy session used and keeps it on close.
        final usedStarted = <String>[];
        final used = AISessionController(
          agents: agents,
          agent: 'support',
          lazy: true,
          onSessionStarted: usedStarted.add,
        );

        await used.send('Hello Juno');
        expect(used.activeSessionId.value, 's2');
        expect(usedStarted, ['s2']);
        expect(router.asked.single['text'], 'Hello Juno');

        await used.close();
        used.dispose();
        expect(router.deletedIds, ['s1']);
      },
    );

    test(
      'progressive attach supports retryOpen recovery and unreadable photos restore draft cleanly',
      () async {
        router.failGet = true;
        final controller = AISessionController(agents: agents, sessionId: 'existing-42');

        expect(controller.activeSessionId.value, 'existing-42');
        expect(controller.canSend, isFalse);

        await waitUntil(() => !controller.isOpening.value);
        expect(controller.error.value, isA<RouterException>());
        expect(controller.canSend, isFalse);

        // Retrying once the router recovers succeeds and enables sending.
        router.failGet = false;
        await controller.retryOpen();

        expect(controller.error.value, isNull);
        expect(controller.session?.id, 'existing-42');
        expect(controller.isConnected.value, isTrue);
        expect(controller.canSend, isTrue);
        expect(router.createdBodies, isEmpty);
        expect(router.arrived, contains('GET /v1/agents/sessions/existing-42'));

        // Unreadable photo restores draft to composer, reports error, and avoids retry-stuck state.
        final badFile = ComposerAttachment.fromBytes(
          bytes: Uint8List.fromList([1, 2, 3]),
          name: 'notes.pdf',
          path: 'notes.pdf',
        );
        await controller.send('Please read this', attachments: [badFile]);
        await pumpEventQueue();

        expect(controller.error.value, isA<ConfigurationException>());
        expect(controller.error.value!.message, contains('notes.pdf'));
        expect(controller.composer.text, 'Please read this');
        expect(controller.composer.attachments, isEmpty);
        expect(controller.status.value, AIConversationStatus.ready);
        expect(router.asked, isEmpty);

        await controller.close();
        controller.dispose();
      },
    );

    test(
      'tracks pendingApprovals, decideTool, authorizeTool, and socket drop reconnecting state',
      () async {
        final openedUrls = <String>[];
        final tool = AgentTool(
          name: 'send_email',
          description: 'Send an email',
          approval: const ToolApproval(title: 'Send email?'),
          run: (_) async => 'sent',
        );
        final controller = AISessionController(
          agents: agents,
          options: SessionOptions(tools: [tool]),
          onSignIn: (url) async {
            openedUrls.add(url);
            return true;
          },
        );
        await controller.open();

        // Tool approval arrives on socket.
        router.latestSocket.send({
          'type': 'tool_call',
          'id': 'call-1',
          'name': 'send_email',
          'arguments': '{}',
          'run': true,
        });
        await waitUntil(() => controller.pendingApprovals.value.length == 1);
        expect(controller.pendingApprovals.value.single.id, 'call-1');

        await controller.decideTool('call-1', allowed: true);
        expect(controller.approvalStateOf('call-1'), isA<AIToolApprovalSent>());

        // Sign-in authorization delegates to onSignIn.
        await controller.authorizeTool(
          AIToolCallPart(
            id: 'call-auth',
            name: 'connect_calendar',
            authorization: AIToolAuthorization(
              title: 'Connect Calendar',
              url: Uri.parse('https://example.com/login'),
            ),
          ),
        );
        expect(openedUrls, ['https://example.com/login']);
        expect(controller.authorizationStateOf('call-auth'), isA<AIToolAuthorizationConnected>());

        // Dropping the socket while router refuses reconnect temporarily enters reconnecting state.
        router.socketGate = Completer<void>();
        await router.latestSocket.drop();
        await waitUntil(() => !controller.isConnected.value);
        expect(controller.isReconnecting.value, isTrue);

        // Reconnecting clears isReconnecting.
        router.socketGate!.complete();
        await waitUntil(() => controller.isConnected.value);
        expect(controller.isReconnecting.value, isFalse);
        router.socketGate = null;

        await controller.close();
        controller.dispose();
      },
    );
  });
}
