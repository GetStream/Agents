import 'dart:async';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents/src/chat/chat.dart';
import 'package:stream_agents/src/state/state.dart';
import 'package:stream_agents_core/stream_agents_core.dart';
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';

import '../support/fake_router.dart';

AgentMessage _makePreviewMessage({
  required String id,
  required bool isAgent,
  required String text,
}) {
  final turn = Turn(
    id: id,
    speaker: isAgent ? Speaker.agent : const ParticipantSpeaker(),
    text: text,
    at: DateTime.utc(2026, 1, 1, 12, 0),
    isDone: true,
  );
  final turnMessage = TurnMessage.messages(
    Conversation(turns: [turn]),
    userId: 'ada',
    isConnected: false,
  ).single;
  // ignore: invalid_use_of_internal_member
  return AgentMessage.fromTurn(turnMessage);
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  HttpOverrides.global = null;

  test('isOfflineError and userFacingErrorMessage classify network and router failures', () {
    // Offline exception types.
    expect(isOfflineError(const TransportException('failed host lookup')), isTrue);
    expect(isOfflineError(const SocketClosedException(1006, 'connection dropped')), isTrue);
    expect(isOfflineError(TimeoutException('timed out')), isTrue);

    // Offline message hints on generic errors.
    for (final phrase in [
      'Unable to resolve host "api.example.com"',
      'Failed host lookup: example.com',
      'Network is unreachable',
      'Connection refused',
      'Connection reset by peer',
      'Connection aborted',
      'SocketException: OS Error',
      'No internet connection',
      'Device is offline',
      'Request timed out',
      'could not get through',
    ]) {
      expect(isOfflineError(Exception(phrase)), isTrue, reason: phrase);
    }

    // Non-offline errors (including HTTP responses from the router).
    expect(isOfflineError(null), isFalse);
    expect(isOfflineError(const RouterException(404, 'no such session')), isFalse);
    expect(isOfflineError(const RouterException(500, 'internal server error')), isFalse);
    expect(isOfflineError(const RouterException(503, 'agent offline')), isFalse);
    expect(isOfflineError(const ConfigurationException('no user set')), isFalse);
    expect(isOfflineError(ReportedException(message: 'Rate limited')), isFalse);
    expect(isOfflineError(StateError('unexpected internal state')), isFalse);

    // User-facing error formatting avoids raw socket/stack traces.
    const offlineCopy = "You're offline. Check your internet connection and try again.";
    const fallbackCopy = "Couldn't connect to the agent.";

    expect(
      userFacingErrorMessage(const TransportException('SocketException: Failed host lookup')),
      offlineCopy,
    );
    expect(
      userFacingErrorMessage(const RouterException(500, 'internal'), isOffline: true),
      offlineCopy,
    );
    expect(
      userFacingErrorMessage(const RouterException(404, 'no such session')),
      'the router answered 404: no such session',
    );
    expect(
      userFacingErrorMessage(ReportedException(message: 'Model overloaded')),
      'Model overloaded',
    );
    expect(userFacingErrorMessage(StateError('raw trace details')), fallbackCopy);
    expect(userFacingErrorMessage(null), fallbackCopy);
  });

  test('AgentToolCallUIState, humanizeToolName, and formatToolCallDuration', () {
    expect(humanizeToolName('get_weather'), 'Get weather');
    expect(humanizeToolName('searchPortfolio'), 'Search portfolio');
    expect(humanizeToolName('fetch-user-profile'), 'Fetch user profile');
    expect(humanizeToolName('getHTTPResponse'), 'Get http response');
    expect(humanizeToolName(''), '');

    // Running duration formatting uses smooth tenths and minute format.
    expect(formatToolCallDuration(const Duration(milliseconds: 42), isRunning: true), '0.0s');
    expect(formatToolCallDuration(const Duration(milliseconds: 400), isRunning: true), '0.4s');
    expect(formatToolCallDuration(const Duration(milliseconds: 2750), isRunning: true), '2.7s');
    expect(formatToolCallDuration(const Duration(seconds: 64), isRunning: true), '1m 04s');

    // Finished duration formatting uses ms under 100ms, tenths under 1m, and m ss above.
    expect(formatToolCallDuration(const Duration(milliseconds: 42)), '42ms');
    expect(formatToolCallDuration(const Duration(milliseconds: 99)), '99ms');
    expect(formatToolCallDuration(const Duration(milliseconds: 100)), '0.1s');
    expect(formatToolCallDuration(const Duration(milliseconds: 800)), '0.8s');
    expect(formatToolCallDuration(const Duration(milliseconds: 2500)), '2.5s');
    expect(formatToolCallDuration(const Duration(milliseconds: 59960)), '1m 00s');
    expect(formatToolCallDuration(const Duration(seconds: 64)), '1m 04s');
    expect(formatToolCallDuration(const Duration(milliseconds: -5)), '0ms');

    final startedAt = DateTime.utc(2026, 1, 1, 12, 0, 0);
    final running = AgentToolCallUIState(
      id: 'tc-1',
      name: 'get_weather',
      status: AgentToolCallUIStatus.running,
      startedAt: startedAt,
      duration: const Duration(milliseconds: 500),
    );
    expect(running.title, 'Get weather');
    expect(running.isRunning, isTrue);
    expect(
      running.elapsedAt(startedAt.add(const Duration(milliseconds: 200))),
      const Duration(milliseconds: 500),
    );
    expect(
      running.elapsedAt(startedAt.add(const Duration(milliseconds: 1400))),
      const Duration(milliseconds: 1400),
    );

    final awaiting = running.copyWith(status: AgentToolCallUIStatus.awaitingApproval);
    expect(awaiting.isRunning, isTrue);
    expect(running.copyWith(status: AgentToolCallUIStatus.awaitingAuthorization).isRunning, isTrue);

    final completed = running.copyWith(
      title: 'Checking forecast',
      status: AgentToolCallUIStatus.completed,
      detail: 'Sunny, 22C',
      duration: const Duration(milliseconds: 650),
    );
    expect(completed.title, 'Checking forecast');
    expect(completed.isRunning, isFalse);
    expect(
      completed.elapsedAt(startedAt.add(const Duration(seconds: 30))),
      const Duration(milliseconds: 650),
    );
    expect(completed, equals(completed.copyWith()));
    expect(completed.hashCode, equals(completed.copyWith().hashCode));
  });

  test(
    'AISessionController.preview supports seeded messages/onSend and live controller tracks tool calls',
    () async {
      final t0 = DateTime.utc(2026, 1, 1, 12, 0, 0);
      final seeded = [
        _makePreviewMessage(id: 'm-1', isAgent: false, text: 'Hello agent'),
        _makePreviewMessage(id: 'm-2', isAgent: true, text: 'Hi! How can I help?'),
      ];
      final previewTool = AgentToolCallUIState(
        id: 'preview-tc-1',
        name: 'search_docs',
        status: AgentToolCallUIStatus.running,
        startedAt: t0,
      );

      final preview = AISessionController.preview(
        messages: seeded,
        onSend: (text) async => 'Echo: $text',
        isOffline: true,
        error: const TransportException('no internet'),
        activeToolCalls: [previewTool],
      );

      // Seeded messages, tool calls, and offline state are ready synchronously on frame 1.
      expect(preview.conversation.messages.map((m) => m.text), [
        'Hello agent',
        'Hi! How can I help?',
      ]);
      expect(preview.activeToolCalls.value, [previewTool]);
      expect(preview.toolCallStartTimes.value['preview-tc-1'], t0);
      expect(preview.isOffline.value, isTrue);
      expect(preview.error.value, isA<TransportException>());
      expect(preview.canSend, isTrue);

      // open() in preview mode fails cleanly with cancellation without network I/O.
      await expectLater(preview.open(), throwsA(isA<AIConversationCancelledException>()));

      // retryOpen() clears error and offline state cleanly.
      await preview.retryOpen();
      expect(preview.error.value, isNull);
      expect(preview.isOffline.value, isFalse);
      expect(preview.isConnected.value, isTrue);

      // Interactive send appends user message + onSend assistant reply.
      await preview.send('Check weather');
      expect(preview.conversation.messages.map((m) => m.text), [
        'Hello agent',
        'Hi! How can I help?',
        'Check weather',
        'Echo: Check weather',
      ]);
      expect(preview.conversation.status, AIConversationStatus.ready);

      // sendUIAction forwards cleanly in preview mode.
      await preview.sendUIAction(
        const AIUIAction(
          messageId: 'm-2',
          format: AIUIFormat.openUI,
          name: 'select',
          label: 'Select Tokyo',
          payload: {'city': 'Tokyo'},
        ),
      );
      expect(preview.conversation.messages.last.text, 'Echo: Select Tokyo');

      await preview.stop();
      await preview.close();
      expect(preview.canSend, isFalse);
      expect(preview.isConnected.value, isFalse);
      expect(preview.activeToolCalls.value, isEmpty);
      preview.dispose();

      // Live AISessionController tracks activeToolCalls & preserves toolCallStartTimes across
      // tool_call.started -> tool_call.progress -> tool_call.finished.
      final router = await FakeTestRouter.start();
      final agents = StreamAgents(url: router.url, customerId: 'acme')
        ..setUser(const StreamUser(id: 'ada'), token: () async => 'token');
      addTearDown(() async {
        agents.close();
        await router.close();
      });

      final live = AISessionController(agents: agents);
      await live.open();

      router.latestSocket
        ..send({'type': 'responding', 'turn_id': 't-live'})
        ..send({
          'type': 'tool_call.started',
          'turn_id': 't-live',
          'tool_call_id': 'tc-live-1',
          'tool': 'get_weather',
          'status': 'in_progress',
          'started_at': '2026-01-01T12:00:00Z',
        });

      await waitUntil(() => live.activeToolCalls.value.length == 1);
      final startedCall = live.activeToolCalls.value.single;
      expect(startedCall.id, 'tc-live-1');
      expect(startedCall.title, 'Get weather');
      expect(startedCall.status, AgentToolCallUIStatus.running);
      final firstSeenStart = live.toolCallStartTimes.value['tc-live-1'];
      expect(firstSeenStart, DateTime.utc(2026, 1, 1, 12, 0, 0));

      router.latestSocket.send({
        'type': 'tool_call.progress',
        'turn_id': 't-live',
        'tool_call_id': 'tc-live-1',
        'tool': 'get_weather',
        'status': 'in_progress',
        'progress': 'Fetching forecast...',
      });
      await waitUntil(() => live.activeToolCalls.value.single.detail == 'Fetching forecast...');
      expect(live.toolCallStartTimes.value['tc-live-1'], firstSeenStart);

      router.latestSocket.send({
        'type': 'tool_call.finished',
        'turn_id': 't-live',
        'tool_call_id': 'tc-live-1',
        'tool': 'get_weather',
        'status': 'success',
        'duration_ms': 420,
      });
      await waitUntil(
        () => live.activeToolCalls.value.single.status == AgentToolCallUIStatus.completed,
      );
      final finishedCall = live.activeToolCalls.value.single;
      expect(finishedCall.duration, const Duration(milliseconds: 420));
      expect(finishedCall.startedAt, firstSeenStart);
      expect(live.toolCallStartTimes.value['tc-live-1'], firstSeenStart);

      await live.close();
      live.dispose();
    },
  );
}
