import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:fake_async/fake_async.dart';
import 'package:http/http.dart' as http;
import 'package:stream_agents_core/internal.dart';
import 'package:stream_agents_core/src/agent_session.dart' show Reconnection, routerHangsUpTimeout;
import 'package:stream_agents_core/src/backend.dart' show streamClient;
import 'package:stream_agents_core/src/generated/api.dart' as api;
import 'package:stream_agents_core/src/recovery.dart' show handoverWindow;
import 'package:stream_agents_core/src/socket.dart' show shortestHealthcheckInterval;
import 'package:stream_agents_core/src/wire.dart';
import 'package:stream_agents_core/stream_agents_core.dart';
import 'package:test/test.dart';

import 'support/fixtures.dart';
import 'support/router.dart';

/// Runs [body] against an isolated [TestRouter] and [StreamAgents], closing both afterwards.
Future<T> _withRouter<T>(
  Future<T> Function(TestRouter router, StreamAgents agents) body, {
  Map<String, Object?>? session,
}) async {
  final router = await TestRouter.start();
  router.answer('POST /v1/agents/sessions', Answer(201, session ?? sessionJson()));
  final agents = StreamAgents(url: router.url, customerId: 'acme');
  try {
    return await body(router, agents);
  } finally {
    agents.close();
    await router.close();
  }
}

/// Waits until [chat] has read every frame the router sent before.
Future<void> _readPast(AgentSession chat, TestSocket socket) async {
  final seen = chat.events().firstWhere((event) => event.type == 'read_past');
  socket.send('{"type":"read_past"}');
  await seen;
}

/// A frame the router sends with its cursor.
String _delta(String text, String cursor) =>
    '{"type":"response_delta","turn_id":"t1","text":"$text","cursor":"$cursor"}';

/// Waits that keep reconnection tests short: the first attempt is at once either way.
const _quickReconnect = Reconnection(
  firstRetry: Duration(milliseconds: 20),
  lastRetry: Duration(milliseconds: 100),
);

