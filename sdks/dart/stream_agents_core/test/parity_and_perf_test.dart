import 'dart:async';

import 'package:http/http.dart' as http;
import 'package:stream_agents_core/internal.dart';
import 'package:stream_agents_core/stream_agents_core.dart';
import 'package:stream_agents_core/src/generated/api.dart' as api;
import 'package:stream_agents_core/src/guests.dart';
import 'package:test/test.dart';

import 'support/fixtures.dart';
import 'support/router.dart';

AgentEvent _frame(String json) => AgentEvent.tryParse(json)!;

final class _ClosingClient extends http.BaseClient {
  bool closed = false;

  @override
  Future<http.StreamedResponse> send(http.BaseRequest request) async =>
      http.StreamedResponse(const Stream.empty(), 200);

  @override
  void close() {
    closed = true;
    super.close();
  }
}

void main() {
  test('ToolCallState deep equality, hashing, and non-JSON custom values', () {
    final shared = <String, Object?>{
      'nested': {
        'a': 1,
        'b': [2, 3],
      },
    };
    final first = ToolCallState(
      id: 'c1',
      tool: 'search',
      status: ToolCallStatus.success,
      custom: shared,
    );
    final sameRef = ToolCallState(
      id: 'c1',
      tool: 'search',
      status: ToolCallStatus.success,
      custom: shared,
    );
    final reordered = ToolCallState(
      id: 'c1',
      tool: 'search',
      status: ToolCallStatus.success,
      custom: {
        'nested': {
          'b': [2, 3],
          'a': 1,
        },
      },
    );
    final different = ToolCallState(
      id: 'c1',
      tool: 'search',
      status: ToolCallStatus.success,
      custom: {
        'nested': {
          'a': 1,
          'b': [2, 4],
        },
      },
    );

    expect(first, sameRef);
    expect(first.hashCode, sameRef.hashCode);
    expect(first, reordered);
    expect(first.hashCode, reordered.hashCode);
    expect(first, isNot(different));

    // Non-JSON values in custom compare and hash without throwing.
    final now = DateTime.utc(2026, 12, 4);
    final marker = Object();
    final a = ToolCallState(
      id: 'c1',
      tool: 'inspect',
      status: ToolCallStatus.inProgress,
      custom: {'when': now, 'marker': marker},
    );
    final b = ToolCallState(
      id: 'c1',
      tool: 'inspect',
      status: ToolCallStatus.inProgress,
      custom: {'marker': marker, 'when': now},
    );

    expect(a, b);
    expect(a.hashCode, b.hashCode);
    expect(a.toString(), contains('inspect'));
    expect(a.copyWith(progress: 'halfway').progress, 'halfway');
  });

  test(
    'Conversation fast-path equality, OpenUI patch cache, and LiveValueController dispatch',
    () async {
      // Identical fast-path, scalar inequality, and error event folding.
      final base = const Conversation().said('Hello', at: DateTime.utc(2026));
      expect(base == base, isTrue);
      expect(base.withState(ConversationState.listening), isNot(base));

      final failed = base.apply(
        _frame('{"type":"error","code":"rate_limited","context":"llm","error":"slow down"}'),
      );
      expect(failed, isNot(base));
      expect(failed.failure, isA<ReportedException>());
      final reported = failed.failure! as ReportedException;
      expect(reported.code, 'rate_limited');
      expect(reported.context, AgentErrorContext.llm);
      expect(reported.message, 'slow down');

      // Repeated OpenUI patch deltas against the same base merge without corrupting base.
      final t0 = DateTime.utc(2026, 12, 4, 10);
      var conversation = const Conversation()
          .apply(_frame('{"type":"responding","turn_id":"t1"}'), at: t0)
          .apply(
            _frame(
              '{"type":"ui_completed","turn_id":"t1","format":"openui","mode":"replace",'
              r'"content":"a = Text(\"One\")\nb = Text(\"Two\")\nc = Text(\"Three\")"}',
            ),
            at: t0,
          )
          .apply(_frame('{"type":"responded","turn_id":"t1","text":"Done"}'), at: t0);

      conversation = conversation
          .apply(_frame('{"type":"responding","turn_id":"t2"}'), at: t0)
          .apply(
            _frame(
              '{"type":"ui_delta","turn_id":"t2","format":"openui","mode":"patch",'
              r'"delta":"b = null\n"}',
            ),
            at: t0,
          );
      expect(conversation.turns.last.ui?.content, 'a = Text("One")\nc = Text("Three")');

      conversation = conversation.apply(
        _frame(
          '{"type":"ui_delta","turn_id":"t2","format":"openui","mode":"patch",'
          r'"delta":"a = Text(\"Updated\")\nd = Text(\"Four\")\n"}',
        ),
        at: t0,
      );
      expect(
        conversation.turns.last.ui?.content,
        'a = Text("Updated")\nc = Text("Three")\nd = Text("Four")',
      );
      expect(
        conversation.turns.first.ui?.content,
        'a = Text("One")\nb = Text("Two")\nc = Text("Three")',
      );

      // LiveValueController handles zero listeners and single listener cancelling mid-dispatch.
      final controller = LiveValueController(0);
      controller.value = 1;
      expect(controller.value, 1);

      final seen = <int>[];
      late StreamSubscription<int> sub;
      sub = controller.stream.listen((v) {
        seen.add(v);
        if (v == 2) {
          unawaited(sub.cancel());
        }
      });
      await pumpEventQueue();
      controller.value = 2;
      controller.value = 3;
      await pumpEventQueue();

      expect(seen, [1, 2]);
      controller.close();
    },
  );

  test('Guests renewal dedupe/eviction and StreamAgents constructor/dispose ownership', () async {
    api.GuestUser fakeGuest(String id, String token) => api.GuestUser(id: id, token: token);

    // Concurrent calls for the same secret are deduplicated.
    final dedupeGuests = Guests();
    var calls = 0;
    final gate = Completer<api.GuestUser>();
    final first = dedupeGuests.renewing('s1', () {
      calls++;
      return gate.future;
    });
    final second = dedupeGuests.renewing('s1', () {
      calls++;
      return gate.future;
    });
    gate.complete(fakeGuest('g1', 't1'));
    final results = await Future.wait([first, second]);
    expect(calls, 1);
    expect(results.map((g) => g.token), ['t1', 't1']);

    // Evicts older completed renewals once map exceeds cap while preserving in-flight entries.
    final guests = Guests();
    for (var i = 1; i <= 25; i++) {
      await guests.renewing('secret-$i', () async => fakeGuest('g', 'tok-$i'));
    }
    expect(guests.retainedRenewalCount, lessThanOrEqualTo(16));

    // A failed renewal is removed immediately so it can be retried.
    await expectLater(
      guests.renewing('flaky', () async => throw StateError('boom')),
      throwsStateError,
    );
    final retried = await guests.renewing('flaky', () async => fakeGuest('g', 'ok'));
    expect(retried.token, 'ok');

    // 20 concurrent in-flight renewals are not evicted before completing.
    final gates = [for (var i = 0; i < 20; i++) Completer<api.GuestUser>()];
    final futures = [
      for (var i = 0; i < 20; i++) guests.renewing('inflight-$i', () => gates[i].future),
    ];
    expect(guests.retainedRenewalCount, greaterThanOrEqualTo(20));
    for (var i = 0; i < 20; i++) {
      gates[i].complete(fakeGuest('g', 'in-$i'));
    }
    await Future.wait(futures);
    expect(guests.retainedRenewalCount, lessThanOrEqualTo(16));

    // StreamAgents constructor accepts user+token together and rejects passing only one.
    final agents = StreamAgents(
      apiKey: 'key',
      user: const StreamUser(id: 'ada', name: 'Ada'),
      token: () async => 'jwt',
    );
    addTearDown(agents.close);
    expect(agents.backend.user, const StreamUser(id: 'ada', name: 'Ada'));

    expect(
      () => StreamAgents(
        apiKey: 'key',
        user: const StreamUser(id: 'ada'),
      ),
      throwsArgumentError,
    );
    expect(() => StreamAgents(apiKey: 'key', token: () async => 'jwt'), throwsArgumentError);

    // dispose leaves an injected HTTP client open.
    final injected = _ClosingClient();
    final withInjected = StreamAgents(apiKey: 'key', httpClient: injected);
    await withInjected.dispose();
    expect(injected.closed, isFalse);
    injected.close();
  });

  test(
    'StreamAgents router parity: timezone, onToolError, typedWithPictures, getters, turnMessagesLive',
    () async {
      final router = await TestRouter.start();
      final agents = StreamAgents(
        url: router.url,
        customerId: 'acme',
        user: const StreamUser(id: 'ada'),
        token: () async => 'unused',
      );
      addTearDown(() async {
        await agents.dispose();
        await router.close();
      });

      var socketIndex = 0;

      // 1. defaultTimezone resolves when options.timezone is null, is skipped on explicit timezone,
      //    and swallows hook errors.
      router.answer('POST /v1/agents/sessions', Answer(201, sessionJson()));

      agents.defaultTimezone = () async => 'Europe/Amsterdam';
      final tz1 = await agents.chat();
      socketIndex++;
      expect((router.last('POST /v1/agents/sessions').json as Map)['timezone'], 'Europe/Amsterdam');
      await tz1.close();

      var tzCalled = false;
      agents.defaultTimezone = () async {
        tzCalled = true;
        return 'Europe/Amsterdam';
      };
      final tz2 = await agents.chat(const SessionOptions(timezone: 'America/Denver'));
      socketIndex++;
      expect(tzCalled, isFalse);
      expect((router.last('POST /v1/agents/sessions').json as Map)['timezone'], 'America/Denver');
      await tz2.close();

      agents.defaultTimezone = () async => throw StateError('no tz');
      final tz3 = await agents.chat();
      socketIndex++;
      expect(
        (router.last('POST /v1/agents/sessions').json as Map).containsKey('timezone'),
        isFalse,
      );
      await tz3.close();
      agents.defaultTimezone = null;

      // 2. onToolError formats failures, handles empty/throwing hooks, and clips oversized output.
      final failingTool = AgentTool(
        name: 'explode',
        description: 'Fails',
        run: (_) async => throw StateError('secret stack detail'),
      );
      final errSession = await agents.chat(SessionOptions(tools: [failingTool]));
      final errSocket = await router.socket(socketIndex++);

      agents.onToolError = (call, error) => 'friendly: ${call.name}';
      errSocket.send('{"type":"tool_call","id":"c1","name":"explode","arguments":"{}"}');
      expect(await errSocket.next(), {
        'type': 'tool_result',
        'tool_call_id': 'c1',
        'output': '',
        'error': 'friendly: explode',
      });

      agents.onToolError = (_, _) => '';
      errSocket.send('{"type":"tool_call","id":"c2","name":"explode","arguments":"{}"}');
      expect(await errSocket.next(), {
        'type': 'tool_result',
        'tool_call_id': 'c2',
        'output': '',
        'error': 'explode failed',
      });

      agents.onToolError = (_, _) => throw StateError('hook crashed');
      errSocket.send('{"type":"tool_call","id":"c3","name":"explode","arguments":"{}"}');
      expect(await errSocket.next(), {
        'type': 'tool_result',
        'tool_call_id': 'c3',
        'output': '',
        'error': 'explode failed',
      });

      agents.onToolError = (_, _) => 'x' * 1500;
      errSocket.send('{"type":"tool_call","id":"c4","name":"explode","arguments":"{}"}');
      final clipped = await errSocket.next();
      final err = clipped['error'] as String;
      expect(err.length, 1025);
      expect(err.endsWith('…'), isTrue);
      agents.onToolError = null;
      await errSession.close();

      // 3. AgentTool.typedWithPictures and AgentSession.addTool work end-to-end.
      router.answer('POST /v1/agents/sessions/s1/tools', const Answer(204));
      final picSession = await agents.chat();
      final picSocket = await router.socket(socketIndex++);

      final snapTool = AgentTool.typedWithPictures<String>(
        name: 'snap',
        description: 'Capture a photo',
        fromJson: (json) => json['label'] as String,
        run: (label) async => ToolOutput(
          text: 'captured $label',
          images: const [AgentImage('data:image/jpeg;base64,AAAA', detail: ImageDetail.low)],
        ),
      );
      await picSession.addTool(snapTool);
      expect(router.last('POST /v1/agents/sessions/s1/tools').json, {
        'tools': [
          {'name': 'snap', 'description': 'Capture a photo'},
        ],
      });
      picSocket.send(
        '{"type":"tool_call","id":"c1","name":"snap","arguments":"{\\"label\\":\\"desk\\"}"}',
      );
      expect(await picSocket.next(), {
        'type': 'tool_result',
        'tool_call_id': 'c1',
        'output': [
          {'type': 'text', 'text': 'captured desk'},
          {
            'type': 'image_url',
            'image_url': {'url': 'data:image/jpeg;base64,AAAA', 'detail': 'low'},
          },
        ],
        'error': '',
      });
      await picSession.close();

      // 4. AgentSession forwarding getters reflect initial session and updates.
      router
        ..answer(
          'POST /v1/agents/sessions',
          Answer(201, {
            ...sessionJson(conversationId: 'messaging:c1', callId: 'agent:s1'),
            'title': 'Initial',
            'incognito': true,
          }),
        )
        ..answer(
          'PATCH /v1/agents/sessions/s1',
          Answer(200, {
            ...sessionJson(conversationId: 'messaging:c1'),
            'title': 'Renamed',
            'incognito': true,
          }),
        );
      final getterSession = await agents.chat();
      socketIndex++;
      expect(getterSession.isIncognito, isTrue);
      expect(getterSession.isOnCall, isTrue);
      expect(getterSession.title, 'Initial');
      expect(getterSession.conversationId, 'messaging:c1');
      expect(getterSession.agent, 'docs');

      await getterSession.update(title: 'Renamed');
      expect(getterSession.title, 'Renamed');
      expect(getterSession.isOnCall, isFalse);
      await getterSession.close();

      // 5. turnMessagesLive reacts to conversation, approvals, and connection lifecycle.
      router
        ..answer('POST /v1/agents/sessions', Answer(201, sessionJson()))
        ..answer('POST /v1/agents/sessions/s1/responses', Answer(202, responseJson('r1')));
      final liveSession = await agents.chat(
        SessionOptions(
          tools: [
            AgentTool(
              name: 'lookup',
              description: 'Lookup',
              approval: const ToolApproval(title: 'Allow lookup?'),
              run: (_) async => 'found',
            ),
          ],
        ),
      );
      final liveSocket = await router.socket(socketIndex++);

      final snapshots = <List<TurnMessage>>[];
      final done = Completer<void>();
      final sub = liveSession.turnMessagesLive.stream.listen(snapshots.add, onDone: done.complete);
      await pumpEventQueue();
      expect(snapshots.last, isEmpty);

      await liveSession.responses.create('Hello');
      expect(liveSession.turnMessagesLive.value.map((m) => m.text), ['Hello']);
      expect(liveSession.turnMessagesLive.value, liveSession.turnMessages);

      liveSocket.send('{"type":"responding","turn_id":"t1"}');
      liveSocket.send('{"type":"response_delta","turn_id":"t1","text":"Hi there"}');
      await until(() => liveSession.turnMessagesLive.value.length == 2);
      expect(liveSession.turnMessagesLive.value.last.text, 'Hi there');
      expect(liveSession.turnMessagesLive.value.last.isGenerating, isTrue);

      liveSocket.send(
        '{"type":"tool_call.started","tool_call_id":"call_1","tool":"lookup","turn_id":"t1",'
        '"status":"waiting","started_at":"2026-12-04T10:00:00Z","duration_ms":0}',
      );
      liveSocket.send(
        '{"type":"tool_call","id":"call_1","name":"lookup","arguments":"{}","turn_id":"t1"}',
      );
      await until(() => liveSession.approvals.value.isNotEmpty);
      expect(
        liveSession.turnMessagesLive.value.last.steps.last.payload['status'],
        'awaiting_approval',
      );

      liveSession.decide('call_1', allowed: true);
      expect(liveSession.turnMessagesLive.value.last.steps.last.payload['status'], 'running');

      await liveSession.close();
      await done.future.timeout(const Duration(seconds: 2));
      expect(liveSession.turnMessagesLive.value.last.isGenerating, isFalse);
      await sub.cancel();
    },
  );

  group('Public model value semantics', () {
    final now = DateTime.utc(2026, 12, 4, 12);
    final later = DateTime.utc(2026, 12, 4, 13);

    test(
      'AgentErrorContext, AgentError, SessionOptions, SessionMemory, ForkOptions, GuestOptions, AgentImage',
      () {
        const contexts = <String>[
          AgentErrorContext.llm,
          AgentErrorContext.sts,
          AgentErrorContext.stt,
          AgentErrorContext.tts,
          AgentErrorContext.edge,
          AgentErrorContext.tool,
          AgentErrorContext.command,
          AgentErrorContext.compaction,
          AgentErrorContext.dispatch,
          AgentErrorContext.flow,
        ];
        expect(contexts, [
          'llm',
          'sts',
          'stt',
          'tts',
          'edge',
          'tool',
          'command',
          'compaction',
          'dispatch',
          'flow',
        ]);
        const unknown = AgentErrorContext('future_stage');
        expect(unknown, 'future_stage');

        final errEvent = _frame(
          '{"type":"error","code":"provider_down","context":"tts","error":"voice failed"}',
        );
        expect(
          errEvent.error,
          const AgentError(
            code: 'provider_down',
            context: AgentErrorContext.tts,
            message: 'voice failed',
          ),
        );
        expect(
          errEvent.error!.copyWith(context: AgentErrorContext.llm),
          const AgentError(
            code: 'provider_down',
            context: AgentErrorContext.llm,
            message: 'voice failed',
          ),
        );
        expect(errEvent.error.toString(), contains('provider_down'));
        expect(_frame('{"type":"error"}').error, const AgentError());
        expect(_frame('{"type":"responding","turn_id":"t1"}').error, isNull);

        const memory = SessionMemory(filter: {'env': 'prod'}, appId: 'app1');
        expect(memory, const SessionMemory(filter: {'env': 'prod'}, appId: 'app1'));
        expect(
          memory.hashCode,
          const SessionMemory(filter: {'env': 'prod'}, appId: 'app1').hashCode,
        );
        expect(memory.copyWith(appId: 'app2').appId, 'app2');
        expect(memory.toString(), contains('app1'));

        const opts = SessionOptions(
          id: 's1',
          agent: 'docs',
          title: 'Help',
          custom: {
            'k': [1, 2],
          },
          memory: memory,
          timezone: 'UTC',
        );
        final sameOpts = SessionOptions(
          id: 's1',
          agent: 'docs',
          title: 'Help',
          custom: {
            'k': [1, 2],
          },
          memory: const SessionMemory(filter: {'env': 'prod'}, appId: 'app1'),
          timezone: 'UTC',
        );
        expect(opts, sameOpts);
        expect(opts.hashCode, sameOpts.hashCode);
        expect(opts.copyWith(title: 'Updated').title, 'Updated');
        expect(opts.toString(), contains('docs'));

        const fork = ForkOptions(responseId: 'r1', title: 'Branch', custom: {'a': 1});
        expect(fork, const ForkOptions(responseId: 'r1', title: 'Branch', custom: {'a': 1}));
        expect(
          fork.hashCode,
          const ForkOptions(responseId: 'r1', title: 'Branch', custom: {'a': 1}).hashCode,
        );
        expect(fork.copyWith(title: 'Branch 2').title, 'Branch 2');
        expect(fork.toString(), contains('Branch'));

        const guestOpts = GuestOptions(name: 'Ada', custom: {'tier': 'free'}, fresh: true);
        expect(guestOpts, const GuestOptions(name: 'Ada', custom: {'tier': 'free'}, fresh: true));
        expect(
          guestOpts.hashCode,
          const GuestOptions(name: 'Ada', custom: {'tier': 'free'}, fresh: true).hashCode,
        );
        expect(guestOpts.copyWith(fresh: false).fresh, isFalse);
        expect(guestOpts.toString(), contains('Ada'));

        const image = AgentImage('https://example.com/a.png', detail: ImageDetail.high);
        expect(image, const AgentImage('https://example.com/a.png', detail: ImageDetail.high));
        expect(
          image.hashCode,
          const AgentImage('https://example.com/a.png', detail: ImageDetail.high).hashCode,
        );
        expect(image.copyWith(detail: ImageDetail.low).detail, ImageDetail.low);
        expect(image.toString(), contains('https://example.com/a.png'));
      },
    );

    test('Tool, Connector, Response, Search, ScheduledTask, and Session models', () {
      const output = ToolOutput(text: 'ok', images: [AgentImage('https://example.com/a.png')]);
      expect(
        output,
        const ToolOutput(text: 'ok', images: [AgentImage('https://example.com/a.png')]),
      );
      expect(
        output.hashCode,
        const ToolOutput(text: 'ok', images: [AgentImage('https://example.com/a.png')]).hashCode,
      );
      expect(output.copyWith(text: 'done').text, 'done');
      expect(output.toString(), contains('ok'));

      const approval = ToolApproval(title: 'Proceed?', allowTitle: 'Yes', declineTitle: 'No');
      expect(
        approval,
        const ToolApproval(title: 'Proceed?', allowTitle: 'Yes', declineTitle: 'No'),
      );
      expect(
        approval.hashCode,
        const ToolApproval(title: 'Proceed?', allowTitle: 'Yes', declineTitle: 'No').hashCode,
      );
      expect(approval.copyWith(message: 'Details').message, 'Details');
      expect(approval.toString(), contains('Proceed?'));

      const shown = ShownToolCall(
        id: 'c1',
        name: 'refund',
        arguments: '{"amount":5}',
        writtenBy: 'agent-1',
        targetUserId: 'ada',
      );
      expect(
        shown,
        const ShownToolCall(
          id: 'c1',
          name: 'refund',
          arguments: '{"amount":5}',
          writtenBy: 'agent-1',
          targetUserId: 'ada',
        ),
      );
      expect(shown.copyWith(targetUserId: 'bob').targetUserId, 'bob');
      expect(shown.toString(), contains('refund'));

      const call = ToolCall(id: 'c1', name: 'weather', arguments: '{"city":"Lisbon"}');
      expect(call, const ToolCall(id: 'c1', name: 'weather', arguments: '{"city":"Lisbon"}'));
      expect(
        call.hashCode,
        const ToolCall(id: 'c1', name: 'weather', arguments: '{"city":"Lisbon"}').hashCode,
      );
      expect(call.copyWith(approved: true).approved, isTrue);
      expect(call.toString(), contains('weather'));

      final scope = ConnectorScopeRequired(
        name: 'github',
        connectorId: 'gh',
        connectionId: 'conn1',
        scopes: const ['repo', 'read:user'],
        authorizationId: 'auth1',
        launchUrl: 'https://example.com/auth',
        handoffToken: 'super-secret-token',
        expiresAt: later,
      );
      final sameScope = ConnectorScopeRequired(
        name: 'github',
        connectorId: 'gh',
        connectionId: 'conn1',
        scopes: ['repo', 'read:user'],
        authorizationId: 'auth1',
        launchUrl: 'https://example.com/auth',
        handoffToken: 'super-secret-token',
        expiresAt: later,
      );
      expect(scope, sameScope);
      expect(scope.hashCode, sameScope.hashCode);
      expect(scope.copyWith(name: 'gh-work').name, 'gh-work');
      expect(scope.toString(), isNot(contains('super-secret-token')));
      expect(scope.toString(), contains('[redacted]'));

      final item = ResponseItem(
        responseId: 'r1',
        ordinal: 2,
        at: now,
        kind: ResponseItemKind.toolCall,
        toolName: 'weather',
        payload: const {'city': 'Lisbon'},
      );
      final sameItem = ResponseItem(
        responseId: 'r1',
        ordinal: 2,
        at: now,
        kind: ResponseItemKind.toolCall,
        toolName: 'weather',
        payload: {'city': 'Lisbon'},
      );
      expect(item, sameItem);
      expect(item.hashCode, sameItem.hashCode);
      expect(item.copyWith(ordinal: 3).ordinal, 3);
      expect(item.toString(), contains('r1#2'));

      const hit = SearchHit(url: 'https://example.com', title: 'Example', text: 'Body', score: 0.9);
      expect(
        hit,
        const SearchHit(url: 'https://example.com', title: 'Example', text: 'Body', score: 0.9),
      );
      expect(hit.copyWith(score: 0.5).score, 0.5);
      expect(hit.toString(), contains('https://example.com'));

      const answer = SearchAnswer(
        provider: 'exa',
        model: 'exa-fast',
        answer: 'Yes.',
        results: [hit],
      );
      expect(
        answer,
        const SearchAnswer(provider: 'exa', model: 'exa-fast', answer: 'Yes.', results: [hit]),
      );
      expect(answer.copyWith(answer: 'No.').answer, 'No.');
      expect(answer.toString(), contains('exa'));

      const query = ScheduledTaskQuery(state: ScheduledTaskState.active, configId: 'c1', limit: 10);
      expect(
        query,
        const ScheduledTaskQuery(state: ScheduledTaskState.active, configId: 'c1', limit: 10),
      );
      expect(query.copyWith(limit: 20).limit, 20);
      expect(query.toString(), contains('active'));

      final task = ScheduledTask(
        id: 't1',
        createdAt: now,
        updatedAt: later,
        state: ScheduledTaskState.active,
        createdBy: ScheduledTaskCreatedBy.agent,
        title: 'Water plants',
        custom: const {'plant': 'fern'},
      );
      expect(task.copyWith(title: 'Feed cat').title, 'Feed cat');
      expect(task.copyWith(state: ScheduledTaskState.paused).state, ScheduledTaskState.paused);

      final session = Session(
        id: 's1',
        createdAt: now,
        modality: SessionModality.text,
        title: 'Chat',
        custom: const {'a': 1},
      );
      expect(session.copyWith(title: 'Renamed').title, 'Renamed');
      expect(session.copyWith(state: SessionState.ended).state, SessionState.ended);

      final response = AgentResponse(
        id: 'r1',
        sessionId: 's1',
        createdAt: now,
        status: AgentResponseStatus.completed,
        said: 'Hi',
      );
      expect(response.copyWith(status: AgentResponseStatus.failed, error: 'oops').error, 'oops');
    });
  });
}
