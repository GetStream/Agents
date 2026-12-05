import 'dart:async';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents/src/rtc/rtc.dart';
import 'package:stream_agents/src/state/state.dart';
import 'package:stream_agents_core/stream_agents_core.dart';
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';

import 'support/fake_router.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  HttpOverrides.global = null;

  group('AIVoiceController', () {
    late StateTestRouter router;
    late StreamAgents agents;

    setUp(() async {
      router = await StateTestRouter.start();
      agents = StreamAgents(url: router.url, customerId: 'acme')
        ..setUser(const StreamUser(id: 'ada'), token: () async => 'token');
    });

    tearDown(() async {
      agents.close();
      await router.close();
    });

    test('standalone start/leave lifecycle and open/start error capture into failure', () async {
      // Open/start router errors are captured into unified failure without throwing.
      router.failCreate = true;
      final failing = AIVoiceController.standalone(agents: agents);
      addTearDown(failing.dispose);

      await failing.start();

      expect(failing.isStarting.value, isFalse);
      expect(failing.failure.value, isA<RouterException>());
      expect(
        failing.presence.value,
        const VoicePresence(agentState: AIVoiceAgentState.idle, statusLabel: ''),
      );

      router.failCreate = false;

      // Standalone start preserves pre-start mute, captures join config failure, and leave closes.
      final controller = AIVoiceController.standalone(agents: agents, agent: 'voice-agent');
      addTearDown(controller.dispose);

      expect(
        controller.presence.value,
        const VoicePresence(agentState: AIVoiceAgentState.idle, statusLabel: ''),
      );
      expect(controller.isStarting.value, isFalse);
      expect(controller.isJoined.value, isFalse);

      await controller.setMuted(true);
      expect(controller.isMuted.value, isTrue);

      await controller.start();

      expect(router.createdBodies.single['agent'], 'voice-agent');
      expect(router.createdBodies.single['start_voice'], isTrue);
      expect(controller.isStarting.value, isFalse);
      expect(controller.voiceSession, isNotNull);
      expect(controller.isMuted.value, isTrue);
      expect(controller.failure.value, isA<ConfigurationException>());

      // Leaving standalone controller closes its owned session and resets state.
      await controller.leave();
      await waitUntil(() => router.commands.any((c) => c['type'] == 'close'));

      expect(controller.voiceSession, isNull);
      expect(controller.failure.value, isNull);
      expect(
        controller.presence.value,
        const VoicePresence(agentState: AIVoiceAgentState.idle, statusLabel: ''),
      );

      // Disposing an active standalone controller tears down its session automatically.
      final active = AIVoiceController.standalone(agents: agents);
      await active.start();
      active.dispose();
      await waitUntil(() => router.commands.where((c) => c['type'] == 'close').length >= 2);
    });

    test(
      'attached session serializes leave before subsequent start and end() closes chat',
      () async {
        final chat = await agents.chat();
        // ignore: invalid_use_of_internal_member
        final controller = AIVoiceController.attached(openSession: () async => chat);
        addTearDown(controller.dispose);

        await controller.start();
        expect(router.voiceStartedIds, ['s1']);

        // Hold stopVoice behind a gate, trigger leave, and immediately call start again.
        final gate = router.stopVoiceGate = Completer<void>();
        final leaving = controller.leave();
        final restarting = controller.start();
        await pumpEventQueue();

        // Second startVoice must NOT fire until the in-flight leave completes.
        expect(router.voiceStartedIds, hasLength(1));

        gate.complete();
        await Future.wait([leaving, restarting]);
        router.stopVoiceGate = null;

        expect(router.voiceStoppedIds, ['s1']);
        expect(router.voiceStartedIds, ['s1', 's1']);
        // Leaving kept the underlying chat session connected.
        expect(chat.isConnected.value, isTrue);

        // Calling end() on an attached controller closes the underlying chat session.
        await controller.end();
        await waitUntil(() => router.commands.any((c) => c['type'] == 'close'));
        expect(chat.isConnected.value, isFalse);
      },
    );

    test(
      'maps AgentEventKind.error to ReportedException and auto-clears on heard/responding/spoke',
      () async {
        // With `customerId`, router HTTP/WS calls do not invoke `token`, so `token` is first
        // invoked by `VoiceSession.join()` — holding it keeps `voice.failure` null while bound.
        final videoTokenGate = Completer<String>();
        final keyed = StreamAgents(url: router.url, customerId: 'acme', apiKey: 'stream-key')
          ..setUser(const StreamUser(id: 'ada'), token: () => videoTokenGate.future);
        addTearDown(keyed.close);

        final chat = await keyed.chat();
        addTearDown(chat.close);

        // ignore: invalid_use_of_internal_member
        final controller = AIVoiceController.attached(openSession: () async => chat);
        addTearDown(controller.dispose);

        final starting = controller.start();
        await waitUntil(() => controller.voiceSession != null);
        expect(controller.failure.value, isNull);

        // Agent error event maps to ReportedException.
        router.latestSocket.send({
          'type': 'error',
          'code': 'rate_limited',
          'context': 'llm',
          'error': 'model overloaded',
        });
        await waitUntil(() => controller.failure.value is ReportedException);
        final reported = controller.failure.value! as ReportedException;
        expect(reported.code, 'rate_limited');
        expect(reported.context, 'llm');
        expect(reported.message, 'model overloaded');

        // `heard` clears the agent error.
        router.latestSocket.send({'type': 'heard', 'text': 'hello'});
        await waitUntil(() => controller.failure.value == null);

        // Another error cleared by `responding`.
        router.latestSocket.send({'type': 'error', 'context': 'stt', 'error': 'stt failed'});
        await waitUntil(() => controller.failure.value is ReportedException);
        router.latestSocket.send({'type': 'responding', 'turn_id': 't-clear'});
        await waitUntil(() => controller.failure.value == null);

        // Another error cleared by `spoke`.
        router.latestSocket.send({'type': 'error', 'context': 'tts', 'error': 'tts failed'});
        await waitUntil(() => controller.failure.value is ReportedException);
        router.latestSocket.send({'type': 'spoke', 'turn_id': 't-clear'});
        await waitUntil(() => controller.failure.value == null);

        await controller.leave();
        videoTokenGate.completeError(const HttpException('cancelled'));
        await starting;
      },
    );

    test(
      'tracks post-voice liveUITurn and handles tool approvals (approve, decline, failed)',
      () async {
        final tool = AgentTool(
          name: 'book_flight',
          description: 'Book a flight',
          approval: const ToolApproval(title: 'Book flight?'),
          run: (_) async => 'booked',
        );
        final chat = await agents.chat(SessionOptions(tools: [tool]));
        addTearDown(chat.close);

        // Emit a UI turn BEFORE voice starts.
        router.latestSocket
          ..send({'type': 'responding', 'turn_id': 'pre-voice-turn'})
          ..send({
            'type': 'ui_completed',
            'turn_id': 'pre-voice-turn',
            'format': 'openui',
            'content': 'root = Card("Before")',
          });
        await waitUntil(() => chat.turns.any((t) => t.id == 'pre-voice-turn' && t.ui != null));

        // ignore: invalid_use_of_internal_member
        final controller = AIVoiceController.attached(openSession: () async => chat);
        addTearDown(controller.dispose);

        await controller.start();
        expect(controller.liveUITurn.value, isNull);

        // Emit a new UI turn AFTER voice started.
        router.latestSocket
          ..send({'type': 'responding', 'turn_id': 'voice-turn-1'})
          ..send({
            'type': 'ui_completed',
            'turn_id': 'voice-turn-1',
            'format': 'openui',
            'content': 'root = Card("During voice")',
          });
        await waitUntil(() => controller.liveUITurn.value?.id == 'voice-turn-1');
        expect(controller.liveUITurn.value?.ui?.content, 'root = Card("During voice")');

        // First approval request -> approve.
        router.latestSocket.send({
          'type': 'tool_call',
          'id': 'call-approve',
          'name': 'book_flight',
          'arguments': '{}',
          'run': true,
        });
        await waitUntil(() => controller.pendingApproval.value?.id == 'call-approve');
        expect(controller.approvalState.value, const AIToolApprovalIdle());

        await controller.approve(controller.pendingApproval.value!);
        await waitUntil(
          () => router.commands.any(
            (c) => c['type'] == 'tool_approval' && c['tool_call_id'] == 'call-approve',
          ),
        );
        expect(controller.pendingApproval.value, isNull);
        expect(controller.approvalState.value, const AIToolApprovalIdle());

        // Second approval request -> decline with summary.
        router.latestSocket.send({
          'type': 'tool_call',
          'id': 'call-decline',
          'name': 'book_flight',
          'arguments': '{}',
          'run': true,
        });
        await waitUntil(() => controller.pendingApproval.value?.id == 'call-decline');

        await controller.decline(controller.pendingApproval.value!, summary: 'Too expensive');
        await waitUntil(
          () => router.commands.any(
            (c) =>
                c['type'] == 'tool_approval' &&
                c['tool_call_id'] == 'call-decline' &&
                c['allowed'] == false &&
                c['summary'] == 'Too expensive',
          ),
        );
        expect(controller.pendingApproval.value, isNull);

        // Third approval request while socket is dropped -> AIToolApprovalFailed.
        router.latestSocket.send({
          'type': 'tool_call',
          'id': 'call-fail',
          'name': 'book_flight',
          'arguments': '{}',
          'run': true,
        });
        await waitUntil(() => controller.pendingApproval.value?.id == 'call-fail');

        router.socketGate = Completer<void>();
        await router.latestSocket.drop();
        await waitUntil(() => !chat.isConnected.value);

        await controller.approve(controller.pendingApproval.value!);
        expect(
          controller.approvalState.value,
          isA<AIToolApprovalFailed>().having(
            (s) => s.decision,
            'decision',
            AIToolApprovalDecision.allowed,
          ),
        );

        router.socketGate!.complete();
        await controller.leave();
        expect(controller.liveUITurn.value, isNull);
      },
    );
  });
}