void main() {
  group('AgentSession', () {
    group('lifecycle, messaging, and streaming', () {
      test(
        'opens socket with device query params for customerId, apiKey, and voice watch: false',
        () async {
          // Customer-id mode passes unsigned token in subprotocol with decisions off.
          await _withRouter((router, agents) async {
            agents.setUser(const StreamUser(id: 'ada'), token: () async => 'token');
            final chat = await agents.chat();

            expect(chat.isConnected.value, isTrue);
            final upgrade = router.upgrades.single;
            expect(upgrade.path, '/v1/agents/sessions/s1/events');
            expect(upgrade.query, {
              'decisions': 'false',
              'resumable': 'true',
              'healthcheck': 'true',
              'X-Stream-Client': streamClient,
            });
            expect(upgrade.wsToken, Backend.unsignedToken(appId: 'acme', userId: 'ada'));
            await chat.close();
          });

          // API-key mode sends api_key in the query and the token in Sec-WebSocket-Protocol.
          await _withRouter((router, _) async {
            final keyed = StreamAgents(url: router.url, apiKey: 'key')
              ..setUser(const StreamUser(id: 'ada'), token: () async => 'tok');
            try {
              final chat = await keyed.chat();
              expect(router.upgrades.single.query, {
                'decisions': 'false',
                'resumable': 'true',
                'healthcheck': 'true',
                'api_key': 'key',
                'X-Stream-Client': streamClient,
              });
              expect(router.upgrades.single.wsToken, 'tok');
              await chat.close();
            } finally {
              keyed.close();
            }
          });

          // Voice always follows its socket and declares its tools even with watch: false.
          await _withRouter((router, agents) async {
            final call = await agents.voice(
              SessionOptions(
                watch: false,
                tools: [AgentTool(name: 'now', description: 'The time.', run: (_) async => 'noon')],
              ),
            );
            final created = jsonDecode(router.last('POST /v1/agents/sessions').body) as Map;
            expect(call.isConnected.value, isTrue);
            expect(router.upgrades, hasLength(1));
            expect((created['tools'] as List).map((tool) => (tool as Map)['name']), ['now']);
            await call.close();
          });
        },
      );

      test(
        'shows optimistic questions with fresh request ids and keeps sent or uncertain failures',
        () async {
          // Optimistic turn insertion and distinct 32-hex request ids (including image questions).
          await _withRouter((router, agents) async {
            router.answer(
              'POST /v1/agents/sessions/s1/responses',
              Answer(202, responseJson('r1', status: 'running')),
            );
            final chat = await agents.chat();

            final asked = chat.responses.create('What are your hours?');
            expect(chat.turns.single.text, 'What are your hours?');
            expect((await asked).id, 'r1');
            final first = router.last('POST /v1/agents/sessions/s1/responses').json! as Map;
            expect(first, {
              'text': 'What are your hours?',
              'request_id': matches(RegExp(r'^[0-9a-f]{32}$')),
            });

            await chat.responses.create('Hello');
            final again = router.last('POST /v1/agents/sessions/s1/responses').json! as Map;
            await chat.responses.create(
              'Look',
              images: [const AgentImage('data:image/png;base64,AAAA')],
            );
            final shown = router.last('POST /v1/agents/sessions/s1/responses').json! as Map;

            expect(again['request_id'], matches(RegExp(r'^[0-9a-f]{32}$')));
            expect(again['request_id'], isNot(first['request_id']));
            expect(shown['request_id'], matches(RegExp(r'^[0-9a-f]{32}$')));
            expect(shown['request_id'], isNot(again['request_id']));
            await chat.close();
          });

          // Failures after the request reached or may have reached the router keep the turn.
          Future<void> checkStays({
            required Answer answer,
            required Matcher throws,
            bool checkArrived = false,
            http.Client Function()? clientFactory,
            Duration? timeout,
          }) => _withRouter((router, agents) async {
            const route = 'POST /v1/agents/sessions/s1/responses';
            router.answer(route, answer);
            final never = timeout != null ? Completer<void>() : null;
            if (never != null) {
              router.hold(route, never.future);
            }
            final client = clientFactory?.call() ?? (timeout != null ? http.Client() : null);
            final customAgents = clientFactory != null
                ? StreamAgents(url: router.url, customerId: 'acme', httpClient: client)
                : null;
            try {
              final chat = timeout != null
                  ? AgentSession(
                      Session(
                        id: 's1',
                        createdAt: DateTime.utc(2026),
                        modality: SessionModality.text,
                      ),
                      backend: agents.backend,
                      sessions: Sessions(
                        api.Operations(HttpWire(agents.backend, client!, answering: timeout)),
                        agents.backend,
                      ),
                    )
                  : customAgents != null
                  ? AgentSession(
                      Session(
                        id: 's1',
                        createdAt: DateTime.utc(2026),
                        modality: SessionModality.text,
                      ),
                      backend: customAgents.backend,
                      sessions: customAgents.sessions,
                    )
                  : await agents.chat();
              try {
                await expectLater(chat.responses.create('Where is order 1042?'), throws);
                if (checkArrived) {
                  expect(router.last(route).json, isNotNull);
                }
                expect(chat.turns.map((turn) => turn.text), ['Where is order 1042?']);
              } finally {
                if (timeout == null && customAgents == null) {
                  await chat.close();
                }
              }
            } finally {
              never?.complete();
              customAgents?.close();
              client?.close();
            }
          });

          await checkStays(
            answer: const Answer(502, 'Bad Gateway'),
            throws: throwsA(isA<RouterException>().having((e) => e.status, 'status', 502)),
          );
          await checkStays(
            answer: const Answer.hangUp(),
            throws: throwsA(isA<TransportException>()),
            checkArrived: true,
          );
          await checkStays(
            answer: const Answer(202, '{"id":'),
            throws: throwsA(isA<UnreadableException>()),
          );
          await checkStays(
            answer: Answer(202, responseJson('r1', status: 'running')),
            throws: throwsA(isA<TransportException>()),
            timeout: _shortLimit,
          );
          await checkStays(
            answer: const Answer.hangUp(),
            throws: throwsA(isA<TransportException>()),
            checkArrived: true,
            clientFactory: _CopyingClient.new,
          );
          await checkStays(
            answer: Answer(202, responseJson('r1', status: 'running')),
            throws: throwsA(isA<TransportException>()),
            checkArrived: true,
            clientFactory: _DecodingClient.new,
          );
        },
      );

      test(
        'removes refused, unsent, and token-failed questions without disrupting streaming UI',
        () async {
          // 429 refusal removes the question while leaving an in-flight OpenUI card intact.
          await _withRouter((router, agents) async {
            router.answer(
              'POST /v1/agents/sessions/s1/responses',
              Answer(429, errorJson('rate_limited', 'rate_limited', 'slow down')),
            );
            final chat = await agents.chat();
            await expectLater(
              chat.responses.create('What are your hours?'),
              throwsA(isA<RouterException>().having((e) => e.status, 'status', 429)),
            );
            expect(chat.turns, isEmpty);

            final socket = await router.socket();
            socket
              ..send('{"type":"responding","turn_id":"t1"}')
              ..send(
                '{"type":"ui_delta","turn_id":"t1","format":"openui",'
                r'"delta":"root = Card([hdr])\nhdr = CardHea"}',
              );
            await until(() => chat.turns.lastOrNull?.ui != null);

            await expectLater(
              chat.responses.create('And tomorrow?'),
              throwsA(isA<RouterException>()),
            );
            socket.send(
              r'{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"der(\"Kaneo\")\n"}',
            );
            await until(() => chat.turns.last.ui?.content.contains('Kaneo') ?? false);
            expect(chat.turns.last.ui?.content, 'root = Card([hdr])\nhdr = CardHeader("Kaneo")');
            await chat.close();
          });

          // Unreachable port, failed TLS handshake, stalled TLS handshake, late connection, closed
          // client, and path-traversal session id all roll back the optimistic turn.
          await _withRouter((router, agents) async {
            AgentSession unstarted(Backend backend, Sessions sessions, {String id = 's1'}) =>
                AgentSession(
                  Session(id: id, createdAt: DateTime.utc(2026), modality: SessionModality.text),
                  backend: backend,
                  sessions: sessions,
                );

            // Unreachable port.
            final unreachable = StreamAgents(
              url: Uri.parse('http://127.0.0.1:1'),
              customerId: 'acme',
            );
            try {
              final chat = unstarted(unreachable.backend, unreachable.sessions);
              await expectLater(
                chat.responses.create('Where is order 1042?'),
                throwsA(isA<TransportException>()),
              );
              expect(chat.turns, isEmpty);
            } finally {
              unreachable.close();
            }

            // TLS handshake against plain HTTP router fails before sending.
            final tls = StreamAgents(
              url: router.url.replace(scheme: 'https'),
              customerId: 'acme',
            );
            try {
              final chat = unstarted(tls.backend, tls.sessions);
              await expectLater(chat.responses.create('Where is order 1042?'), throwsA(anything));
              expect(chat.turns, isEmpty);
            } finally {
              tls.close();
            }

            // TLS handshake that stalls past the time limit rolls back.
            final silent = await ServerSocket.bind(InternetAddress.loopbackIPv4, 0);
            final accepted = <Socket>[];
            silent.listen(accepted.add);
            final stallClient = http.Client();
            try {
              final stalled = Backend(
                url: Uri.parse('https://127.0.0.1:${silent.port}'),
                customerId: 'acme',
              );
              final chat = unstarted(
                stalled,
                Sessions(
                  api.Operations(HttpWire(stalled, stallClient, answering: _shortLimit)),
                  stalled,
                ),
              );
              await expectLater(
                chat.responses.create('Where is order 1042?'),
                throwsA(isA<TransportException>()),
              );
              expect(chat.turns, isEmpty);
            } finally {
              stallClient.close();
              await Future.wait([for (final s in accepted) s.close()]);
              await silent.close();
            }

            // Connection opening after timeout is abandoned and never hits the router.
            router.answer(
              'POST /v1/agents/sessions/s1/responses',
              Answer(202, responseJson('r1', status: 'running')),
            );
            final slowNetwork = _LateClient();
            try {
              final chat = unstarted(
                agents.backend,
                Sessions(
                  api.Operations(HttpWire(agents.backend, slowNetwork, answering: _shortLimit)),
                  agents.backend,
                ),
              );
              await expectLater(
                chat.responses.create('Where is order 1042?'),
                throwsA(isA<TransportException>()),
              );
              await slowNetwork.open();
              expect(router.arrived.where((r) => r.path.endsWith('/responses')), isEmpty);
              expect(chat.turns, isEmpty);
            } finally {
              slowNetwork.close();
            }

            // Closed HTTP client and path-traversal session id both roll back.
            final closed = StreamAgents(url: router.url, customerId: 'acme')..close();
            final closedChat = unstarted(closed.backend, closed.sessions);
            await expectLater(
              closedChat.responses.create('Where is order 1042?'),
              throwsA(isA<TransportException>()),
            );
            expect(closedChat.turns, isEmpty);

            final badIdChat = unstarted(agents.backend, agents.sessions, id: '..');
            await expectLater(
              badIdChat.responses.create('Where is order 1042?'),
              throwsA(isA<ConfigurationException>()),
            );
            expect(badIdChat.turns, isEmpty);
          });

          // Token provider failures, guest renewal mismatch, guest service errors (503, unreadable,
          // hang-up), and failed token renewal after 401 all roll back the turn.
          await _withRouter((router, _) async {
            AgentSession unstartedFor(StreamAgents a) => AgentSession(
              Session(id: 's1', createdAt: DateTime.utc(2026), modality: SessionModality.text),
              backend: a.backend,
              sessions: a.sessions,
            );

            // App token provider throws.
            final broken = StreamAgents(url: router.url, apiKey: 'key')
              ..setUser(
                const StreamUser(id: 'ada'),
                token: () async => throw StateError('signed out'),
              );
            try {
              final chat = unstartedFor(broken);
              await expectLater(chat.responses.create('Where is order 1042?'), throwsStateError);
              expect(chat.turns, isEmpty);
            } finally {
              broken.close();
            }

            // Guest renewed as a different identity on 401.
            final later = DateTime.utc(2999).toIso8601String();
            router
              ..answer(
                'POST /v1/agents/guests',
                Answer(201, {
                  'id': 'guest-2',
                  'token': 'other',
                  'name': 'Guest',
                  'expires_at': later,
                  'refresh_secret': 's9',
                }),
              )
              ..answer(
                'POST /v1/agents/sessions/s1/responses',
                Answer(
                  401,
                  errorJson('authentication', 'unauthenticated', 'the token has expired'),
                ),
              );
            final guestAgents = StreamAgents(url: router.url, apiKey: 'key');
            try {
              final store = MemoryGuestStore();
              await store.write(
                '{"id":"guest-1","token":"old","refresh_secret":"spent","expires_at":"$later"}',
              );
              guestAgents.setGuest(await guestAgents.guestUser(store: store));
              final chat = unstartedFor(guestAgents);
              await expectLater(
                chat.responses.create('Where is order 1042?'),
                throwsA(isA<GuestRenewalException>()),
              );
              expect(chat.turns, isEmpty);
            } finally {
              guestAgents.close();
            }

            // Guest service 503, unreadable JSON, and hang-up during token fetch.
            for (final (answer, expected) in <(Answer, Matcher)>[
              (
                Answer(503, errorJson('unavailable', 'unavailable', 'try again later')),
                throwsA(isA<RouterException>().having((e) => e.status, 'status', 503)),
              ),
              (const Answer(201, '{"id":'), throwsA(isA<UnreadableException>())),
              (const Answer.hangUp(), throwsA(isA<TransportException>())),
            ]) {
              router.answer('POST /v1/agents/guests', answer);
              final guests = StreamAgents(url: router.url, apiKey: 'key');
              final keyed = StreamAgents(url: router.url, apiKey: 'key')
                ..setUser(
                  const StreamUser(id: 'ada'),
                  token: () async => (await guests.guestUser()).token,
                );
              try {
                final chat = unstartedFor(keyed);
                await expectLater(chat.responses.create('Where is order 1042?'), expected);
                expect(chat.turns, isEmpty);
              } finally {
                keyed.close();
                guests.close();
              }
            }

            // 401 refusal followed by failing token renewal rolls back.
            router.answer(
              'POST /v1/agents/sessions/s1/responses',
              Answer(401, errorJson('unauthorized', 'token_expired', 'the token has expired')),
            );
            final tokens = ['tok'];
            final renewFail = StreamAgents(url: router.url, apiKey: 'key')
              ..setUser(
                const StreamUser(id: 'ada'),
                token: () async =>
                    tokens.isEmpty ? throw StateError('signed out') : tokens.removeAt(0),
              );
            try {
              final chat = unstartedFor(renewFail);
              await expectLater(chat.responses.create('Where is order 1042?'), throwsStateError);
              expect(router.last('POST /v1/agents/sessions/s1/responses').json, isNotNull);
              expect(chat.turns, isEmpty);
            } finally {
              renewFail.close();
            }
          });
        },
      );

      test(
        'folds streaming frames, tool call states, event handlers, and backpressure cleanly',
        () async {
          // Transcript folding, live conversation stream, malformed frame tolerance, multi-reader
          // fan-out, typed/custom on() handlers, and turn tool call state tracking.
          await _withRouter((router, agents) async {
            final chat = await agents.chat();
            final socket = await router.socket();
            final states = <ConversationState>[];
            final stateSub = chat.conversation.stream.listen((c) => states.add(c.state));
            final firstReader = chat.events().map((e) => e.type).take(2).toList();
            final secondReader = chat.events().map((e) => e.type).take(2).toList();

            socket
              ..send('not json')
              ..send('{"no":"type"}')
              ..send('{"type":"responding","turn_id":"t1","participant":{},"prompt":"hi"}')
              ..send('{"type":"response_delta","turn_id":"t1","text":"Nine"}')
              ..send(
                '{"pending_work":false,"type":"responded","turn_id":"t1","text":"Nine to five.",'
                '"time_to_first_token_ms":90}',
              );

            await until(() => states.length >= 4 && chat.state == ConversationState.idle);
            await stateSub.cancel();
            expect(chat.turns.single.text, 'Nine to five.');
            expect(states, [
              ConversationState.idle,
              ConversationState.responding,
              ConversationState.responding,
              ConversationState.idle,
            ]);
            expect(await firstReader, ['responding', 'response_delta']);
            expect(await secondReader, ['responding', 'response_delta']);
            expect(chat.isConnected.value, isTrue);

            // Filtered on() handlers (including unknown event kinds) and cancellation.
            final progress = <String>[];
            final finished = <String>[];
            final custom = <String>[];
            late StreamSubscription<AgentEvent> progressSub;
            progressSub = chat.on(AgentEventKind.toolCallProgress, (event) {
              progress.add(event['progress'] as String);
              unawaited(progressSub.cancel());
            });
            chat.on(
              AgentEventKind.toolCallFinished,
              (event) => finished.add(event['tool_call_id'] as String),
            );
            chat.on(
              const AgentEventKind('added_later'),
              (event) => custom.add(event['note'] as String),
            );

            const call =
                '"tool_call_id":"c1","tool":"search_flights","turn_id":"t2",'
                '"display_title":"Searching flights","started_at":"2026-11-18T12:00:00Z"';
            socket
              ..send('{"type":"added_later","note":"hello"}')
              ..send('{"type":"tool_call.started",$call,"status":"waiting","duration_ms":0}')
              ..send(
                '{"type":"tool_call.progress",$call,"status":"in_progress","duration_ms":100,'
                '"progress":"Searching for flights","approved_at":"2026-11-18T12:00:00.1Z"}',
              )
              ..send(
                '{"type":"tool_call.progress",$call,"status":"in_progress","duration_ms":200,'
                '"progress":"Comparing prices","custom":{"cheapest":129},'
                '"approved_at":"2026-11-18T12:00:00.1Z"}',
              )
              ..send(
                '{"type":"tool_call.finished",$call,"status":"success","duration_ms":300,'
                '"custom":{"cheapest":129},"approved_at":"2026-11-18T12:00:00.1Z"}',
              )
              ..send(
                '{"type":"tool_call.started","tool_call_id":"c2","tool":"list_issues","turn_id":"t3",'
                '"status":"in_progress","started_at":"2026-11-18T12:00:01Z","duration_ms":0}',
              )
              ..send(
                '{"type":"tool_call.progress","tool_call_id":"c3","tool":"read_issues",'
                '"turn_id":"t3","display_title":"Reading issues","status":"in_progress",'
                '"progress":"Reading 12 issues","started_at":"2026-11-18T12:00:02Z","duration_ms":0}',
              );
            await until(
              () =>
                  finished.isNotEmpty &&
                  chat.turns.length == 3 &&
                  chat.turns.last.toolCalls.length == 2,
            );

            expect(progress, ['Searching for flights']);
            expect(finished, ['c1']);
            expect(custom, ['hello']);
            final lastCall = chat.turns[1].toolCalls.single;
            expect(lastCall.status, ToolCallStatus.success);
            expect(lastCall.duration, const Duration(milliseconds: 300));
            expect(lastCall.progress, '');
            expect(lastCall.approvedAt, DateTime.utc(2026, 11, 18, 12, 0, 0, 100));
            expect(lastCall.displayTitle, 'Searching flights');
            expect(lastCall.custom, {'cheapest': 129});
            expect(chat.turns.last.toolCalls.map((c) => c.title), [
              'list_issues',
              'Reading 12 issues',
            ]);
            expect(chat.turns.last.toolCalls.last.custom, isEmpty);

            await chat.close();
          });

          // Slow events() reader hits FellBehindException(256) while session stays connected, and
          // paused on() handler still receives all 300 matching events.
          await _withRouter((router, agents) async {
            final chat = await agents.chat();
            final socket = await router.socket();
            final read = <Object>[];
            final done = Completer<void>();
            final slow = chat.events().listen(
              (event) => read.add(event.text),
              onError: (Object error) => read.add(error),
              onDone: done.complete,
            )..pause();
            final kinds = <AgentEventKind>[];
            final handled = chat.on(AgentEventKind.responseDelta, (event) => kinds.add(event.kind))
              ..pause();

            for (var i = 0; i < 300; i++) {
              if (i % 50 == 0) {
                socket.send('{"type":"backchannel"}');
              }
              socket.send('{"type":"response_delta","turn_id":"t1","text":"$i,"}');
            }
            await until(() => chat.turns.isNotEmpty && chat.turns.single.text.endsWith('299,'));
            expect(chat.isConnected.value, isTrue);

            slow.resume();
            handled.resume();
            await done.future;
            await until(() => kinds.length >= 300);

            // Backchannel frames sit among the first 256 buffered events on the unfiltered stream.
            expect(read.length, 257);
            expect(
              read.last,
              isA<FellBehindException>().having((error) => error.events, 'events', 256),
            );
            expect(kinds, List.filled(300, AgentEventKind.responseDelta));
            await slow.cancel();
            await handled.cancel();
            await chat.close();
          });
        },
      );

      test(
        'interrupts replies, handles router-ended sessions, and stops oversized frames',
        () async {
          // Unscoped and request-scoped interrupts.
          await _withRouter((router, agents) async {
            final chat = await agents.chat();
            final socket = await router.socket();

            chat
              ..interrupt()
              ..interrupt(requestId: 'm1');
            expect(await socket.next(), {'type': 'interrupt'});
            expect(await socket.next(), {'type': 'interrupt', 'request_id': 'm1'});
            await chat.close();
            expect(await socket.next(), {'type': 'close'});
          });

          // Router closing with 1000 ends cleanly without failure.
          await _withRouter((router, agents) async {
            final chat = await agents.chat();
            final socket = await router.socket();
            socket.send('{"type":"left","at":"2026-09-24T15:54:56Z"}');
            await socket.close(1000, 'the session ended');
            await until(() => chat.hasStopped);
            expect((chat.failure.value, chat.state), (null, ConversationState.ended));
          });

          // Router closing with no close code ends cleanly, and subsequent close() stops over HTTP.
          await _withRouter((router, agents) async {
            router.answer('POST /v1/agents/sessions/s1/stop', const Answer(204));
            final chat = await agents.chat();
            final socket = await router.socket();
            await socket.close();
            await until(() => chat.hasStopped);
            expect((chat.failure.value, chat.state), (null, ConversationState.ended));

            await chat.close();
            expect(router.last('POST /v1/agents/sessions/s1/stop').method, 'POST');
          });

          // A frame over 16 MiB ends the conversation with UnreadableException.
          await _withRouter((router, agents) async {
            final chat = await agents.chat();
            final socket = await router.socket();
            socket.send(
              '{"type":"response_delta","turn_id":"t1","text":"${'a' * (17 * 1024 * 1024)}"}',
            );
            await until(() => chat.hasStopped);
            expect(chat.failure.value, isA<UnreadableException>());
            expect(chat.turns, isEmpty);
          });
        },
      );

      test(
        'supports close, delete, update, pin, voice toggle, and fork lifecycle operations',
        () async {
          // Update, pin/unpin, voice toggle, and fork keep the conversation connected.
          await _withRouter((router, agents) async {
            router
              ..answerInTurn('PATCH /v1/agents/sessions/s1', [
                Answer(200, {...sessionJson(), 'title': 'Billing', 'description': 'Refund'}),
                Answer(200, {...sessionJson(), 'pinned_at': '2026-11-11T10:00:00Z'}),
                Answer(200, sessionJson()),
              ])
              ..answer(
                'POST /v1/agents/sessions/s1/voice',
                Answer(200, {...sessionJson(), 'call_id': 's1', 'text': false}),
              )
              ..answer('DELETE /v1/agents/sessions/s1/voice', Answer(200, sessionJson()))
              ..answer('POST /v1/agents/sessions/s1/fork', Answer(201, sessionJson(id: 's2')));
            final chat = await agents.chat();

            final renamed = await chat.update(title: 'Billing', description: 'Refund');
            expect(router.last('PATCH /v1/agents/sessions/s1').json, {
              'title': 'Billing',
              'description': 'Refund',
            });
            expect(
              (renamed.title, chat.session.title, chat.session.description),
              ('Billing', 'Billing', 'Refund'),
            );

            final pinned = await chat.pin();
            expect(router.last('PATCH /v1/agents/sessions/s1').json, {'pinned': true});
            expect(pinned.pinnedAt, DateTime.utc(2026, 11, 11, 10));
            expect(chat.session.pinnedAt, DateTime.utc(2026, 11, 11, 10));

            final unpinned = await chat.unpin();
            expect(router.last('PATCH /v1/agents/sessions/s1').json, {'pinned': false});
            expect((unpinned.pinnedAt, chat.session.pinnedAt), (null, null));

            await chat.startVoice();
            expect((chat.session.callId, chat.session.isText), ('s1', false));
            await chat.stopVoice();
            expect((chat.session.callId, chat.session.isText), ('', true));

            final fork = await chat.fork(const ForkOptions(responseId: 'r1'));
            expect(fork.id, 's2');
            expect(router.arrived.last.path, '/v1/agents/sessions/s1/fork');
            expect(router.arrived.last.json, {'response_id': 'r1'});
            expect(chat.isConnected.value, isTrue);

            // Normal close is idempotent and does not hit /stop.
            final socket = await router.socket();
            await chat.close();
            await chat.close();
            expect(await socket.next(), {'type': 'close'});
            await socket.done;
            expect(socket.closeCode, 1000);
            expect((chat.hasStopped, chat.failure.value), (true, null));
            expect(router.happened.where((route) => route.endsWith('/stop')), isEmpty);
          });

          // Deleting removes the session, closes the socket, and makes subsequent close() a no-op.
          await _withRouter((router, agents) async {
            router.answer('DELETE /v1/agents/sessions/s1', const Answer(204));
            final chat = await agents.chat();
            final socket = await router.socket();

            await chat.delete();
            await chat.close();

            expect(router.last('DELETE /v1/agents/sessions/s1').method, 'DELETE');
            await socket.done;
            expect((chat.hasStopped, chat.failure.value), (true, null));
            expect(router.happened.where((route) => route.contains('/stop')), isEmpty);
          });

          // Closing keeps reading until the router hangs up, transitions to ended before HTTP /stop
          // finishes, and falls back to HTTP /stop if the router never hangs up or is already gone.
          await _withRouter((router, agents) async {
            final chat = await agents.chat();
            final socket = await router.socket();
            socket.onClose = () async {
              await Future<void>.delayed(const Duration(milliseconds: 50));
              socket.send('{"type":"left","at":"2026-09-24T15:54:56Z"}');
              await socket.close(1000, 'the session ended');
            };
            final seen = chat.events().map((event) => event.type).toList();
            await chat.close();
            expect(await seen, ['left']);
            expect(chat.failure.value, isNull);
          });

          await _withRouter((router, agents) async {
            final answered = Completer<void>();
            router
              ..answer('POST /v1/agents/sessions/s1/stop', const Answer(204))
              ..hold('POST /v1/agents/sessions/s1/stop', answered.future);
            final chat = AgentSession(
              Session(id: 's1', createdAt: DateTime.utc(2026), modality: SessionModality.text),
              backend: agents.backend,
              sessions: agents.sessions,
            );
            final closing = chat.close();
            await until(() => router.happened.contains('POST /v1/agents/sessions/s1/stop'));
            expect(chat.state, ConversationState.ended);
            answered.complete();
            await closing;
          });

          // Dropped session close handles 204, 404 (default unscripted route), and network hang-up.
          for (final stopAnswer in <Answer?>[const Answer(204), null, const Answer.hangUp()]) {
            await _withRouter((router, agents) async {
              if (stopAnswer != null) {
                router.answer('POST /v1/agents/sessions/s1/stop', stopAnswer);
              }
              router.answer(
                'GET /v1/agents/sessions/s1',
                Answer(404, errorJson('not_found', 'session_not_found', 'no such session')),
              );
              final chat = await agents.chat();
              final socket = await router.socket();
              router.refuseSockets = true;
              socket.drop();
              await until(() => chat.hasStopped);

              await chat.close();
              await chat.close();
              expect(router.last('POST /v1/agents/sessions/s1/stop').method, 'POST');
            });
          }

          // Router ignoring the close frame waits routerHangsUpTimeout then falls back to POST /stop.
          final previousTimeout = routerHangsUpTimeout;
          routerHangsUpTimeout = const Duration(milliseconds: 120);
          try {
            await _withRouter((router, agents) async {
              router.answer('POST /v1/agents/sessions/s1/stop', const Answer(204));
              final chat = await agents.chat();
              final socket = await router.socket();
              socket.onClose = () async {};
              final watch = Stopwatch()..start();

              await chat.close();

              expect(watch.elapsed, greaterThanOrEqualTo(const Duration(milliseconds: 100)));
              await socket.done;
              expect((chat.hasStopped, chat.failure.value), (true, null));
              expect(router.last('POST /v1/agents/sessions/s1/stop').method, 'POST');
            });
          } finally {
            routerHangsUpTimeout = previousTimeout;
          }
        },
      );
    });

    group('client tools', () {
      test(
        'executes untyped, typed, and picture tools with argument validation and request ids',
        () async {
          await _withRouter((router, agents) async {
            final asked = <Object?>[];
            final typedRan = <_OrderLookup>[];
            final chat = await agents.chat(
              SessionOptions(
                tools: [
                  AgentTool(
                    name: 'lookup_order',
                    description: 'Look up an order.',
                    run: (arguments) async {
                      asked.add(arguments['order_id']);
                      return 'Order A-1042: 2 wool throws.';
                    },
                  ),
                  AgentTool.typed<_OrderLookup>(
                    name: 'typed_lookup',
                    description: 'Typed order lookup.',
                    fromJson: _OrderLookup.fromJson,
                    run: (lookup) async {
                      typedRan.add(lookup);
                      return 'Order ${lookup.orderId}: ${lookup.items} items.';
                    },
                  ),
                  AgentTool.withPictures(
                    name: 'photograph_room',
                    description: 'Take a photo of the room.',
                    run: (_) async => const ToolOutput(
                      text: 'the room',
                      images: [
                        AgentImage('data:image/jpeg;base64,AAAA', detail: ImageDetail.low),
                        AgentImage('https://example.com/room.jpg'),
                      ],
                    ),
                  ),
                  AgentTool.withPictures(
                    name: 'words_only',
                    description: 'Words only.',
                    run: (_) async => const ToolOutput(text: 'nothing in view'),
                  ),
                  AgentTool.withPictures(
                    name: 'picture_only',
                    description: 'Picture only.',
                    run: (_) async =>
                        const ToolOutput(images: [AgentImage('https://example.com/a.jpg')]),
                  ),
                  AgentTool.withPictures(
                    name: 'broken_camera',
                    description: 'Failing picture tool.',
                    run: (_) async => throw StateError('the camera is off'),
                  ),
                ],
              ),
            );
            final socket = await router.socket();

            // Untyped tool runs without any events() listener and repeats request/turn ids when set.
            socket.send(
              '{"type":"tool_call","id":"c1","name":"lookup_order",'
              r'"arguments":"{\"order_id\":\"A-1042\"}","request_id":"","turn_id":"t1"}',
            );
            expect(await socket.next(), {
              'type': 'tool_result',
              'tool_call_id': 'c1',
              'output': 'Order A-1042: 2 wool throws.',
              'error': '',
            });
            expect(asked, ['A-1042']);

            socket.send(
              '{"type":"tool_call","id":"c1b","name":"lookup_order",'
              r'"arguments":"{\"order_id\":\"A-1042\"}","request_id":"cmd-1","turn_id":"t1"}',
            );
            expect(await socket.next(), {
              'type': 'tool_result',
              'tool_call_id': 'c1b',
              'output': 'Order A-1042: 2 wool throws.',
              'error': '',
              'request_id': 'cmd-1',
              'turn_id': 't1',
            });

            // Typed tool succeeds on valid JSON and reports error without running on invalid JSON.
            socket.send(
              '{"type":"tool_call","id":"c2","name":"typed_lookup",'
              r'"arguments":"{\"order_id\":\"A-1042\",\"items\":2}"}',
            );
            expect(await socket.next(), {
              'type': 'tool_result',
              'tool_call_id': 'c2',
              'output': 'Order A-1042: 2 items.',
              'error': '',
            });
            expect(typedRan, hasLength(1));

            socket
              ..send(
                '{"type":"tool_call","id":"missing","name":"typed_lookup",'
                r'"arguments":"{\"items\":2}"}',
              )
              ..send(
                '{"type":"tool_call","id":"wrong_type","name":"typed_lookup",'
                r'"arguments":"{\"order_id\":\"A-1042\",\"items\":\"two\"}"}',
              );
            final badResults = {
              for (final r in [await socket.next(), await socket.next()]) r['tool_call_id']: r,
            };
            expect(badResults.keys, unorderedEquals(['missing', 'wrong_type']));
            for (final r in badResults.values) {
              expect(r['output'], '');
              expect(r['error'], isNotEmpty);
            }
            expect(typedRan, hasLength(1));

            // Picture tool variants: text+images, text-only, images-only, and throwing.
            socket.send('{"type":"tool_call","id":"c3","name":"photograph_room","arguments":"{}"}');
            expect(await socket.next(), {
              'type': 'tool_result',
              'tool_call_id': 'c3',
              'output': [
                {'type': 'text', 'text': 'the room'},
                {
                  'type': 'image_url',
                  'image_url': {'url': 'data:image/jpeg;base64,AAAA', 'detail': 'low'},
                },
                {
                  'type': 'image_url',
                  'image_url': {'url': 'https://example.com/room.jpg'},
                },
              ],
              'error': '',
            });

            socket.send('{"type":"tool_call","id":"c4","name":"words_only","arguments":"{}"}');
            expect((await socket.next())['output'], 'nothing in view');

            socket.send('{"type":"tool_call","id":"c5","name":"picture_only","arguments":"{}"}');
            expect((await socket.next())['output'], [
              {
                'type': 'image_url',
                'image_url': {'url': 'https://example.com/a.jpg'},
              },
            ]);

            socket.send('{"type":"tool_call","id":"c6","name":"broken_camera","arguments":"{}"}');
            final failedPic = await socket.next();
            expect(failedPic['output'], '');
            expect(failedPic['error'], contains('the camera is off'));

            await chat.close();
          });
        },
      );

      test('routes tool calls by ownership, run flag, and pre-approval status', () async {
        await _withRouter((router, agents) async {
          final ran = <String>[];
          final chat = await agents.chat(
            SessionOptions(
              tools: [
                AgentTool(
                  name: 'lookup_order',
                  description: 'Look up an order.',
                  run: (_) async => 'found',
                ),
                AgentTool(
                  name: 'issue_refund',
                  description: 'Refund an order.',
                  approval: const ToolApproval(title: 'Refund it?'),
                  run: (_) async {
                    ran.add('refund');
                    return 'refunded';
                  },
                ),
              ],
            ),
          );
          final socket = await router.socket();
          final elsewhereEvent = chat.events().firstWhere(
            (event) => event.kind == AgentEventKind.toolCall && event.toolCall?.id == 'elsewhere',
          );

          socket
            ..send('{"type":"tool_call","id":"unknown","name":"somebody_elses","arguments":"{}"}')
            ..send(
              '{"type":"tool_call","id":"elsewhere","name":"lookup_order","arguments":"{}","run":false}',
            )
            ..send(
              '{"type":"tool_call","id":"approved","name":"issue_refund","arguments":"{}","approved":true}',
            )
            ..send(
              '{"type":"tool_call","id":"explicit_run","name":"lookup_order","arguments":"{}","run":true}',
            )
            ..send('{"type":"tool_call","id":"legacy_run","name":"lookup_order","arguments":"{}"}');

          final answered = {for (var i = 0; i < 3; i++) (await socket.next())['tool_call_id']};
          expect(answered, {'approved', 'explicit_run', 'legacy_run'});
          expect((await elsewhereEvent).toolCall!.run, isFalse);
          expect(ran, ['refund']);
          expect(chat.approvals.value, isEmpty);
          await chat.close();
        });
      });

      test('formats tool failures by error type and clips at 1024 UTF-16 code units', () async {
        await _withRouter((router, agents) async {
          late Object nextError;
          final chat = await agents.chat(
            SessionOptions(
              tools: [
                AgentTool(
                  name: 'broken',
                  description: 'Broken.',
                  run: (_) => Future<String>.error(nextError),
                ),
              ],
            ),
          );
          final socket = await router.socket();

          var n = 0;
          Future<Object?> told(Object error) async {
            nextError = error;
            socket.send('{"type":"tool_call","id":"c${++n}","name":"broken","arguments":"{}"}');
            final result = await socket.next();
            expect(result['output'], '');
            return result['error'];
          }

          expect(await told(StateError('the order service is down')), 'the order service is down');
          expect(
            await told(const RouterException(503, 'the order service is down')),
            'the router answered 503: the order service is down',
          );
          expect(await told(Exception('the order service is down')), 'the order service is down');
          expect(await told(RangeError.index(5, [1, 2, 3])), contains('5'));
          expect(await told(StateError('')), 'Bad state: ');
          expect(await told(ArgumentError.value(-3, 'guests', 'must be positive')), contains('-3'));
          expect(await told(const _Refusal()), 'the store refused the order');
          expect(await told(StateError('x' * 2000)), '${'x' * 1024}…');
          expect(await told(StateError('x' * 1024)), 'x' * 1024);
          expect(await told(StateError('${'x' * 1023}😀 and more')), '${'x' * 1023}…');

          await chat.close();
        });
      });

      test(
        'cancels running tools on tool_cancel, close, detach, and terminal socket loss',
        () async {
          expect(AgentTool.isCancelled, isFalse);

          // Helper tool that signals when started and reports AgentTool.isCancelled once cancelled.
          (AgentTool, Completer<void>, Completer<bool>) waitingTool() {
            final running = Completer<void>();
            final told = Completer<bool>();
            final tool = AgentTool(
              name: 'slow',
              description: 'Slow.',
              run: (_) async {
                running.complete();
                await AgentTool.cancelled;
                told.complete(AgentTool.isCancelled);
                return 'too late';
              },
            );
            return (tool, running, told);
          }

          // Router tool_cancel notifies tool and suppresses its answer.
          await _withRouter((router, agents) async {
            final (slow, running, told) = waitingTool();
            final chat = await agents.chat(
              SessionOptions(
                tools: [
                  slow,
                  AgentTool(name: 'fast', description: 'Fast.', run: (_) async => 'fast'),
                ],
              ),
            );
            final socket = await router.socket();
            final cancelled = chat.events().firstWhere((e) => e.kind == AgentEventKind.toolCancel);

            socket.send('{"type":"tool_call","id":"c1","name":"slow","arguments":"{}"}');
            await running.future;
            socket.send('{"type":"tool_cancel","id":"c1","request_id":"","turn_id":""}');
            await cancelled;
            expect(await told.future.timeout(const Duration(seconds: 5)), isTrue);

            socket.send('{"type":"tool_call","id":"c2","name":"fast","arguments":"{}"}');
            expect((await socket.next())['tool_call_id'], 'c2');
            await chat.close();
          });

          // close() cancels running tools before the router hangs up.
          await _withRouter((router, agents) async {
            final (slow, running, told) = waitingTool();
            final chat = await agents.chat(SessionOptions(tools: [slow]));
            final socket = await router.socket();
            bool? toldAtClose;
            socket.onClose = () {
              toldAtClose = told.isCompleted;
              return socket.close(1000, 'the session ended');
            };

            socket.send('{"type":"tool_call","id":"c1","name":"slow","arguments":"{}"}');
            await running.future;
            await chat.close();

            expect(await told.future.timeout(const Duration(seconds: 5)), isTrue);
            expect(toldAtClose, isTrue);
          });

          // detach() cancels running tools.
          await _withRouter((router, agents) async {
            final (slow, running, told) = waitingTool();
            final chat = await agents.chat(SessionOptions(tools: [slow]));
            final socket = await router.socket();

            socket.send('{"type":"tool_call","id":"c1","name":"slow","arguments":"{}"}');
            await running.future;
            await chat.detach();

            expect(await told.future.timeout(const Duration(seconds: 5)), isTrue);
          });

          // Terminal socket loss (refused upgrade + 404 lookup) cancels running tools.
          await _withRouter((router, agents) async {
            router.answer(
              'GET /v1/agents/sessions/s1',
              Answer(404, errorJson('not_found', 'session_not_found', 'no such session')),
            );
            final (slow, running, told) = waitingTool();
            final chat = await agents.chat(SessionOptions(tools: [slow]));
            final socket = await router.socket();

            socket.send('{"type":"tool_call","id":"c1","name":"slow","arguments":"{}"}');
            await running.future;
            router.refuseSockets = true;
            socket.drop();

            expect(await told.future.timeout(const Duration(seconds: 5)), isTrue);
            await chat.close();
          });
        },
      );

      test(
        'isolates cancellation per call and skips calls cancelled before arrival or during close',
        () async {
          // Pre-cancelled call is skipped, and cancelling one call leaves concurrent calls intact.
          await _withRouter((router, agents) async {
            final running = Completer<void>();
            final told = Completer<bool>();
            final releaseOther = Completer<void>();
            final ran = <String>[];
            final chat = await agents.chat(
              SessionOptions(
                tools: [
                  AgentTool(
                    name: 'lookup',
                    description: 'Lookup.',
                    run: (arguments) async {
                      ran.add('${arguments['order_id']}');
                      return 'found';
                    },
                  ),
                  AgentTool(
                    name: 'slow',
                    description: 'Slow.',
                    run: (_) async {
                      running.complete();
                      await AgentTool.cancelled;
                      told.complete(AgentTool.isCancelled);
                      return 'too late';
                    },
                  ),
                  AgentTool(
                    name: 'other',
                    description: 'Other.',
                    run: (_) async {
                      await releaseOther.future;
                      return AgentTool.isCancelled ? 'cancelled' : 'done';
                    },
                  ),
                ],
              ),
            );
            final socket = await router.socket();

            socket
              ..send('{"type":"tool_cancel","id":"pre","request_id":"","turn_id":""}')
              ..send(
                '{"type":"tool_call","id":"pre","name":"lookup",'
                r'"arguments":"{\"order_id\":\"A-1\"}"}',
              )
              ..send(
                '{"type":"tool_call","id":"ok","name":"lookup",'
                r'"arguments":"{\"order_id\":\"A-2\"}"}',
              );
            expect(await socket.next(), containsPair('tool_call_id', 'ok'));
            expect(ran, ['A-2']);

            socket
              ..send('{"type":"tool_call","id":"c1","name":"slow","arguments":"{}"}')
              ..send('{"type":"tool_call","id":"c2","name":"other","arguments":"{}"}');
            await running.future;
            socket.send('{"type":"tool_cancel","id":"c1","request_id":"","turn_id":""}');
            await told.future;
            releaseOther.complete();
            expect(await socket.next(), containsPair('output', 'done'));
            await chat.close();
          });

          // A tool call arriving while the session is closing is never run.
          await _withRouter((router, agents) async {
            final ran = <String>[];
            final chat = await agents.chat(
              SessionOptions(
                tools: [
                  AgentTool(
                    name: 'fast',
                    description: 'Fast.',
                    run: (_) async {
                      ran.add('fast');
                      return 'fast';
                    },
                  ),
                ],
              ),
            );
            final socket = await router.socket();
            socket.onClose = () async {
              socket.send('{"type":"tool_call","id":"c1","name":"fast","arguments":"{}"}');
              await pumpEventQueue();
              await socket.close(1000, 'the session ended');
            };

            await chat.close();
            expect(ran, isEmpty);
          });
        },
      );
    });

    group('tool approvals and login decline', () {
      const refundCall =
          '{"type":"tool_call","id":"c1","name":"issue_refund",'
          r'"arguments":"{\"order_id\":\"A-1042\",\"reason\":\"it arrived unopened\"}",'
          '"request_id":"m1","turn_id":"t1"}';
      final approvedRefundCall =
          '${refundCall.substring(0, refundCall.length - 1)},"approved":true}';

      ShownToolCall shownRefund([String id = 'c1']) => ShownToolCall(
        id: id,
        name: 'issue_refund',
        arguments: '{"order_id":"A-1042","reason":"it arrived unopened"}',
        writtenBy: 'a1',
        requestId: 'm1',
        turnId: 't1',
      );

      ShownToolCall forged({required String writtenBy, String targetUserId = ''}) => ShownToolCall(
        id: 'c1',
        name: 'issue_refund',
        arguments: '{"order_id":"B-9"}',
        writtenBy: writtenBy,
        targetUserId: targetUserId,
        requestId: 'm1',
        turnId: 't1',
      );

      AgentTool refundTool(List<Object?> ran) => AgentTool(
        name: 'issue_refund',
        description: 'Refund an order.',
        approval: const ToolApproval(
          title: 'Refund order A-1042?',
          reasonArgument: 'reason',
          allowTitle: 'Refund',
        ),
        run: (arguments) async {
          ran.add(arguments['order_id']);
          return 'Refunded ${arguments['order_id']}';
        },
      );

      test(
        'holds approval-gated tools, supports allow, decline, cancel, and declineLogin',
        () async {
          await _withRouter((router, agents) async {
            final ran = <Object?>[];
            final chat = await agents.chat(
              SessionOptions(
                tools: [
                  refundTool(ran),
                  AgentTool.withPictures(
                    name: 'photograph_room',
                    description: 'Take a photo of the room.',
                    approval: const ToolApproval(title: 'Share a photo of the room?'),
                    run: (_) async =>
                        const ToolOutput(images: [AgentImage('data:image/jpeg;base64,AAAA')]),
                  ),
                ],
              ),
            );

            final declared =
                (router.last('POST /v1/agents/sessions').json! as Map)['tools'] as List;
            expect((declared.first as Map)['approval'], {
              'title': 'Refund order A-1042?',
              'allow_title': 'Refund',
              'reason_argument': 'reason',
            });
            final socket = await router.socket();

            // Allow a text tool call.
            socket.send(refundCall);
            await until(() => chat.approvals.value.isNotEmpty);
            final waiting = chat.approvals.value.single;
            expect(
              (waiting.approval.title, waiting.reason),
              ('Refund order A-1042?', 'it arrived unopened'),
            );
            expect(ran, isEmpty);

            chat.decide('c1', allowed: true);
            expect(chat.approvals.value, isEmpty);
            expect(await socket.next(), {
              'type': 'tool_approval',
              'tool_call_id': 'c1',
              'allowed': true,
              'request_id': 'm1',
              'turn_id': 't1',
            });
            expect(await socket.next(), {
              'type': 'tool_result',
              'tool_call_id': 'c1',
              'output': 'Refunded A-1042',
              'error': '',
              'request_id': 'm1',
              'turn_id': 't1',
            });
            expect(ran, ['A-1042']);

            // Allow a picture tool call.
            socket.send(
              '{"type":"tool_call","id":"pic1","name":"photograph_room","arguments":"{}",'
              '"request_id":"m1","turn_id":"t1"}',
            );
            await until(() => chat.approvals.value.isNotEmpty);
            chat.decide('pic1', allowed: true);
            expect((await socket.next())['type'], 'tool_approval');
            expect(await socket.next(), {
              'type': 'tool_result',
              'tool_call_id': 'pic1',
              'output': [
                {
                  'type': 'image_url',
                  'image_url': {'url': 'data:image/jpeg;base64,AAAA'},
                },
              ],
              'error': '',
              'request_id': 'm1',
              'turn_id': 't1',
            });

            // Decline a tool call; second decide is a no-op.
            socket.send(
              '{"type":"tool_call","id":"c2","name":"issue_refund",'
              r'"arguments":"{\"order_id\":\"A-2\"}","request_id":"m1","turn_id":"t1"}',
            );
            await until(() => chat.approvals.value.isNotEmpty);
            chat
              ..decide('c2', allowed: false, summary: 'Kept the order')
              ..decide('c2', allowed: true)
              ..interrupt();
            expect(await socket.next(), {
              'type': 'tool_approval',
              'tool_call_id': 'c2',
              'allowed': false,
              'summary': 'Kept the order',
              'request_id': 'm1',
              'turn_id': 't1',
            });
            expect(await socket.next(), {
              'type': 'tool_result',
              'tool_call_id': 'c2',
              'output': '',
              'error': 'The person declined this call.',
              'request_id': 'm1',
              'turn_id': 't1',
            });
            expect(await socket.next(), {'type': 'interrupt'});
            expect(ran, ['A-1042']);

            // Router cancelling removes the pending approval so later decide does nothing.
            socket.send(
              '{"type":"tool_call","id":"c3","name":"issue_refund","arguments":"{}",'
              '"request_id":"m1","turn_id":"t1"}',
            );
            await until(() => chat.approvals.value.isNotEmpty);
            socket.send('{"type":"tool_cancel","id":"c3","request_id":"m1","turn_id":"t1"}');
            await until(() => chat.approvals.value.isEmpty);
            chat
              ..decide('c3', allowed: true)
              ..declineLogin('call-linear')
              ..interrupt();
            expect(await socket.next(), {
              'type': 'tool_approval',
              'tool_call_id': 'call-linear',
              'allowed': false,
            });
            expect(await socket.next(), {'type': 'interrupt'});
            await chat.close();
          });
        },
      );

      test('reflects incognito approval lifecycle on turnMessages steps', () async {
        Future<(AgentSession, TestSocket)> waitingUnkept(
          TestRouter router,
          StreamAgents agents,
        ) async {
          agents.setUser(const StreamUser(id: 'ada'), token: () async => 'token');
          final chat = await agents.chat(SessionOptions(incognito: true, tools: [refundTool([])]));
          final socket = await router.socket();
          socket
            ..send('{"type":"responding","turn_id":"t1"}')
            ..send(
              '{"pending_work":true,"type":"responded","turn_id":"t1","text":"",'
              '"time_to_first_token_ms":90}',
            )
            ..send(
              '{"type":"tool_call.started","tool_call_id":"c1","tool":"issue_refund",'
              '"turn_id":"t1","status":"waiting","started_at":"2026-11-19T09:00:00Z",'
              '"duration_ms":0}',
            )
            ..send(refundCall);
          await until(() => chat.approvals.value.isNotEmpty);
          return (chat, socket);
        }

        // Waiting step payload, then router-cancelled step update.
        await _withRouter((router, agents) async {
          final (chat, socket) = await waitingUnkept(router, agents);
          final step = chat.turnMessages.last.steps.single;
          expect(step.type, 'ai_tool_call');
          expect(step.payload, {
            'id': 'c1',
            'name': 'issue_refund',
            'status': 'awaiting_approval',
            'target_user_id': 'ada',
            'approval': {
              'title': 'Refund order A-1042?',
              'reason': 'it arrived unopened',
              'allow_title': 'Refund',
            },
          });

          socket.send(
            '{"type":"tool_call.finished","tool_call_id":"c1","tool":"issue_refund",'
            '"turn_id":"t1","status":"cancelled","started_at":"2026-11-19T09:00:00Z",'
            '"duration_ms":4000}',
          );
          await until(() => chat.turns.single.toolCalls.single.status.isFinished);
          expect(chat.approvals.value.single.id, 'c1');
          expect(chat.turnMessages.last.steps.single.payload['status'], 'cancelled');
          await chat.close();
        });

        // Allowing transitions step to running; closing while waiting clears isGenerating.
        await _withRouter((router, agents) async {
          final (chat, _) = await waitingUnkept(router, agents);
          chat.decide('c1', allowed: true);
          expect(chat.turnMessages.last.steps.single.payload['status'], 'running');
          await chat.close();
        });

        await _withRouter((router, agents) async {
          final (chat, _) = await waitingUnkept(router, agents);
          await chat.close();
          expect(chat.turnMessages.last.isGenerating, isFalse);
        });
      });

      test(
        'decideShown enforces author and target user authorization before running or declining',
        () async {
          // Forged author (user or another member) and mismatched targetUserId are refused.
          await _withRouter((router, agents) async {
            final ran = <Object?>[];
            agents.setUser(const StreamUser(id: 'ada'), token: () async => 'token');
            final chat = await agents.chat(SessionOptions(tools: [refundTool(ran)]));
            final socket = await router.socket();

            for (final bad in [
              forged(writtenBy: 'ada'),
              forged(writtenBy: 'mallory'),
              forged(writtenBy: 'a1', targetUserId: 'bob'),
            ]) {
              expect(
                () => chat.decideShown(bad, allowed: true),
                throwsA(isA<ConfigurationException>()),
              );
            }
            chat.interrupt();
            expect(await socket.next(), {'type': 'interrupt'});
            expect(ran, isEmpty);

            // Valid agent author + matching targetUserId succeeds and runs.
            chat.decideShown(forged(writtenBy: 'a1', targetUserId: 'ada'), allowed: true);
            expect((await socket.next())['type'], 'tool_approval');
            await until(() => ran.isNotEmpty);
            expect(ran, ['B-9']);
            await chat.close();
          });

          // Session with empty agentId refuses every shown call.
          await _withRouter((router, agents) async {
            final chat = AgentSession(
              Session(id: 's1', createdAt: DateTime.utc(2026), modality: SessionModality.text),
              backend: agents.backend,
              sessions: agents.sessions,
            );
            await chat.start();
            final socket = await router.socket();

            expect(
              () => chat.decideShown(forged(writtenBy: ''), allowed: false),
              throwsA(isA<ConfigurationException>()),
            );
            chat.interrupt();
            expect(await socket.next(), {'type': 'interrupt'});
            await chat.close();
          });

          // Allowed shown call runs locally; declined shown call never runs and reports declined.
          await _withRouter((router, agents) async {
            final ran = <Object?>[];
            final chat = await agents.chat(SessionOptions(tools: [refundTool(ran)]));
            final socket = await router.socket();

            chat.decideShown(shownRefund(), allowed: true);
            expect(await socket.next(), {
              'type': 'tool_approval',
              'tool_call_id': 'c1',
              'allowed': true,
              'request_id': 'm1',
              'turn_id': 't1',
            });
            expect(await socket.next(), {
              'type': 'tool_result',
              'tool_call_id': 'c1',
              'output': 'Refunded A-1042',
              'error': '',
              'request_id': 'm1',
              'turn_id': 't1',
            });
            expect(ran, ['A-1042']);

            chat.decideShown(shownRefund('c2'), allowed: false, summary: 'Kept the order');
            expect(await socket.next(), {
              'type': 'tool_approval',
              'tool_call_id': 'c2',
              'allowed': false,
              'summary': 'Kept the order',
              'request_id': 'm1',
              'turn_id': 't1',
            });
            expect(await socket.next(), {
              'type': 'tool_result',
              'tool_call_id': 'c2',
              'output': '',
              'error': 'The person declined this call.',
              'request_id': 'm1',
              'turn_id': 't1',
            });
            expect(ran, ['A-1042']);
            await chat.close();
          });
        },
      );

      test(
        'decideShown handles server-owned tools, missing arguments, deduplication, and reconnects',
        () async {
          // Server-owned tool sends only tool_approval; missing arguments runs once router sends call.
          await _withRouter((router, agents) async {
            final ran = <Object?>[];
            final chat = await agents.chat(SessionOptions(tools: [refundTool(ran)]));
            final socket = await router.socket();

            chat
              ..decideShown(
                const ShownToolCall(
                  id: 'call-schedule',
                  name: 'schedule_task',
                  arguments: '{"title":"Call mum"}',
                  writtenBy: 'a1',
                  requestId: 'cmd-1',
                  turnId: 't1',
                ),
                allowed: true,
              )
              ..interrupt();
            expect(await socket.next(), {
              'type': 'tool_approval',
              'tool_call_id': 'call-schedule',
              'allowed': true,
              'request_id': 'cmd-1',
              'turn_id': 't1',
            });
            expect(await socket.next(), {'type': 'interrupt'});

            chat.decideShown(
              const ShownToolCall(
                id: 'c1',
                name: 'issue_refund',
                arguments: null,
                writtenBy: 'a1',
                requestId: 'm1',
              ),
              allowed: true,
            );
            expect((await socket.next())['type'], 'tool_approval');
            socket.send(refundCall);
            expect(await socket.next(), {
              'type': 'tool_result',
              'tool_call_id': 'c1',
              'output': 'Refunded A-1042',
              'error': '',
              'request_id': 'm1',
              'turn_id': 't1',
            });
            expect(ran, ['A-1042']);
            expect(chat.approvals.value, isEmpty);
            await chat.close();
          });

          // Deduplication: repeat taps, router re-sending allowed/declined calls, already-ran calls,
          // calls held in approvals, and router-cancelled calls.
          await _withRouter((router, agents) async {
            final ran = <Object?>[];
            final chat = await agents.chat(SessionOptions(tools: [refundTool(ran)]));
            final socket = await router.socket();

            // Triple tap runs once, and subsequent router frames for c1 are ignored.
            chat
              ..decideShown(shownRefund(), allowed: true)
              ..decideShown(shownRefund(), allowed: true)
              ..decideShown(shownRefund(), allowed: false);
            expect((await socket.next())['type'], 'tool_approval');
            expect((await socket.next())['output'], 'Refunded A-1042');
            socket
              ..send(refundCall)
              ..send(approvedRefundCall);
            await _readPast(chat, socket);

            // Declined shown call is not re-prompted when router sends it.
            final declined = shownRefund('c2');
            chat.decideShown(declined, allowed: false);
            expect((await socket.next())['type'], 'tool_approval');
            expect((await socket.next())['type'], 'tool_result');
            socket.send(refundCall.replaceFirst('"c1"', '"c2"'));
            await _readPast(chat, socket);

            // Call that already ran via approved:true is ignored by decideShown.
            socket.send(approvedRefundCall.replaceFirst('"c1"', '"c3"'));
            expect((await socket.next())['output'], 'Refunded A-1042');
            chat.decideShown(shownRefund('c3'), allowed: true);

            // Call already held in approvals uses socket's request/turn/args and cannot repeat.
            socket.send(refundCall.replaceFirst('"c1"', '"c4"'));
            await until(() => chat.approvals.value.isNotEmpty);
            chat.decideShown(
              const ShownToolCall(id: 'c4', name: 'issue_refund', arguments: null, writtenBy: 'a1'),
              allowed: true,
            );
            expect(chat.approvals.value, isEmpty);
            expect(await socket.next(), {
              'type': 'tool_approval',
              'tool_call_id': 'c4',
              'allowed': true,
              'request_id': 'm1',
              'turn_id': 't1',
            });
            expect((await socket.next())['output'], 'Refunded A-1042');
            chat.decideShown(shownRefund('c4'), allowed: true);

            // Cancelled call is ignored by decideShown.
            socket.send(refundCall.replaceFirst('"c1"', '"c5"'));
            await until(() => chat.approvals.value.isNotEmpty);
            socket.send('{"type":"tool_cancel","id":"c5","request_id":"m1","turn_id":"t1"}');
            await until(() => chat.approvals.value.isEmpty);
            chat
              ..decideShown(shownRefund('c5'), allowed: true)
              ..interrupt();

            expect(await socket.next(), {'type': 'interrupt'});
            expect(ran, ['A-1042', 'A-1042', 'A-1042']);
            expect(chat.approvals.value, isEmpty);
            await chat.close();
          });

          // Pending approvals across reconnect: kept when complete:true, cleared when complete:false,
          // and answering while away throws SocketClosedException while keeping the approval.
          await _withRouter((router, agents) async {
            final chat = await agents.chat(SessionOptions(tools: [refundTool([])]));
            chat.reconnection = _quickReconnect;
            final first = await router.socket();
            first.send(refundCall);
            await until(() => chat.approvals.value.isNotEmpty);

            final release = Completer<void>();
            router.holdUpgrades = release.future;
            first.drop();
            await until(() => !chat.isConnected.value);
            expect(() => chat.decide('c1', allowed: true), throwsA(isA<SocketClosedException>()));
            expect(chat.approvals.value.single.id, 'c1');

            release.complete();
            final second = await router.socket(1);
            final resumedComplete = chat.events().first;
            second.send('{"type":"resumed","cursor":"c1","complete":true}');
            await resumedComplete;
            expect(chat.approvals.value.single.id, 'c1');

            second.drop();
            final third = await router.socket(2);
            final resumedGap = chat.events().first;
            third.send('{"type":"resumed","cursor":"c1","complete":false}');
            await resumedGap;
            expect(chat.approvals.value, isEmpty);
            await chat.close();
          });
        },
      );
    });

    group('dynamic tools', () {
      const adding = 'POST /v1/agents/sessions/s1/tools';
      const withdrawing = 'DELETE /v1/agents/sessions/s1/tools/reserve_table';
      final taken = Answer(409, errorJson('conflict', 'tool_exists', 'reserve_table is taken'));
      final noTool = Answer(404, errorJson('not_found', 'not_found', 'no such tool'));
      final now = AgentTool(name: 'now', description: 'The time.', run: (_) async => 'noon');

      Future<({AgentTool Function(String) reserve, Future<String?> Function(TestSocket) probe})>
      makeProbe() async {
        var reservations = 0;
        var probes = 0;
        AgentTool reserve(String where) => AgentTool(
          name: 'reserve_table',
          description: 'Reserve a table.',
          run: (_) async {
            reservations++;
            return 'Reserved $where.';
          },
        );
        Future<String?> probe(TestSocket socket) async {
          final before = reservations;
          probes++;
          final reserving = 'reserve-$probes';
          final telling = 'now-$probes';
          socket
            ..send('{"type":"tool_call","id":"$reserving","name":"reserve_table","arguments":"{}"}')
            ..send('{"type":"tool_call","id":"$telling","name":"now","arguments":"{}"}');
          final answers = <Object?, Map<String, Object?>>{};
          while (!answers.containsKey(telling)) {
            final answer = await socket.next();
            answers[answer['tool_call_id']] = answer;
          }
          if (reservations == before && !answers.containsKey(reserving)) {
            return null;
          }
          final reservation = answers[reserving] ?? await socket.next();
          expect(reservation['tool_call_id'], reserving);
          return reservation['output'] as String;
        }

        return (reserve: reserve, probe: probe);
      }

      test(
        'addTools and removeTool declare schemas, answer calls immediately, and free names',
        () async {
          await _withRouter((router, agents) async {
            final (:reserve, :probe) = await makeProbe();
            final answered = Completer<void>();
            router
              ..answer(adding, const Answer(204))
              ..answer(withdrawing, const Answer(204))
              ..hold(adding, answered.future);
            final chat = await agents.chat(SessionOptions(tools: [now]));
            final socket = await router.socket();

            await chat.addTools(const []);
            final added = chat.addTools([reserve('by the window')]);
            await until(() => router.arrived.any((r) => r.path.endsWith('/tools')));
            expect(router.last(adding).json, {
              'tools': [
                {'name': 'reserve_table', 'description': 'Reserve a table.'},
              ],
            });
            expect(await probe(socket), 'Reserved by the window.');
            answered.complete();
            await added;
            expect(await probe(socket), 'Reserved by the window.');

            await chat.removeTool('reserve_table');
            expect(await probe(socket), isNull);
            await chat.addTool(reserve('elsewhere'));
            expect(await probe(socket), 'Reserved elsewhere.');
            await chat.close();
          });
        },
      );

      test(
        'serializes concurrent tool changes and rolls back 4xx refusals without losing existing tools',
        () async {
          // Refusal on a brand-new name rolls back its handler; concurrent addTools run sequentially.
          await _withRouter((router, agents) async {
            final (:reserve, :probe) = await makeProbe();
            router.answerInTurn(adding, [taken, taken, const Answer(204)]);
            final chat = await agents.chat(SessionOptions(tools: [now]));
            final socket = await router.socket();

            await expectLater(chat.addTools([reserve('here')]), throwsA(isA<RouterException>()));
            expect(await probe(socket), isNull);

            final first = chat.addTools([reserve('here')]);
            final second = chat.addTools([reserve('elsewhere')]);
            await expectLater(first, throwsA(isA<RouterException>()));
            await second;
            expect(await probe(socket), 'Reserved elsewhere.');
            await chat.close();
          });

          // Refusal on an already-owned name leaves the original tool answering.
          await _withRouter((router, agents) async {
            final (:reserve, :probe) = await makeProbe();
            router.answer(adding, taken);
            final chat = await agents.chat(SessionOptions(tools: [now, reserve('here')]));
            final socket = await router.socket();

            await expectLater(
              chat.addTools([reserve('elsewhere')]),
              throwsA(isA<RouterException>()),
            );
            expect(await probe(socket), 'Reserved here.');
            await chat.close();
          });
        },
      );

      test(
        'tracks unsettled add and remove failures and reconciles them on retry or replacement',
        () async {
          List<String> toolRoutes(TestRouter router) => [
            for (final r in router.arrived)
              if (r.path.contains('/tools')) '${r.method} ${r.path}',
          ];

          // Unsettled add (hangUp or 502) keeps answering, withdraws before replacing, and settles on
          // removeTool 404.
          for (final (firstAdd, withdrawAnswer, expectedThrows) in [
            (const Answer.hangUp(), noTool, throwsA(isA<TransportException>())),
            (
              const Answer(502, '<html>bad gateway</html>'),
              const Answer(204),
              throwsA(isA<RouterException>()),
            ),
          ]) {
            await _withRouter((router, agents) async {
              final (:reserve, :probe) = await makeProbe();
              router
                ..answerInTurn(adding, [firstAdd, const Answer(204)])
                ..answer(withdrawing, withdrawAnswer);
              final chat = await agents.chat(SessionOptions(tools: [now]));
              final socket = await router.socket();

              await expectLater(chat.addTools([reserve('here')]), expectedThrows);
              expect(await probe(socket), 'Reserved here.');

              await chat.addTools([reserve('elsewhere')]);
              expect(toolRoutes(router), [adding, withdrawing, adding]);
              expect(await probe(socket), 'Reserved elsewhere.');
              await chat.close();
            });
          }

          // Unsettled add removed when router returns 404 drops handler.
          await _withRouter((router, agents) async {
            final (:reserve, :probe) = await makeProbe();
            router
              ..answer(adding, const Answer.hangUp())
              ..answer(withdrawing, noTool);
            final chat = await agents.chat(SessionOptions(tools: [now]));
            final socket = await router.socket();

            await expectLater(chat.addTools([reserve('here')]), throwsA(isA<TransportException>()));
            await chat.removeTool('reserve_table');
            expect(await probe(socket), isNull);
            await chat.close();
          });

          // Unsettled remove (504 or hangUp) keeps answering until settled by retry removeTool(404)
          // or withdrawn before re-adding.
          for (final (firstRemove, expectedThrows) in [
            (const Answer(504), throwsA(isA<RouterException>())),
            (const Answer.hangUp(), throwsA(isA<TransportException>())),
          ]) {
            await _withRouter((router, agents) async {
              final (:reserve, :probe) = await makeProbe();
              router.answerInTurn(withdrawing, [firstRemove, noTool]);
              final chat = await agents.chat(SessionOptions(tools: [now, reserve('here')]));
              final socket = await router.socket();

              await expectLater(chat.removeTool('reserve_table'), expectedThrows);
              expect(await probe(socket), 'Reserved here.');

              await chat.removeTool('reserve_table');
              expect(await probe(socket), isNull);
              await chat.close();
            });
          }

          await _withRouter((router, agents) async {
            final (:reserve, :probe) = await makeProbe();
            router
              ..answerInTurn(withdrawing, [const Answer.hangUp(), noTool])
              ..answer(adding, const Answer(204));
            final chat = await agents.chat(SessionOptions(tools: [now, reserve('here')]));
            final socket = await router.socket();

            await expectLater(chat.removeTool('reserve_table'), throwsA(isA<TransportException>()));
            await chat.addTools([reserve('elsewhere')]);
            expect(toolRoutes(router), [withdrawing, withdrawing, adding]);
            expect(await probe(socket), 'Reserved elsewhere.');
            await chat.close();
          });
        },
      );
    });

    group('camera frame requests', () {
      final asked = DateTime.utc(2026, 10, 27, 12);

      String frameRequest({
        String id = 'task-1-capture',
        Map<String, Object?>? arguments,
        bool run = true,
        String requestId = '',
        String turnId = '',
      }) => jsonEncode({
        'type': 'tool_call',
        'id': id,
        'name': 'get_video_frames',
        'arguments': jsonEncode(
          arguments ?? {'at_ms': asked.millisecondsSinceEpoch, 'limit': 2, 'source': 'camera'},
        ),
        'request_id': requestId,
        'turn_id': turnId,
        'session_id': 's1',
        'run': run,
      });

      CameraPicture picture(List<int> bytes, DateTime capturedAt) =>
          (jpeg: Uint8List.fromList(bytes), capturedAt: capturedAt);

      String frameIds(Map<String, Object?> result) {
        final output = result['output']! as List<Object?>;
        final words = jsonDecode((output.first! as Map)['text'] as String) as Map;
        return [for (final frame in words['frames'] as List) (frame as Map)['frame_id']].join(',');
      }

      test(
        'answers get_video_frames with sorted JPEGs, monotonic frame ids, and request ids',
        () async {
          await _withRouter((router, agents) async {
            final chat = await agents.chat();
            final before = picture([1], asked.subtract(const Duration(milliseconds: 500)));
            final after = picture([2], asked);
            // Returned newest-first to verify oldest-first sorting.
            chat.camera = (_, _) async => [after, before];
            final socket = await router.socket();

            socket.send(frameRequest());
            expect(await socket.next(), {
              'type': 'tool_result',
              'tool_call_id': 'task-1-capture',
              'output': [
                {
                  'type': 'text',
                  'text': jsonEncode({
                    'clock': 'device_unix_ms',
                    'frames': [
                      {
                        'captured_at_ms': before.capturedAt.millisecondsSinceEpoch,
                        'frame_id': 'camera-1',
                      },
                      {
                        'captured_at_ms': after.capturedAt.millisecondsSinceEpoch,
                        'frame_id': 'camera-2',
                      },
                    ],
                    'source': 'camera',
                  }),
                },
                for (final shown in [before, after])
                  {
                    'type': 'image_url',
                    'image_url': {'url': 'data:image/jpeg;base64,${base64Encode(shown.jpeg)}'},
                  },
              ],
              'error': '',
            });

            // Subsequent request continues numbering and echoes request_id/turn_id.
            chat.camera = (_, _) async => [
              picture([3], asked),
            ];
            socket.send(frameRequest(id: 'task-2-capture', requestId: 'cmd-1', turnId: 't1'));
            final second = await socket.next();
            expect(frameIds(second), 'camera-3');
            expect((second['request_id'], second['turn_id']), ('cmd-1', 't1'));
            await chat.close();
          });
        },
      );

      test('parses and clamps camera request timestamps and frame limits', () async {
        await _withRouter((router, agents) async {
          final chat = await agents.chat();
          (DateTime, int)? asking;
          chat.camera = (at, limit) async {
            asking = (at, limit);
            return const [];
          };
          final socket = await router.socket();

          // Explicit at_ms and limit.
          socket.send(frameRequest(id: 'r1'));
          await socket.next();
          expect(
            (asking!.$1.millisecondsSinceEpoch, asking!.$2),
            (asked.millisecondsSinceEpoch, 2),
          );

          // Missing arguments default to now and 1.
          final beforeDefault = DateTime.now();
          socket.send(frameRequest(id: 'r2', arguments: {}));
          await socket.next();
          expect(asking!.$2, 1);
          expect(asking!.$1.isBefore(beforeDefault), isFalse);

          // High limit clamped to 8, infinite limit clamped to 8, zero clamped to 1.
          socket.send(
            frameRequest(id: 'r3', arguments: {'at_ms': asked.millisecondsSinceEpoch, 'limit': 20}),
          );
          await socket.next();
          expect(asking!.$2, 8);

          socket.send(frameRequest(id: 'r4').replaceFirst(r'\"limit\":2', r'\"limit\":1e400'));
          await socket.next();
          expect(asking!.$2, 8);

          socket.send(
            frameRequest(id: 'r5', arguments: {'at_ms': asked.millisecondsSinceEpoch, 'limit': 0}),
          );
          await socket.next();
          expect(asking!.$2, 1);

          // Out-of-range at_ms falls back to now rather than throwing.
          final beforeOverflow = DateTime.now();
          socket.send(frameRequest(id: 'r6', arguments: {'at_ms': 1e20, 'limit': 1}));
          await socket.next();
          expect(asking!.$1.isBefore(beforeOverflow), isFalse);

          await chat.close();
        });
      });

      test(
        'handles empty captures, camera errors, cancellation, close, run: false, and missing handler',
        () async {
          const nothingRecent =
              'The camera has shown nothing in the last few seconds; ask them to point it at what '
              'they mean again.';

          // Empty capture, throwing camera, run: false, cancellation, and closing mid-capture.
          await _withRouter((router, agents) async {
            final chat = await agents.chat(
              SessionOptions(
                tools: [AgentTool(name: 'now', description: 'The time.', run: (_) async => 'noon')],
              ),
            );
            final socket = await router.socket();

            chat.camera = (_, _) async => const [];
            socket.send(frameRequest(id: 'empty'));
            expect(await socket.next(), {
              'type': 'tool_result',
              'tool_call_id': 'empty',
              'output': nothingRecent,
              'error': '',
            });

            chat.camera = (_, _) async => throw StateError('no camera');
            socket.send(frameRequest(id: 'err'));
            expect((await socket.next())['output'], nothingRecent);

            // run: false is ignored.
            chat.camera = (_, _) async => [
              picture([1], asked),
            ];
            socket
              ..send(frameRequest(id: 'elsewhere', run: false))
              ..send('{"type":"tool_call","id":"c-now-1","name":"now","arguments":"{}"}');
            expect((await socket.next())['tool_call_id'], 'c-now-1');

            // Cancelled mid-capture is not answered.
            final looked = Completer<List<CameraPicture>>();
            chat.camera = (_, _) => looked.future;
            final cancelled = chat.events().firstWhere((e) => e.kind == AgentEventKind.toolCancel);
            socket
              ..send(frameRequest(id: 'cancel-me'))
              ..send('{"type":"tool_cancel","id":"cancel-me","request_id":"","turn_id":""}');
            await cancelled;
            looked.complete([
              picture([1], asked),
            ]);
            socket.send('{"type":"tool_call","id":"c-now-2","name":"now","arguments":"{}"}');
            expect((await socket.next())['tool_call_id'], 'c-now-2');

            // Completing after close sends nothing and throws nothing.
            final asking = Completer<void>();
            final lateLook = Completer<List<CameraPicture>>();
            chat.camera = (_, _) {
              asking.complete();
              return lateLook.future;
            };
            socket.send(frameRequest(id: 'after-close'));
            await asking.future;
            await chat.close();
            lateLook.complete([
              picture([1], asked),
            ]);
            await pumpEventQueue();
            expect(await socket.next(), {'type': 'close'});
            await socket.done;
          });

          // With no camera handler: ignored when absent, or routed to app's own tool of that name.
          await _withRouter((router, agents) async {
            final chat = await agents.chat(
              SessionOptions(
                tools: [AgentTool(name: 'now', description: 'The time.', run: (_) async => 'noon')],
              ),
            );
            final socket = await router.socket();
            socket
              ..send(frameRequest(id: 'no-cam'))
              ..send('{"type":"tool_call","id":"c2","name":"now","arguments":"{}"}');
            expect((await socket.next())['tool_call_id'], 'c2');
            await chat.close();
          });

          await _withRouter((router, agents) async {
            final chat = await agents.chat(
              SessionOptions(
                tools: [
                  AgentTool(
                    name: 'get_video_frames',
                    description: 'What the doorbell saw.',
                    run: (_) async => 'a parcel',
                  ),
                ],
              ),
            );
            final socket = await router.socket();
            socket.send(frameRequest());
            expect((await socket.next())['output'], 'a parcel');
            await chat.close();
          });
        },
      );
    });

    group('socket drops, reconnect, gap recovery, and healthchecks', () {
      test(
        'reconnects after drops, 1011, and text 1012, but stops on 1000 and call 1012',
        () async {
          // Drop reconnects with cursor and resumable=true, showing disconnected/no-failure while
          // upgrading; 1011 and text 1012 also reconnect; 1000 stops permanently.
          await _withRouter((router, agents) async {
            final chat = await agents.chat();
            chat.reconnection = _quickReconnect;
            final first = await router.socket();
            first.send(_delta('Nine', 'c1'));
            await until(() => chat.turns.isNotEmpty);

            final release = Completer<void>();
            router.holdUpgrades = release.future;
            first.drop();
            await until(() => !chat.isConnected.value);
            expect((chat.failure.value, chat.state), (null, ConversationState.responding));

            release.complete();
            final second = await router.socket(1);
            await until(() => chat.isConnected.value);
            expect(router.upgrades.last.query, containsPair('cursor', 'c1'));
            expect(router.upgrades.last.query, containsPair('resumable', 'true'));

            await second.close(1011, 'the relay to the session ended');
            final third = await router.socket(2);
            await until(() => chat.isConnected.value);
            expect(chat.failure.value, isNull);

            await third.closeWith(1012, 'router restarting');
            final fourth = await router.socket(3);
            await until(() => chat.isConnected.value);
            expect(chat.failure.value, isNull);

            final countBeforeEnd = router.upgrades.length;
            await fourth.close(1000, 'the session ended');
            await until(() => chat.hasStopped);
            await Future<void>.delayed(const Duration(milliseconds: 200));
            expect(router.upgrades, hasLength(countBeforeEnd));
          });

          // Call session: 1012 stops with SocketClosedException(1012); drop looks up session first.
          await _withRouter(session: sessionJson(callId: 's1'), (router, agents) async {
            final call = await agents.chat();
            final first = await router.socket();
            await first.closeWith(1012, 'router restarting');
            await until(() => call.hasStopped);
            expect(
              call.failure.value,
              isA<SocketClosedException>().having((e) => e.code, 'code', 1012),
            );
            expect(router.upgrades, hasLength(1));
          });

          await _withRouter(session: sessionJson(callId: 's1'), (router, agents) async {
            router.answerInTurn('GET /v1/agents/sessions/s1', [
              Answer(200, sessionJson(callId: 's1')),
              Answer(200, sessionJson(state: 'ended')),
            ]);
            final call = await agents.chat();
            call.reconnection = _quickReconnect;
            final first = await router.socket();
            first.drop();

            final second = await router.socket(1);
            expect(router.happened.sublist(router.happened.indexOf('GET /v1/agents/sessions/s1')), [
              'GET /v1/agents/sessions/s1',
              'upgraded',
            ]);
            await until(() => call.isConnected.value);

            // Second drop sees state: ended and stops without another upgrade.
            second.drop();
            await until(() => call.hasStopped);
            expect((call.failure.value, router.upgrades.length), (null, 2));
          });
        },
      );

      test(
        'preserves event streams and tracks resume cursors across complete and incomplete gaps',
        () async {
          await _withRouter((router, agents) async {
            final chat = await agents.chat();
            chat.reconnection = _quickReconnect;
            final first = await router.socket();
            final seen = chat.events().map((event) => event.type).take(3).toList();

            // Initial socket's resumed frame is swallowed.
            first
              ..send('{"type":"resumed","cursor":"c0","complete":true}')
              ..send(_delta('Nine', 'c1'));
            await until(() => chat.turns.isNotEmpty);

            first.drop();
            final second = await router.socket(1);
            // Reconnected complete:true keeps previous cursor (c1) rather than advancing to c9.
            second
              ..send('{"type":"resumed","cursor":"c9","complete":true}')
              ..send(_delta(' to five', 'c2'));
            expect(await seen, ['response_delta', 'resumed', 'response_delta']);
            expect(chat.turns.single.text, 'Nine to five');

            // Drop right after resumed(complete: true) asks with c2, not c9.
            second.drop();
            final third = await router.socket(2);
            final resumedComplete = chat.events().first;
            third.send('{"type":"resumed","cursor":"c99","complete":true}');
            await resumedComplete;
            third.drop();

            final fourth = await router.socket(3);
            expect(router.upgrades.last.query, containsPair('cursor', 'c2'));

            // Reconnected complete:false advances cursor to r5.
            final resumedGap = chat.events().first;
            fourth.send('{"type":"resumed","cursor":"r5","complete":false}');
            await resumedGap;
            fourth.drop();

            await router.socket(4);
            expect(router.upgrades.last.query, containsPair('cursor', 'r5'));
            await chat.close();
          });
        },
      );

      test(
        'enforces healthcheck watchdogs, clamps short intervals, and ignores silence without healthchecks',
        () async {
          final previousShortest = shortestHealthcheckInterval;
          shortestHealthcheckInterval = const Duration(milliseconds: 80);
          try {
            await Future.wait([
              // Healthchecks are hidden from events() and silence past 3 intervals triggers reconnect.
              _withRouter((router, agents) async {
                final chat = await agents.chat();
                final first = await router.socket();
                final seen = chat.events().map((event) => event.type).first;

                first
                  ..send('{"type":"healthcheck","interval_ms":80}')
                  ..send(_delta('Nine', 'c1'));
                expect(await seen, 'response_delta');

                await router.socket(1).timeout(const Duration(seconds: 3));
                expect(first.closeCode, 1000);
                expect(router.upgrades.last.query, containsPair('healthcheck', 'true'));
                await chat.close();
              }),

              // Intervals shorter than shortestHealthcheckInterval are clamped to it.
              _withRouter((router, agents) async {
                final chat = await agents.chat();
                final first = await router.socket();
                first.send('{"type":"healthcheck","interval_ms":1}');
                await Future<void>.delayed(const Duration(milliseconds: 120));
                expect((router.upgrades.length, chat.isConnected.value), (1, true));
                await chat.close();
              }),

              // Without any healthcheck, silence never drops the socket.
              _withRouter((router, agents) async {
                final chat = await agents.chat();
                await router.socket();
                await Future<void>.delayed(const Duration(milliseconds: 350));
                expect((router.upgrades.length, chat.isConnected.value), (1, true));
                await chat.close();
              }),
            ]);
          } finally {
            shortestHealthcheckInterval = previousShortest;
          }
        },
      );

      test(
        'backs off repeated drops, resets after steady uptime, and retries indefinitely',
        () async {
          await Future.wait([
            // Backoff grows across immediate drops.
            _withRouter((router, agents) async {
              final chat = await agents.chat();
              chat.reconnection = const Reconnection(
                firstRetry: Duration(milliseconds: 30),
                lastRetry: Duration(milliseconds: 300),
              );
              final watch = Stopwatch()..start();
              var dropped = 0;
              while (watch.elapsed < const Duration(milliseconds: 450)) {
                if (dropped < router.upgrades.length) {
                  (await router.socket(dropped)).drop();
                  dropped++;
                }
                await Future<void>.delayed(const Duration(milliseconds: 5));
              }
              expect(router.upgrades.length, inInclusiveRange(4, 8));
              await chat.close();
            }),

            // Staying open past steadyAfter resets backoff to immediate retry.
            _withRouter((router, agents) async {
              final chat = await agents.chat();
              chat.reconnection = const Reconnection(
                firstRetry: Duration(seconds: 5),
                steadyAfter: Duration(milliseconds: 80),
              );
              final first = await router.socket();
              first.drop();
              final second = await router.socket(1);
              await until(() => chat.isConnected.value);
              await Future<void>.delayed(const Duration(milliseconds: 140));
              final watch = Stopwatch()..start();

              second.drop();
              await router.socket(2);
              expect(watch.elapsed, lessThan(const Duration(seconds: 2)));
              await chat.close();
            }),

            // Keeps trying past lastRetry while router refuses with 503 lookup, then connects.
            _withRouter((router, agents) async {
              router.answer(
                'GET /v1/agents/sessions/s1',
                Answer(503, errorJson('api', 'x', 'busy')),
              );
              final chat = await agents.chat();
              chat.reconnection = _quickReconnect;
              final first = await router.socket();
              router.refuseSockets = true;
              first.drop();
              await Future<void>.delayed(const Duration(milliseconds: 250));
              expect(chat.hasStopped, isFalse);

              router.refuseSockets = false;
              await router.socket(1);
              await until(() => chat.isConnected.value);
              await chat.close();
            }),
          ]);
        },
      );

      test('re-asks interrupted questions once within window and bounds close wait', () async {
        String interrupted(String requestId) =>
            '{"type":"resumed","cursor":"r1","complete":false,'
            '"command":{"request_id":"$requestId","state":"interrupted"}}';

        // Reconnect passes request_id, re-asks once with fresh id without duplicating turn, and
        // never re-asks a third time.
        await _withRouter((router, agents) async {
          router.answer('POST /v1/agents/sessions/s1/responses', Answer(202, responseJson('r1')));
          final chat = await agents.chat();
          chat.reconnection = _quickReconnect;
          final first = await router.socket();
          await chat.responses.create('Where is order 1042?');
          final asked = router.last('POST /v1/agents/sessions/s1/responses').json! as Map;
          first.drop();

          final second = await router.socket(1);
          expect(router.upgrades.last.query, containsPair('request_id', asked['request_id']));
          second.send(interrupted(asked['request_id'] as String));

          await until(() => router.arrived.where((r) => r.path.endsWith('/responses')).length == 2);
          final again = router.last('POST /v1/agents/sessions/s1/responses').json! as Map;
          expect(again['text'], 'Where is order 1042?');
          expect(again['request_id'], isNot(asked['request_id']));
          expect(chat.turns.where((turn) => !turn.speaker.isAgent), hasLength(1));

          second.drop();
          (await router.socket(2)).send(interrupted(again['request_id'] as String));
          await Future<void>.delayed(const Duration(milliseconds: 200));
          expect(router.arrived.where((r) => r.path.endsWith('/responses')), hasLength(2));
          await chat.close();
        });

        // Expired askAgainWithin skips re-asking.
        await _withRouter((router, agents) async {
          router.answer('POST /v1/agents/sessions/s1/responses', Answer(202, responseJson('r1')));
          final chat = await agents.chat();
          chat.reconnection = const Reconnection(askAgainWithin: Duration.zero);
          final first = await router.socket();
          await chat.responses.create('Where is order 1042?');
          final asked = router.last('POST /v1/agents/sessions/s1/responses').json! as Map;
          first.drop();

          (await router.socket(1)).send(interrupted(asked['request_id'] as String));
          await Future<void>.delayed(const Duration(milliseconds: 200));
          expect(router.arrived.where((r) => r.path.endsWith('/responses')), hasLength(1));
          await chat.close();
        });

        // close() waits for in-flight re-ask before sending close frame.
        await _withRouter((router, agents) async {
          router.answer('POST /v1/agents/sessions/s1/responses', Answer(202, responseJson('r1')));
          final chat = await agents.chat();
          final first = await router.socket();
          await chat.responses.create('Where is order 1042?');
          final asked = router.last('POST /v1/agents/sessions/s1/responses').json! as Map;
          final answered = Completer<void>();
          router.hold('POST /v1/agents/sessions/s1/responses', answered.future);
          first.drop();
          final second = await router.socket(1);
          second.send(interrupted(asked['request_id'] as String));
          await until(() => router.happened.where((r) => r.endsWith('/responses')).length == 2);

          var told = false;
          unawaited(second.next().then((_) => told = true));
          final closing = chat.close();
          await Future<void>.delayed(const Duration(milliseconds: 100));
          final toldBefore = told;
          answered.complete();
          await closing;
          expect((toldBefore, told), (false, true));
        });

        // close() bounds waiting for a stalled re-ask by askingAgainLimit.
        await _withRouter((router, agents) async {
          router.answer('POST /v1/agents/sessions/s1/responses', Answer(202, responseJson('r1')));
          final chat = await agents.chat();
          chat.reconnection = const Reconnection(askingAgainLimit: Duration(milliseconds: 200));
          final first = await router.socket();
          await chat.responses.create('Where is order 1042?');
          final asked = router.last('POST /v1/agents/sessions/s1/responses').json! as Map;
          router.hold('POST /v1/agents/sessions/s1/responses', Completer<void>().future);
          first.drop();
          (await router.socket(1)).send(interrupted(asked['request_id'] as String));
          await until(() => router.happened.where((r) => r.endsWith('/responses')).length == 2);

          await chat.close().timeout(const Duration(seconds: 3));
          expect(chat.hasStopped, isTrue);
        });
      });

      test(
        'replays unacknowledged tool results on reconnect and fails commands sent while away',
        () async {
          const call =
              '{"type":"tool_call","id":"c1","name":"lookup","arguments":"{}",'
              '"request_id":"m1","turn_id":"t1"}';

          // Tool finishing while socket is away sends on reconnected socket, and commands sent while
          // away fail with the close reason.
          await _withRouter((router, agents) async {
            final answer = Completer<String>();
            final chat = await agents.chat(
              SessionOptions(
                tools: [
                  AgentTool(name: 'lookup', description: 'Lookup.', run: (_) => answer.future),
                ],
              ),
            );
            chat.reconnection = _quickReconnect;
            final first = await router.socket();
            final called = chat.events().first;
            first.send(call);
            await called;

            final release = Completer<void>();
            router.holdUpgrades = release.future;
            await first.close(1011, 'the relay to the session ended');
            await until(() => !chat.isConnected.value);

            expect(
              () => chat.interrupt(),
              throwsA(
                isA<SocketClosedException>()
                    .having((e) => e.code, 'code', 1011)
                    .having((e) => e.reason, 'reason', 'the relay to the session ended'),
              ),
            );

            answer.complete('shipped');
            release.complete();
            final second = await router.socket(1);
            expect(await second.next(), containsPair('output', 'shipped'));

            // Unacknowledged result is replayed on another drop.
            second.drop();
            final third = await router.socket(2);
            expect(await third.next(), containsPair('output', 'shipped'));
            await chat.close();
          });

          // Results settled by tool_ran, tool_cancel, or tool_call.finished are not replayed.
          for (final ackFrame in [
            '{"type":"tool_ran","tool_call_id":"c1"}',
            '{"type":"tool_cancel","id":"c1"}',
            '{"type":"tool_call.finished","tool_call_id":"c1","tool":"lookup",'
                '"status":"success","turn_id":"t1"}',
          ]) {
            await _withRouter((router, agents) async {
              final chat = await agents.chat(
                SessionOptions(
                  tools: [
                    AgentTool(name: 'lookup', description: 'Lookup.', run: (_) async => 'shipped'),
                  ],
                ),
              );
              final first = await router.socket();
              first.send(call);
              expect(await first.next(), containsPair('output', 'shipped'));
              first
                ..send(ackFrame)
                ..send(_delta('Done', 'c2'));
              await until(() => chat.turns.isNotEmpty);

              first.drop();
              final second = await router.socket(1);
              await until(() => chat.isConnected.value);
              chat.interrupt();
              expect(await second.next(), containsPair('type', 'interrupt'));
              await chat.close();
            });
          }
        },
      );
    });

    group('token renewal, refusal, close races, and sign-out', () {
      test(
        'handles reconnect refusals via token redial, session lookup, 503 retry, and provider errors',
        () async {
          // Refused reconnect redials once with a fresh token before doing a session lookup.
          await _withRouter((router, _) async {
            var tokens = 0;
            final keyed = StreamAgents(url: router.url, apiKey: 'key')
              ..setUser(const StreamUser(id: 'ada'), token: () async => 'tok-${++tokens}');
            try {
              final chat = await keyed.chat();
              final first = await router.socket();
              router.refuseSocketsWith = (upgrade) => upgrade.wsToken == 'tok-1';
              first.drop();

              await router.socket(1);
              expect([for (final u in router.upgrades) u.wsToken], ['tok-1', 'tok-1', 'tok-2']);
              expect(router.arrived.where((r) => r.path == '/v1/agents/sessions/s1'), isEmpty);
              await chat.close();
            } finally {
              keyed.close();
            }
          });

          // Lookup 404 stops with RouterException(404); lookup state:ended stops with failure:null.
          await _withRouter((router, agents) async {
            router.answer(
              'GET /v1/agents/sessions/s1',
              Answer(404, errorJson('not_found', 'session_not_found', 'no such session')),
            );
            final chat = await agents.chat();
            final first = await router.socket();
            router.refuseSockets = true;
            first.drop();
            await until(() => chat.hasStopped);
            expect(
              chat.failure.value,
              isA<RouterException>().having((e) => e.status, 'status', 404),
            );
            expect(chat.state, ConversationState.ended);
          });

          await _withRouter((router, agents) async {
            router.answer('GET /v1/agents/sessions/s1', Answer(200, sessionJson(state: 'ended')));
            final chat = await agents.chat();
            final first = await router.socket();
            router.refuseSockets = true;
            first.drop();
            await until(() => chat.hasStopped);
            expect(chat.failure.value, isNull);
          });

          // Lookup 503 retries until sockets are accepted again.
          await _withRouter((router, agents) async {
            router.answer('GET /v1/agents/sessions/s1', Answer(503, errorJson('api', 'x', 'busy')));
            final chat = await agents.chat();
            chat.reconnection = _quickReconnect;
            final first = await router.socket();
            router.refuseSockets = true;
            first.drop();
            await until(() => router.arrived.any((r) => r.path == '/v1/agents/sessions/s1'));
            router.refuseSockets = false;
            await router.socket(1);
            await until(() => chat.isConnected.value);
            await chat.close();
          });

          // Token provider throwing StateError on reconnect OR on call's lookup stops with no retries.
          for (final isCall in [false, true]) {
            await _withRouter(session: isCall ? sessionJson(callId: 's1') : null, (
              router,
              _,
            ) async {
              var minted = false;
              final keyed = StreamAgents(url: router.url, apiKey: 'key')
                ..setUser(
                  const StreamUser(id: 'ada'),
                  token: () async {
                    if (minted) throw StateError('the app lost its token store');
                    minted = true;
                    return 'tok-1';
                  },
                );
              try {
                if (isCall) {
                  router.answer(
                    'GET /v1/agents/sessions/s1',
                    Answer(401, errorJson('authentication', 'invalid_token', 'token expired')),
                  );
                }
                final chat = await keyed.chat();
                final first = await router.socket();
                if (!isCall) {
                  router.refuseSockets = true;
                }
                first.drop();

                await until(() => chat.hasStopped);
                expect(
                  chat.failure.value,
                  isA<TransportException>().having((e) => e.cause, 'cause', isA<StateError>()),
                );
                final attempts = router.upgrades.length;
                await Future<void>.delayed(const Duration(milliseconds: 200));
                expect(router.upgrades, hasLength(attempts));
              } finally {
                keyed.close();
              }
            });
          }
        },
      );

      test(
        'detaches sessions on sign-out or user switch while keeping same-user token updates',
        () async {
          // clearUser detaches an active session without calling /stop.
          await _withRouter((router, _) async {
            final keyed = StreamAgents(url: router.url, apiKey: 'key')
              ..setUser(const StreamUser(id: 'ada'), token: () async => 'tok-ada');
            try {
              final chat = await keyed.chat();
              final socket = await router.socket();
              keyed.clearUser();
              await socket.done;
              await until(() => chat.hasStopped);
              expect(chat.failure.value, isNull);
              expect(router.happened.where((route) => route.endsWith('/stop')), isEmpty);
            } finally {
              keyed.close();
            }
          });

          // clearUser while reconnecting stops retrying cleanly.
          await _withRouter((router, _) async {
            final keyed = StreamAgents(url: router.url, apiKey: 'key')
              ..setUser(const StreamUser(id: 'ada'), token: () async => 'tok-ada');
            try {
              final chat = await keyed.chat();
              final first = await router.socket();
              final release = Completer<void>();
              router.holdUpgrades = release.future;
              first.drop();
              await until(() => router.upgrades.length == 2);

              keyed.clearUser();
              release.complete();
              await until(() => chat.hasStopped);
              expect(chat.failure.value, isNull);
              expect(router.upgrades, hasLength(2));
            } finally {
              keyed.close();
            }
          });

          // Same user with new token keeps session; different user detaches it.
          await _withRouter((router, _) async {
            final keyed = StreamAgents(url: router.url, apiKey: 'key')
              ..setUser(const StreamUser(id: 'ada'), token: () async => 'tok-ada');
            try {
              final chat = await keyed.chat();
              final socket = await router.socket();

              keyed.setUser(const StreamUser(id: 'ada'), token: () async => 'tok-ada-2');
              await Future<void>.delayed(const Duration(milliseconds: 200));
              expect((chat.hasStopped, chat.isConnected.value), (false, true));

              keyed.setUser(const StreamUser(id: 'bob'), token: () async => 'tok-bob');
              await socket.done;
              await until(() => chat.hasStopped);
              expect((chat.hasStopped, chat.failure.value), (true, null));
            } finally {
              keyed.close();
            }
          });

          // A session opened before any user is set is detached when the first user signs in.
          await _withRouter((router, agents) async {
            final chat = await agents.chat();
            final socket = await router.socket();
            agents.setUser(const StreamUser(id: 'ada'), token: () async => '');
            await socket.done;
            await until(() => chat.hasStopped);
            expect(chat.hasStopped, isTrue);
          });
        },
      );

      test(
        'stops sessions on initial open failure, redacts tokens, and handles close token errors',
        () async {
          // Refused initial socket calls POST /stop (never DELETE) and strips token from error.
          await _withRouter((router, _) async {
            router
              ..answer('POST /v1/agents/sessions/s1/stop', const Answer(204))
              ..refuseSockets = true;
            final keyed = StreamAgents(url: router.url, apiKey: 'key')
              ..setUser(const StreamUser(id: 'ada'), token: () async => 'secret-tok');
            try {
              final error = await keyed.chat().then<Object>(
                (_) => fail('the socket opened'),
                onError: (Object error) => error,
              );
              expect(error, isA<TransportException>());
              expect('$error', allOf(contains('was not upgraded'), isNot(contains('secret-tok'))));
              expect('${(error as TransportException).cause}', isNot(contains('secret-tok')));
              expect(router.last('POST /v1/agents/sessions/s1/stop').method, 'POST');
              expect(router.arrived.where((r) => r.method == 'DELETE'), isEmpty);
            } finally {
              keyed.close();
            }
          });

          // Initial socket unable to get a token stops the created session on the router.
          await _withRouter((router, _) async {
            var issuing = 'tok';
            var down = false;
            var refuseNext = false;
            final keyed = StreamAgents(url: router.url, apiKey: 'key')
              ..setUser(
                const StreamUser(id: 'ada'),
                token: () async {
                  if (down || refuseNext) {
                    refuseNext = false;
                    throw StateError('the token server is unreachable');
                  }
                  return issuing;
                },
              );
            try {
              final created = Completer<void>();
              router
                ..hold('POST /v1/agents/sessions', created.future)
                ..answer(
                  'GET /v1/agents/sessions/s2',
                  Answer(401, errorJson('auth', 'token_expired', 'expired')),
                )
                ..answer('POST /v1/agents/sessions/s1/stop', const Answer(204));
              final opening = keyed.chat();
              await until(() => router.arrived.any((seen) => seen.path == '/v1/agents/sessions'));
              down = true;
              await expectLater(keyed.sessions.get('s2'), throwsStateError);
              down = false;
              issuing = 'tok-2';
              refuseNext = true;
              created.complete();

              await expectLater(opening, throwsStateError);
              expect(
                router.last('POST /v1/agents/sessions/s1/stop').header('Authorization'),
                'Bearer tok-2',
              );
              expect(router.upgrades, isEmpty);
            } finally {
              keyed.close();
            }
          });

          // close() returns past a hanging token provider (fakeAsync) and propagates a TypeError.
          await _withRouter((router, _) async {
            fakeAsync((time) {
              final hanging = StreamAgents(url: router.url, apiKey: 'key')
                ..setUser(const StreamUser(id: 'ada'), token: () => Completer<String>().future);
              final chat = AgentSession(
                Session(id: 's1', createdAt: DateTime.utc(2026), modality: SessionModality.text),
                backend: hanging.backend,
                sessions: hanging.sessions,
              );
              chat.start().ignore();
              var closed = false;
              unawaited(chat.close().then((_) => closed = true));
              time.elapse(const Duration(seconds: 45));
              expect(closed, isTrue);
              hanging.close();
            });

            final buggy = StreamAgents(url: router.url, apiKey: 'key')
              ..setUser(const StreamUser(id: 'ada'), token: () => throw TypeError());
            try {
              final chat = AgentSession(
                Session(id: 's1', createdAt: DateTime.utc(2026), modality: SessionModality.text),
                backend: buggy.backend,
                sessions: buggy.sessions,
              );
              await expectLater(chat.close(), throwsA(isA<TypeError>()));
              expect(chat.state, ConversationState.ended);
            } finally {
              buggy.close();
            }
          });
        },
      );

      test(
        'waits for in-flight upgrades and closes or detaches cleanly during reconnection',
        () async {
          // close() while initial start() upgrade is held waits for upgrade before POST /stop.
          await _withRouter((router, agents) async {
            router.answer('POST /v1/agents/sessions/s1/stop', const Answer(204));
            final upgrade = Completer<void>();
            router.holdUpgrades = upgrade.future;
            final chat = AgentSession(
              Session(id: 's1', createdAt: DateTime.utc(2026), modality: SessionModality.text),
              backend: agents.backend,
              sessions: agents.sessions,
            );
            final starting = chat.start();
            await until(() => router.upgrades.isNotEmpty);

            var closed = false;
            final closing = chat.close().then((_) => closed = true);
            await until(() => chat.state == ConversationState.ended);
            expect(closed, isFalse);

            upgrade.complete();
            await closing;
            await starting;
            expect(router.happened, ['upgraded', 'POST /v1/agents/sessions/s1/stop']);
            expect(chat.isConnected.value, isFalse);
          });

          // close() while reconnecting upgrade is held waits for upgrade before POST /stop.
          await _withRouter((router, agents) async {
            router.answer('POST /v1/agents/sessions/s1/stop', const Answer(204));
            final chat = await agents.chat();
            final first = await router.socket();
            final release = Completer<void>();
            router.holdUpgrades = release.future;
            first.drop();
            await until(() => router.upgrades.length == 2);

            final closing = chat.close();
            await Future<void>.delayed(const Duration(milliseconds: 100));
            release.complete();
            await closing;
            expect((chat.hasStopped, chat.failure.value), (true, null));
            final stop = router.happened.indexOf('POST /v1/agents/sessions/s1/stop');
            expect(stop, greaterThan(router.happened.lastIndexOf('upgraded')));
          });

          // close() while waiting for retry opens no more sockets.
          await _withRouter((router, agents) async {
            router
              ..answer('POST /v1/agents/sessions/s1/stop', const Answer(204))
              ..answer('GET /v1/agents/sessions/s1', Answer(503, errorJson('api', 'x', 'busy')));
            final chat = await agents.chat();
            chat.reconnection = const Reconnection(firstRetry: Duration(milliseconds: 300));
            final first = await router.socket();
            router.refuseSockets = true;
            first.drop();
            await until(() => router.arrived.any((r) => r.path == '/v1/agents/sessions/s1'));
            final attempts = router.upgrades.length;

            await chat.close();
            await Future<void>.delayed(const Duration(milliseconds: 400));
            expect(router.upgrades, hasLength(attempts));
          });

          // Socket dropping while close frame is handled falls back to POST /stop.
          await _withRouter((router, agents) async {
            router.answer('POST /v1/agents/sessions/s1/stop', const Answer(204));
            final chat = await agents.chat();
            final socket = await router.socket();
            socket.onClose = () async => socket.drop();
            await chat.close();
            expect((chat.hasStopped, chat.failure.value), (true, null));
            expect(router.last('POST /v1/agents/sessions/s1/stop').method, 'POST');
          });

          // detach() while reconnecting upgrade is held stops cleanly without POST /stop.
          await _withRouter((router, agents) async {
            final chat = await agents.chat();
            final first = await router.socket();
            router.holdUpgrades = Completer<void>().future;
            first.drop();
            await until(() => !chat.isConnected.value);

            await chat.detach();
            expect(router.happened.where((route) => route.endsWith('/stop')), isEmpty);
            expect(chat.hasStopped, isTrue);
          });
        },
      );
    });

    group('device signals integration', () {
      Future<void> withDevice(
        Future<void> Function(TestRouter router, StreamAgents agents, _Device device) body, {
        Map<String, Object?>? session,
      }) async {
        final device = _Device();
        deviceSignals = () => device;
        try {
          await _withRouter(session: session, (router, agents) => body(router, agents, device));
        } finally {
          deviceSignals = NoopDeviceSignals.new;
        }
      }

      test(
        'wires network loss, recovery, cellular settle, and handovers through DeviceWatch',
        () async {
          // Network lost drops and holds reconnect; network available reconnects; moving networks
          // drops old socket and reconnects immediately.
          await withDevice((router, agents, device) async {
            final chat = await agents.chat();
            chat.reconnection = _quickReconnect;
            final first = await router.socket();
            device
              ..signal(const NetworkAvailable('wifi'))
              ..signal(const NetworkLost('wifi'));
            await first.done;
            await Future<void>.delayed(const Duration(milliseconds: 200));
            expect((router.upgrades.length, chat.isConnected.value), (1, false));

            device.signal(const NetworkAvailable('wifi'));
            final second = await router.socket(1);
            await until(() => chat.isConnected.value);

            device.signal(const NetworkAvailable('mobile', cellular: true));
            await second.done;
            await router.socket(2);
            await until(() => chat.isConnected.value);
            await chat.close();
          });

          // Cellular back after an outage (>handoverWindow) waits for Settled() before reconnecting.
          final previousHandover = handoverWindow;
          handoverWindow = const Duration(milliseconds: 100);
          try {
            await withDevice((router, agents, device) async {
              final chat = await agents.chat();
              await router.socket();
              device
                ..signal(const NetworkAvailable('wifi'))
                ..signal(const NetworkLost('wifi'));
              await Future<void>.delayed(const Duration(milliseconds: 140));

              device.signal(const NetworkAvailable('mobile', cellular: true));
              await Future<void>.delayed(const Duration(milliseconds: 120));
              final settling = router.upgrades.length;
              device.signal(const Settled());

              await router.socket(1);
              expect(settling, 1);
              await chat.close();
            });
          } finally {
            handoverWindow = previousHandover;
          }
        },
      );

      test(
        'wires background grace, foreground wake, call retention, and fresh watch on retry start',
        () async {
          // Brief background keeps socket; GraceOver drops and holds until Foreground.
          await withDevice((router, agents, device) async {
            final chat = await agents.chat();
            chat.reconnection = _quickReconnect;
            final first = await router.socket();

            device
              ..signal(const Background())
              ..signal(const Foreground());
            await Future<void>.delayed(const Duration(milliseconds: 200));
            expect((router.upgrades.length, chat.isConnected.value), (1, true));

            device
              ..signal(const Background())
              ..signal(const GraceOver());
            await first.done;
            await Future<void>.delayed(const Duration(milliseconds: 200));
            expect((router.upgrades.length, chat.isConnected.value), (1, false));

            device.signal(const Foreground());
            final second = await router.socket(1);
            await until(() => chat.isConnected.value);

            // Socket dropped while in background waits until foreground to reconnect.
            device.signal(const Background());
            await second.close(1011, 'the relay to the session ended');
            await Future<void>.delayed(const Duration(milliseconds: 200));
            final whileAway = router.upgrades.length;
            device.signal(const Foreground());
            await router.socket(2);
            expect(whileAway, 2);
            await chat.close();
          });

          // A session on a call keeps its socket across background grace.
          await withDevice(session: sessionJson(callId: 's1'), (router, agents, device) async {
            final call = await agents.chat();
            await router.socket();
            device
              ..signal(const Background())
              ..signal(const GraceOver());
            await Future<void>.delayed(const Duration(milliseconds: 200));
            expect((router.upgrades.length, call.isConnected.value), (1, true));
            await call.close();
          });

          // Retrying start() after a failed start gets a fresh Recovery rather than stale background
          // state.
          await withDevice((router, agents, device) async {
            final held = AgentSession(
              Session(id: 's1', createdAt: DateTime.utc(2026), modality: SessionModality.text),
              backend: agents.backend,
              sessions: agents.sessions,
            );
            router.refuseSockets = true;
            final starting = held.start();
            device
              ..signal(const Background())
              ..signal(const GraceOver());
            await expectLater(starting, throwsA(isA<TransportException>()));
            router.refuseSockets = false;

            await held.start();
            await Future<void>.delayed(const Duration(milliseconds: 200));
            expect(held.isConnected.value, isTrue);
            await held.close();
          });
        },
      );
    });

    group('isOnCall', () {
      const starting = 'POST /v1/agents/sessions/s1/voice';
      final onCall = {...sessionJson(callId: 'agent:s1'), 'mode': 'voice'};

      test('is true for a session opened on its call', () async {
        await _withRouter(session: onCall, (router, agents) async {
          final chat = await agents.chat();

          expect(chat.isOnCall, isTrue);
          await chat.close();
        });
      });

      test('is false for a session opened in writing', () async {
        await _withRouter((router, agents) async {
          final chat = await agents.chat();

          expect(chat.isOnCall, isFalse);
          await chat.close();
        });
      });

      test('starting voice puts the agent on the call', () async {
        await _withRouter((router, agents) async {
          router.answer(starting, Answer(200, onCall));
          final chat = await agents.chat();

          await chat.startVoice();

          expect(chat.isOnCall, isTrue);
          await chat.close();
        });
      });

      test('stopping voice takes the agent off the call', () async {
        await _withRouter(session: onCall, (router, agents) async {
          router.answer('DELETE /v1/agents/sessions/s1/voice', Answer(200, sessionJson()));
          final chat = await agents.chat();

          await chat.stopVoice();

          expect(chat.isOnCall, isFalse);
          await chat.close();
        });
      });

      test('an update says whether the agent is on the call', () async {
        await _withRouter(session: onCall, (router, agents) async {
          router.answer('PATCH /v1/agents/sessions/s1', Answer(200, sessionJson()));
          final chat = await agents.chat();

          await chat.update(title: 'Lisbon');

          expect(chat.isOnCall, isFalse);
          await chat.close();
        });
      });

      test('stopping voice ends a spoken reply still owed, its answer before its joined', () async {
        await _withRouter(session: onCall, (router, agents) async {
          router.answer('DELETE /v1/agents/sessions/s1/voice', Answer(200, sessionJson()));
          final chat = await agents.chat();
          final socket = await router.socket();
          socket
            ..send('{"type":"responding","turn_id":"t1","prompt":"what time is it"}')
            ..send('{"pending_work":true,"type":"responded","turn_id":"t1","text":"It is five."}');
          await until(() => chat.state == ConversationState.responding);

          await chat.stopVoice();
          expect((chat.state, chat.turns.last.isDone), (ConversationState.idle, true));

          socket.send('{"type":"joined","at":"2026-12-04T10:05:00Z","on_call":false}');
          await _readPast(chat, socket);
          expect((chat.isOnCall, chat.state), (false, ConversationState.idle));
          await chat.close();
        });
      });

      test('a joined saying voice stopped elsewhere takes the agent off the call', () async {
        await _withRouter(session: onCall, (router, agents) async {
          final chat = await agents.chat();
          final socket = await router.socket();

          socket.send('{"type":"joined","at":"2026-12-04T10:00:00Z","on_call":false}');

          await until(() => !chat.isOnCall);
          await chat.close();
        });
      });

      test('starting voice after a joined said it stopped puts the agent back on', () async {
        await _withRouter(session: onCall, (router, agents) async {
          router.answer(starting, Answer(200, onCall));
          final chat = await agents.chat();
          final socket = await router.socket();
          socket.send('{"type":"joined","at":"2026-12-04T10:00:00Z","on_call":false}');
          await until(() => !chat.isOnCall);

          await chat.startVoice();

          expect(chat.isOnCall, isTrue);
          await chat.close();
        });
      });

      test('a socket resumed without what it missed reads the call again', () async {
        await _withRouter(session: onCall, (router, agents) async {
          router.answer('GET /v1/agents/sessions/s1', Answer(200, sessionJson()));
          final chat = await agents.chat();
          chat.reconnection = _quickReconnect;
          (await router.socket()).drop();

          // Voice stopped on another device while this socket was away, and the router lost it.
          (await router.socket(1)).send('{"type":"resumed","cursor":"r5","complete":false}');

          await until(() => !chat.isOnCall);
          await chat.close();
        });
      });

      test('a joined read while the session is read again after a resume outranks it', () async {
        await _withRouter(session: onCall, (router, agents) async {
          final read = Completer<void>();
          router.answer('GET /v1/agents/sessions/s1', Answer(200, sessionJson()));
          final chat = await agents.chat();
          chat.reconnection = _quickReconnect;
          (await router.socket()).drop();
          final second = await router.socket(1);
          router.hold('GET /v1/agents/sessions/s1', read.future);
          final looked = router.arrived.where((request) => request.method == 'GET').length;
          second.send('{"type":"resumed","cursor":"r5","complete":false}');
          await until(
            () => router.arrived.where((request) => request.method == 'GET').length > looked,
          );

          // Voice started again on another device while the session was being read.
          final before = chat.conversation.value;
          second.send('{"type":"joined","at":"2026-12-04T10:00:01Z","on_call":true}');
          await until(() => chat.conversation.value != before);
          read.complete();
          // A wait that proves the look-up's answer, which says no call, changes nothing.
          await Future<void>.delayed(const Duration(milliseconds: 200));

          expect(chat.isOnCall, isTrue);
          await chat.close();
        });
      });

      test('a joined read while starting voice was asked outranks its answer', () async {
        await _withRouter((router, agents) async {
          final answered = Completer<void>();
          router
            ..answer(starting, Answer(200, onCall))
            ..hold(starting, answered.future);
          final chat = await agents.chat();
          final socket = await router.socket();

          final started = chat.startVoice();
          await until(() => router.arrived.any((request) => request.path.endsWith('/voice')));
          // Voice started, then stopped on another device, before this answer came.
          final before = chat.conversation.value;
          socket.send('{"type":"joined","at":"2026-12-04T10:00:01Z","on_call":false}');
          await until(() => chat.conversation.value != before);
          answered.complete();
          await started;

          expect(chat.isOnCall, isFalse);
          await chat.close();
        });
      });
    });

    group('unstarted sessions', () {
      AgentSession unstarted(StreamAgents agents) => AgentSession(
        Session(id: 's1', createdAt: DateTime.utc(2026), modality: SessionModality.text),
        backend: agents.backend,
        sessions: agents.sessions,
      );

      test(
        'handles idempotent start, pre-start close/detach, refusal recovery, and unreachable token caching',
        () async {
          // Concurrent start() opens one socket.
          await _withRouter((router, agents) async {
            final chat = unstarted(agents);
            await Future.wait([chat.start(), chat.start()]);
            await router.socket();
            await pumpEventQueue();
            expect((router.upgrades.length, chat.isConnected.value), (1, true));
            await chat.close();
          });

          // Closing while starting, detaching before start, and detaching while waiting for a token
          // all open no socket.
          await _withRouter((router, agents) async {
            router.answer('POST /v1/agents/sessions/s1/stop', const Answer(204));
            final chat = unstarted(agents);
            final started = chat.start();
            await chat.close();
            await started;
            await pumpEventQueue();
            expect(router.upgrades, isEmpty);
            expect((chat.hasStopped, chat.failure.value), (true, null));
            expect(router.last('POST /v1/agents/sessions/s1/stop').method, 'POST');
          });

          await _withRouter((router, agents) async {
            final chat = unstarted(agents);
            await chat.detach();
            await chat.start();
            await pumpEventQueue();
            expect(router.upgrades, isEmpty);
            expect((chat.hasStopped, chat.failure.value), (true, null));
          });

          await _withRouter((router, _) async {
            final token = Completer<String>();
            final keyed = StreamAgents(url: router.url, apiKey: 'key')
              ..setUser(const StreamUser(id: 'ada'), token: () => token.future);
            try {
              final held = unstarted(keyed);
              final started = held.start();
              await held.detach();
              token.complete('tok');
              await started;
              await pumpEventQueue();
              expect(router.upgrades, isEmpty);
              expect((held.hasStopped, held.failure.value), (true, null));
            } finally {
              keyed.close();
            }
          });

          // Refused initial start with no token dials once, leaves state != ended, throws StateError
          // on talk, preserves pre-existing listeners, and succeeds on retry.
          await _withRouter((router, agents) async {
            final chat = unstarted(agents);
            final heard = chat.events().map((event) => event.type).first;
            router.refuseSockets = true;
            await expectLater(chat.start(), throwsA(isA<TransportException>()));
            expect(router.upgrades, hasLength(1));
            expect(chat.state, isNot(ConversationState.ended));
            expect(() => chat.interrupt(), throwsStateError);

            router.refuseSockets = false;
            await chat.start();
            expect(chat.isConnected.value, isTrue);
            (await router.socket()).send('{"type":"responding","turn_id":"t1"}');
            expect(await heard.timeout(const Duration(seconds: 5)), 'responding');
            await chat.close();
          });

          // Unreachable router throws TransportException and keeps its cached token across retries.
          var minted = 0;
          final unreachable = StreamAgents(url: Uri.parse('http://127.0.0.1:9'), apiKey: 'key')
            ..setUser(const StreamUser(id: 'ada'), token: () async => 'token-${++minted}');
          final noAuthUnreachable = StreamAgents(
            url: Uri.parse('http://127.0.0.1:9'),
            customerId: 'acme',
          );
          try {
            await expectLater(
              unstarted(noAuthUnreachable).start(),
              throwsA(isA<TransportException>()),
            );
            final held = unstarted(unreachable);
            await expectLater(held.start(), throwsA(isA<TransportException>()));
            await expectLater(held.start(), throwsA(isA<TransportException>()));
            expect(minted, 1);
          } finally {
            unreachable.close();
            noAuthUnreachable.close();
          }
        },
      );

      test(
        'handles token redial on initial refusal, sign-out races, and close during token refresh',
        () async {
          // Refused initial socket with token redials once with token-2, and stops after two dials
          // if still refused.
          await _withRouter((router, _) async {
            var minted = 0;
            final keyed = StreamAgents(url: router.url, apiKey: 'key')
              ..setUser(const StreamUser(id: 'ada'), token: () async => 'token-${++minted}');
            try {
              final held = unstarted(keyed);
              router.refuseSocketsWith = (upgrade) => upgrade.wsToken == 'token-1';
              await held.start();
              expect(held.isConnected.value, isTrue);
              expect(router.upgrades.last.wsToken, 'token-2');
              await held.close();
            } finally {
              keyed.close();
            }
          });

          await _withRouter((router, _) async {
            var minted = 0;
            final keyed = StreamAgents(url: router.url, apiKey: 'key')
              ..setUser(const StreamUser(id: 'ada'), token: () async => 'token-${++minted}');
            try {
              final held = unstarted(keyed);
              router.refuseSockets = true;
              await expectLater(held.start(), throwsA(isA<TransportException>()));
              expect(router.upgrades.map((u) => u.wsToken), ['token-1', 'token-2']);
            } finally {
              keyed.close();
            }
          });

          // Another user signing in or user signing out while fetching initial token stops session
          // before any socket is dialled.
          for (final signOut in [false, true]) {
            await _withRouter((router, _) async {
              late final StreamAgents keyed;
              keyed = StreamAgents(url: router.url, apiKey: 'key')
                ..setUser(
                  const StreamUser(id: 'ada'),
                  token: () async {
                    if (signOut) {
                      keyed.clearUser();
                    } else {
                      keyed.setUser(const StreamUser(id: 'bob'), token: () async => 'token-bob');
                    }
                    return 'token-ada';
                  },
                );
              try {
                final held = unstarted(keyed);
                router.refuseSockets = true;
                await held.start();
                await until(() => held.hasStopped);
                expect(router.upgrades, isEmpty);
              } finally {
                keyed.close();
              }
            });
          }

          // While waiting on fresh token after refusal: talking throws StateError, and closing dials
          // no more sockets and stays closed.
          for (final closeWhileRefreshing in [false, true]) {
            await _withRouter((router, _) async {
              router.answer('POST /v1/agents/sessions/s1/stop', const Answer(204));
              final fresh = Completer<String>();
              final asked = Completer<void>();
              var minted = 0;
              final keyed = StreamAgents(url: router.url, apiKey: 'key')
                ..setUser(
                  const StreamUser(id: 'ada'),
                  token: () {
                    if (++minted == 1) {
                      return Future.value('token-1');
                    }
                    asked.complete();
                    return fresh.future;
                  },
                );
              try {
                final held = unstarted(keyed);
                router.refuseSocketsWith = (upgrade) => upgrade.wsToken == 'token-1';
                final started = held.start();
                await asked.future;

                if (!closeWhileRefreshing) {
                  expect(held.interrupt, throwsStateError);
                  fresh.complete('token-2');
                  await started;
                  await held.close();
                } else {
                  final closing = held.close();
                  fresh.complete('token-2');
                  await closing;
                  await started;
                  await pumpEventQueue();
                  expect(router.upgrades, hasLength(1));
                  expect((held.hasStopped, held.failure.value), (true, null));
                }
              } finally {
                keyed.close();
              }
            });
          }
        },
      );

      test('supports defaultTimezone, onToolError, typedWithPictures, forwarding getters, and '
          'turnMessagesLive', () async {
        await _withRouter((router, agents) async {
          agents.setUser(const StreamUser(id: 'ada'), token: () async => 'unused');
          var socketIndex = 0;

          // 1. defaultTimezone resolves when options.timezone is null, is skipped on explicit
          //    timezone, and swallows hook errors.
          agents.defaultTimezone = () async => 'Europe/Amsterdam';
          final tz1 = await agents.chat();
          socketIndex++;
          expect(
            (router.last('POST /v1/agents/sessions').json as Map<String, Object?>)['timezone'],
            'Europe/Amsterdam',
          );
          await tz1.close();

          var tzCalled = false;
          agents.defaultTimezone = () async {
            tzCalled = true;
            return 'Europe/Amsterdam';
          };
          final tz2 = await agents.chat(const SessionOptions(timezone: 'America/Denver'));
          socketIndex++;
          expect(tzCalled, isFalse);
          expect(
            (router.last('POST /v1/agents/sessions').json as Map<String, Object?>)['timezone'],
            'America/Denver',
          );
          await tz2.close();

          agents.defaultTimezone = () async => throw StateError('no tz');
          final tz3 = await agents.chat();
          socketIndex++;
          expect(
            (router.last('POST /v1/agents/sessions').json as Map<String, Object?>).containsKey(
              'timezone',
            ),
            isFalse,
          );
          await tz3.close();
          agents.defaultTimezone = null;

          // 2. onToolError formats failures, handles empty/throwing hooks, and clips output.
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
          final err = clipped['error']! as String;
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
            fromJson: (json) => json['label']! as String,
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
          final sub = liveSession.turnMessagesLive.stream.listen(
            snapshots.add,
            onDone: done.complete,
          );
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
        });
      });
    });
  });
}

