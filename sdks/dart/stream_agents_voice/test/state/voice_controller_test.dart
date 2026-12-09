import 'dart:async';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_ui/stream_agents_ui.dart';
import 'package:stream_agents_voice/src/rtc/rtc.dart';
import 'package:stream_agents_voice/src/state/state.dart';

import '../support/fake_router.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  HttpOverrides.global = null;

  group('VoiceController', () {
    late VoiceTestRouter router;
    late StreamAgents agents;

    setUp(() async {
      router = await VoiceTestRouter.start();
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
      final failing = VoiceController.standalone(agents: agents);
      addTearDown(failing.dispose);

      await failing.start();

      expect(failing.isStarting.value, isFalse);
      expect(failing.failure.value, isA<RouterException>());
      expect(
        failing.presence.value,
        const VoicePresence(agentState: VoiceAgentState.idle, statusLabel: ''),
      );

      router.failCreate = false;

      // Standalone start preserves pre-start mute, captures join config failure, and leave closes.
      final controller = VoiceController.standalone(agents: agents, agent: 'voice-agent');
      addTearDown(controller.dispose);

      expect(
        controller.presence.value,
        const VoicePresence(agentState: VoiceAgentState.idle, statusLabel: ''),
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
        const VoicePresence(agentState: VoiceAgentState.idle, statusLabel: ''),
      );

      // Disposing an active standalone controller tears down its session automatically.
      final active = VoiceController.standalone(agents: agents);
      await active.start();
      active.dispose();
      await waitUntil(() => router.commands.where((c) => c['type'] == 'close').length >= 2);
    });

    test(
      'attached session serializes leave before subsequent start and end() closes chat',
      () async {
        final chat = await agents.chat();
        final controller = VoiceController.attached(openSession: () async => chat);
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

    test('leaving after voice stopped on another device does not stop voice again', () async {
      final chat = await agents.chat();
      final controller = VoiceController.attached(openSession: () async => chat);
      addTearDown(controller.dispose);
      await controller.start();
      await waitUntil(() => router.sockets.isNotEmpty);

      // Stopping it again would end a call started since on that device.
      router.latestSocket.send({'type': 'joined', 'at': '2026-12-04T10:00:00Z', 'on_call': false});
      await waitUntil(() => !chat.isOnCall);
      await controller.leave();

      expect(router.voiceStoppedIds, isEmpty);
      expect(chat.isConnected.value, isTrue);
    });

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

        final controller = VoiceController.attached(openSession: () async => chat);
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

        // Emit a UI turn and a tool call BEFORE voice starts.
        router.latestSocket
          ..send({'type': 'responding', 'turn_id': 'pre-voice-turn'})
          ..send({
            'type': 'tool_call.started',
            'turn_id': 'pre-voice-turn',
            'tool_call_id': 'pre-voice-call',
            'tool': 'lookup_order',
            'status': 'in_progress',
          })
          ..send({
            'type': 'ui_completed',
            'turn_id': 'pre-voice-turn',
            'format': 'openui',
            'content': 'root = Card("Before")',
          });
        await waitUntil(() => chat.turns.any((t) => t.id == 'pre-voice-turn' && t.ui != null));

        final controller = VoiceController.attached(openSession: () async => chat);
        addTearDown(controller.dispose);

        await controller.start();
        expect(controller.liveUITurn.value, isNull);
        // The chat's call before the call is not the call's.
        expect(controller.toolCalls.value, isEmpty);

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
        router.latestSocket.send({
          'type': 'tool_call.started',
          'turn_id': 'voice-turn-1',
          'tool_call_id': 'voice-call',
          'tool': 'get_weather',
          'status': 'in_progress',
        });
        await waitUntil(() => controller.toolCalls.value.isNotEmpty);
        expect(controller.toolCalls.value.map((call) => call.id), ['voice-call']);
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
        expect(controller.toolCalls.value, isNotEmpty);
        await controller.leave();
        expect(controller.liveUITurn.value, isNull);
        expect(controller.toolCalls.value, isEmpty);
      },
    );

    test(
      'VoiceController.preview updates state and approvals interactively with zero network I/O',
      () async {
        final initial = VoiceController.preview(
          isJoined: true,
          caption: const VoiceCaption(text: 'Hello from preview', isUser: false),
          isMuted: true,
          failure: const TransportException('offline'),
        );
        addTearDown(initial.dispose);

        expect(initial.isJoined.value, isTrue);
        expect(initial.presence.value.agentState, VoiceAgentState.speaking);
        expect(initial.caption.value?.text, 'Hello from preview');
        expect(initial.isMuted.value, isTrue);
        expect(initial.failure.value, isA<TransportException>());

        // start() transitions to joined + listening and clears failure.
        await initial.start(camera: true, facing: CameraFacing.front);
        expect(initial.isStarting.value, isFalse);
        expect(initial.isJoined.value, isTrue);
        expect(initial.presence.value.agentState, VoiceAgentState.listening);
        expect(initial.failure.value, isNull);
        expect(initial.isCameraEnabled.value, isTrue);
        expect(initial.cameraFacing.value, CameraFacing.front);

        // Local media controls update directly in memory.
        await initial.toggleMute();
        expect(initial.isMuted.value, isFalse);
        await initial.setMuted(true);
        expect(initial.isMuted.value, isTrue);

        await initial.switchCamera();
        expect(initial.cameraFacing.value, CameraFacing.back);
        await initial.setCameraFacing(CameraFacing.front);
        expect(initial.cameraFacing.value, CameraFacing.front);

        await initial.toggleCamera();
        expect(initial.isCameraEnabled.value, isFalse);
        await initial.setCameraEnabled(true, facing: CameraFacing.back);
        expect(initial.isCameraEnabled.value, isTrue);
        expect(initial.cameraFacing.value, CameraFacing.back);

        await initial.setSpeakerEnabled(false);

        // leave() resets to idle and clears joined/camera/caption state.
        await initial.leave();
        expect(initial.isJoined.value, isFalse);
        expect(initial.isCameraEnabled.value, isFalse);
        expect(initial.caption.value, isNull);
        expect(initial.presence.value.agentState, VoiceAgentState.idle);

        // end() also resets cleanly after re-starting.
        await initial.start();
        expect(initial.isJoined.value, isTrue);
        await initial.end();
        expect(initial.isJoined.value, isFalse);
        expect(initial.presence.value.agentState, VoiceAgentState.idle);

        // Preview approve/decline clears pendingApproval with zero router commands.
        final approvalTool = AgentTool(
          name: 'send_email',
          description: 'Send email',
          approval: const ToolApproval(title: 'Send email?'),
          run: (_) async => 'ok',
        );
        final live = AgentSessionController(
          agents: agents,
          options: SessionOptions(tools: [approvalTool]),
        );
        await live.open();
        router.latestSocket.send({
          'type': 'tool_call',
          'id': 'call-approval-preview',
          'name': 'send_email',
          'arguments': '{}',
          'run': true,
        });
        await waitUntil(() => live.pendingApprovals.value.isNotEmpty);
        final request = live.pendingApprovals.value.single;
        final commandsBefore = router.commands.length;

        final voicePreviewApprove = VoiceController.preview(pendingApproval: request);
        addTearDown(voicePreviewApprove.dispose);
        expect(voicePreviewApprove.pendingApproval.value, same(request));
        await voicePreviewApprove.approve(request);
        expect(voicePreviewApprove.pendingApproval.value, isNull);
        expect(voicePreviewApprove.approvalState.value, const AIToolApprovalIdle());

        final voicePreviewDecline = VoiceController.preview(pendingApproval: request);
        addTearDown(voicePreviewDecline.dispose);
        await voicePreviewDecline.decline(request, summary: 'Not now');
        expect(voicePreviewDecline.pendingApproval.value, isNull);
        expect(router.commands.length, commandsBefore);

        await live.close();
        live.dispose();
      },
    );

    test(
      'AgentSessionVoice lazily attaches session.voice, awaits voice.leave before close, and disposes '
      'safely during active or starting calls',
      () async {
        // 1. Lazy creation, identity caching, openAndMarkUsed, and chat-to-voice handoff.
        final handoff = AgentSessionController(agents: agents, lazy: true);
        final voice = handoff.voice;
        expect(handoff.voice, same(voice));

        await voice.start();
        expect(handoff.session, isNotNull);
        expect(handoff.activeSessionId.value, 's1');
        expect(router.voiceStartedIds, ['s1']);
        expect(handoff.isConnected.value, isTrue);

        // Leaving voice calls stopVoice while keeping the chat session open and connected.
        await voice.leave();
        expect(router.voiceStoppedIds, ['s1']);
        expect(handoff.isConnected.value, isTrue);

        // 2. Calling session.close() while voice is active awaits voice.leave() BEFORE closing
        //    the AgentSession.
        await voice.start();
        expect(router.voiceStartedIds, ['s1', 's1']);

        final closeOrderGate = router.stopVoiceGate = Completer<void>();
        final closing = handoff.close();
        await waitUntil(
          () => router.arrived.where((r) => r == 'DELETE /v1/agents/sessions/s1/voice').length == 2,
        );
        // AgentSession close command must NOT be sent until stopVoice finishes.
        expect(router.commands.where((c) => c['type'] == 'close'), isEmpty);

        closeOrderGate.complete();
        await closing;
        router.stopVoiceGate = null;

        await waitUntil(() => router.commands.where((c) => c['type'] == 'close').length == 1);
        expect(router.voiceStoppedIds, ['s1', 's1']);
        handoff.dispose();
        // Used via voice, so never deleted as empty chat.
        expect(router.deletedIds, isEmpty);
        // Accessing session.voice after dispose returns the already-created cached instance.
        expect(handoff.voice, same(voice));

        // 3. Accessing session.voice for the first time AFTER session.dispose() throws StateError.
        final untouched = AgentSessionController(agents: agents, autoOpen: false);
        untouched.dispose();
        expect(() => untouched.voice, throwsStateError);

        // 4. Direct session.dispose() (without prior session.close()) while voice is active
        //    tears down cleanly without "used after dispose" errors and leaves voice before closing.
        final directDisposeActive = AgentSessionController(agents: agents, lazy: true);
        await directDisposeActive.voice.start();
        expect(router.voiceStartedIds, contains('s2'));

        final disposeGate = router.stopVoiceGate = Completer<void>();
        directDisposeActive.dispose();
        await waitUntil(() => router.arrived.contains('DELETE /v1/agents/sessions/s2/voice'));
        expect(router.commands.where((c) => c['type'] == 'close').length, 1);

        disposeGate.complete();
        router.stopVoiceGate = null;
        await waitUntil(() => router.voiceStoppedIds.contains('s2'));
        await waitUntil(() => router.commands.where((c) => c['type'] == 'close').length == 2);

        // 5. Direct session.dispose() while voice is still starting (in-flight startVoice)
        //    aborts cleanly without crashing or leaking.
        final directDisposeStarting = AgentSessionController(agents: agents, lazy: true);
        final startGate = router.startVoiceGate = Completer<void>();
        final starting = directDisposeStarting.voice.start();
        await waitUntil(() => router.arrived.contains('POST /v1/agents/sessions/s3/voice'));

        directDisposeStarting.dispose();
        startGate.complete();
        router.startVoiceGate = null;
        await starting;
        await waitUntil(() => router.voiceStoppedIds.contains('s3'));
        await waitUntil(() => router.commands.where((c) => c['type'] == 'close').length == 3);
        // Cancelling during in-flight startVoice must issue exactly one DELETE /voice.
        expect(router.voiceStoppedIds.where((id) => id == 's3'), hasLength(1));

        // 6. Manual voice.dispose() while active still delays a subsequent session.close() until
        //    voice stop finishes.
        final manualVoiceDispose = AgentSessionController(agents: agents, lazy: true);
        await manualVoiceDispose.voice.start();
        expect(router.voiceStartedIds, contains('s4'));

        final manualGate = router.stopVoiceGate = Completer<void>();
        manualVoiceDispose.voice.dispose();
        await waitUntil(() => router.arrived.contains('DELETE /v1/agents/sessions/s4/voice'));
        final closingAfterVoiceDispose = manualVoiceDispose.close();
        await pumpEventQueue();
        expect(router.commands.where((c) => c['type'] == 'close').length, 3);

        manualGate.complete();
        router.stopVoiceGate = null;
        await closingAfterVoiceDispose;
        manualVoiceDispose.dispose();
        await waitUntil(() => router.commands.where((c) => c['type'] == 'close').length == 4);

        // 7. Preview session returns a cached preview voice controller and handles close + direct
        //    dispose cleanly without crashing.
        final previewSession = AgentSessionController.preview();
        final previewVoice = previewSession.voice;
        expect(previewSession.voice, same(previewVoice));
        await previewVoice.start();
        expect(previewVoice.isJoined.value, isTrue);
        await previewSession.close();
        expect(previewVoice.isJoined.value, isFalse);
        previewSession.dispose();

        final previewDirectDispose = AgentSessionController.preview();
        await previewDirectDispose.voice.start();
        expect(previewDirectDispose.voice.isJoined.value, isTrue);
        previewDirectDispose.dispose();

        // 8. Closing an idle session whose .voice getter was accessed (never started) succeeds.
        final idleSession = AgentSessionController(agents: agents, autoOpen: false);
        expect(idleSession.voice.isJoined.value, isFalse);
        await idleSession.close();
        idleSession.dispose();
      },
    );
  });
}