class _OrderLookup {
  _OrderLookup.fromJson(Map<String, Object?> json)
    : orderId = json['order_id']! as String,
      items = json['items']! as int;

  final String orderId;
  final int items;
}

/// A client whose connection opens only when [open] is called, as one to a router far away or
/// behind a slow network does.
final class _LateClient extends http.BaseClient {
  final _inner = http.Client();
  final _opening = Completer<void>();
  final _connected = Completer<void>();

  /// Opens the late connection, and completes once the request was handed to it.
  Future<void> open() {
    _opening.complete();
    return _connected.future;
  }

  @override
  Future<http.StreamedResponse> send(http.BaseRequest request) async {
    await _opening.future;
    try {
      return await _inner.send(request);
    } finally {
      _connected.complete();
    }
  }

  @override
  void close() => _inner.close();
}

/// A client that sends each request and then fails to decode the answer, as an interceptor
/// that reads responses can.
final class _DecodingClient extends http.BaseClient {
  final _inner = http.Client();

  @override
  Future<http.StreamedResponse> send(http.BaseRequest request) async {
    final response = await _inner.send(request);
    await response.stream.drain<void>();
    throw const FormatException('the answer is not what this client expected');
  }

  @override
  void close() => _inner.close();
}

/// A client that sends a copy of each request rather than the request itself, as a client that
/// logs or retries requests can.
final class _CopyingClient extends http.BaseClient {
  final _inner = http.Client();

  @override
  Future<http.StreamedResponse> send(http.BaseRequest request) {
    final original = request as http.Request;
    final copy = http.Request(original.method, original.url)
      ..followRedirects = original.followRedirects
      ..headers.addAll(original.headers)
      ..bodyBytes = original.bodyBytes;
    return _inner.send(copy);
  }

  @override
  void close() => _inner.close();
}

/// A time limit short enough that a test waiting it out stays quick.
const _shortLimit = Duration(milliseconds: 200);

/// An error that keeps no message of its own, only what it says of itself.
final class _Refusal implements Exception {
  const _Refusal();

  @override
  String toString() => 'the store refused the order';
}

/// A device whose network and app say what the test tells them to.
final class _Device implements DeviceSignals {
  void Function(DeviceSignal signal)? _signal;

  /// Says [signal], as the device would.
  void signal(DeviceSignal signal) => _signal?.call(signal);

  @override
  void listen(void Function(DeviceSignal signal) signal, {required bool Function() onCall}) =>
      _signal = signal;

  @override
  void cancel() => _signal = null;
}
