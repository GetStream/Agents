import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:fake_async/fake_async.dart';
import 'package:http/http.dart' as http;
import 'package:test/test.dart';
import 'package:stream_agents/src/core/backend.dart' show streamClient;
import 'package:stream_agents/src/core/agent_session.dart' show Reconnection;
import 'package:stream_agents/src/core/core.dart';
import 'package:stream_agents/src/core/device_watch.dart';
import 'package:stream_agents/src/core/recovery.dart';
import 'package:stream_agents/src/core/generated/api.dart' as api;
import 'package:stream_agents/src/core/wire.dart';

import 'support/fixtures.dart';
import 'support/router.dart';

void main() {
  late TestRouter router;
  late StreamAgents agents;

  setUp(() async {
    router = await TestRouter.start();
    router.answer('POST /v1/agents/sessions', Answer(201, sessionJson()));
    agents = StreamAgents(url: router.url, customerId: 'acme');
  });

  tearDown(() async {
    agents.close();
    await router.close();
  });

  group('AgentSession', () {
    test('opens the socket as a device, with decisions off, before it returns', () async {
      agents.setUser(const StreamUser(id: 'ada'), token: () async => 'token');
      final chat = await agents.chat();

      expect(chat.isConnected.value, isTrue);
      final upgrade = router.upgrades.single;
      expect(upgrade.path, '/v1/agents/sessions/s1/events');
      expect(upgrade.query, {
        'decisions': 'false',
        'resumable': 'true',
        'healthcheck': 'true',
        'customer_id': 'acme',
        'user_id': 'ada',
        'stream-auth-type': 'jwt',
        'X-Stream-Client': streamClient,
      });
      await chat.close();
    });

    test('opens the socket with a key as the proxy reads a device\'s credential', () async {
      final keyed = StreamAgents(url: router.url, apiKey: 'key')
        ..setUser(StreamUser(id: 'ada'), token: () async => 'tok');
      final chat = await keyed.chat();

      expect(router.upgrades.single.query, {
        'decisions': 'false',
        'resumable': 'true',
        'healthcheck': 'true',
        'api_key': 'key',
        'token': 'tok',
        'authorization': 'tok',
        'stream-auth-type': 'jwt',
        'X-Stream-Client': streamClient,
      });
      await chat.close();
      keyed.close();
    });

    test('shows what was asked at once, and asks with a request rather than a frame', () async {
      router.answer(
        'POST /v1/agents/sessions/s1/responses',
        Answer(202, responseJson('r1', status: 'running')),
      );
      final chat = await agents.chat();

      final asked = chat.responses.create('What are your hours?');

      expect(chat.turns.single.text, 'What are your hours?');
      expect((await asked).id, 'r1');
      expect(router.last('POST /v1/agents/sessions/s1/responses').json, {
        'text': 'What are your hours?',
        'request_id': matches(RegExp(r'^[0-9a-f]{32}$')),
      });
      await chat.close();
    });

    test('takes a question back out of the transcript when the router refuses it', () async {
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
      await chat.close();
    });

    test('a refused question leaves the card being written intact', () async {
      // The person asks while a card streams, and the router refuses the question.
      router.answer(
        'POST /v1/agents/sessions/s1/responses',
        Answer(429, errorJson('rate_limited', 'rate_limited', 'slow down')),
      );
      final chat = await agents.chat();
      final socket = await router.socket();
      socket
        ..send('{"type":"responding","turn_id":"t1"}')
        ..send(
          '{"type":"ui_delta","turn_id":"t1","format":"openui",'
          r'"delta":"root = Card([hdr])\nhdr = CardHea"}',
        );
      await until(() => chat.turns.lastOrNull?.ui != null);

      await expectLater(chat.responses.create('And tomorrow?'), throwsA(isA<RouterException>()));
      socket.send(
        r'{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"der(\"Kaneo\")\n"}',
      );

      await until(() => chat.turns.last.ui?.content.contains('Kaneo') ?? false);
      expect(chat.turns.last.ui?.content, 'root = Card([hdr])\nhdr = CardHeader("Kaneo")');
      await chat.close();
    });

    test('a question answered with a 502 stays for its answer', () async {
      router.answer('POST /v1/agents/sessions/s1/responses', const Answer(502, 'Bad Gateway'));
      final chat = await agents.chat();

      await expectLater(
        chat.responses.create('Where is order 1042?'),
        throwsA(isA<RouterException>().having((e) => e.status, 'status', 502)),
      );

      expect(chat.turns.map((turn) => turn.text), ['Where is order 1042?']);
      await chat.close();
    });

    test('a question whose connection drops once it arrived stays for its answer', () async {
      router.answer('POST /v1/agents/sessions/s1/responses', const Answer.hangUp());
      final chat = await agents.chat();

      await expectLater(
        chat.responses.create('Where is order 1042?'),
        throwsA(isA<TransportException>()),
      );

      expect(router.last('POST /v1/agents/sessions/s1/responses').json, isNotNull);
      expect(chat.turns.map((turn) => turn.text), ['Where is order 1042?']);
      await chat.close();
    });

    test('a question whose answer cannot be read stays for its answer', () async {
      router.answer('POST /v1/agents/sessions/s1/responses', const Answer(202, '{"id":'));
      final chat = await agents.chat();

      await expectLater(
        chat.responses.create('Where is order 1042?'),
        throwsA(isA<UnreadableException>()),
      );

      expect(chat.turns.map((turn) => turn.text), ['Where is order 1042?']);
      await chat.close();
    });

    test('a question that got no answer in time once it was sent stays for its answer', () async {
      final never = Completer<void>();
      addTearDown(never.complete);
      router.hold('POST /v1/agents/sessions/s1/responses', never.future);
      final client = http.Client();
      addTearDown(client.close);
      final chat = AgentSession(
        Session(id: 's1', createdAt: DateTime.utc(2026), modality: SessionModality.text),
        backend: agents.backend,
        sessions: Sessions(
          api.Operations(HttpWire(agents.backend, client, answering: _shortLimit)),
          agents.backend,
        ),
      );

      await expectLater(
        chat.responses.create('Where is order 1042?'),
        throwsA(isA<TransportException>()),
      );

      expect(chat.turns.map((turn) => turn.text), ['Where is order 1042?']);
    });

    test('a question with nothing listening for it is taken back', () async {
      final unreachable = StreamAgents(url: Uri.parse('http://127.0.0.1:1'), customerId: 'acme');
      addTearDown(unreachable.close);
      final chat = AgentSession(
        Session(id: 's1', createdAt: DateTime.utc(2026), modality: SessionModality.text),
        backend: unreachable.backend,
        sessions: unreachable.sessions,
      );

      await expectLater(
        chat.responses.create('Where is order 1042?'),
        throwsA(isA<TransportException>()),
      );

      expect(chat.turns, isEmpty);
    });

    test('a question whose TLS handshake fails is taken back', () async {
      // The router speaks plain HTTP, so a TLS handshake with it fails before anything is sent.
      final tls = StreamAgents(
        url: router.url.replace(scheme: 'https'),
        customerId: 'acme',
      );
      addTearDown(tls.close);
      final chat = AgentSession(
        Session(id: 's1', createdAt: DateTime.utc(2026), modality: SessionModality.text),
        backend: tls.backend,
        sessions: tls.sessions,
      );

      await expectLater(chat.responses.create('Where is order 1042?'), throwsA(anything));

      expect(chat.turns, isEmpty);
    });

    test('a question whose TLS handshake stalls past the time limit is taken back', () async {
      // Takes the connection and never answers the handshake.
      final silent = await ServerSocket.bind(InternetAddress.loopbackIPv4, 0);
      addTearDown(silent.close);
      final accepted = <Socket>[];
      silent.listen(accepted.add);
      addTearDown(() => Future.wait([for (final socket in accepted) socket.close()]));
      final client = http.Client();
      addTearDown(client.close);
      final stalled = Backend(
        url: Uri.parse('https://127.0.0.1:${silent.port}'),
        customerId: 'acme',
      );
      final chat = AgentSession(
        Session(id: 's1', createdAt: DateTime.utc(2026), modality: SessionModality.text),
        backend: stalled,
        sessions: Sessions(
          api.Operations(HttpWire(stalled, client, answering: _shortLimit)),
          stalled,
        ),
      );

      await expectLater(
        chat.responses.create('Where is order 1042?'),
        throwsA(isA<TransportException>()),
      );

      expect(chat.turns, isEmpty);
    });

    test('a question whose connection opens after the time limit is never sent', () async {
      router.answer(
        'POST /v1/agents/sessions/s1/responses',
        Answer(202, responseJson('r1', status: 'running')),
      );
      final slowNetwork = _LateClient();
      addTearDown(slowNetwork.close);
      final chat = AgentSession(
        Session(id: 's1', createdAt: DateTime.utc(2026), modality: SessionModality.text),
        backend: agents.backend,
        sessions: Sessions(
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
    });

    test('a question asked once its client was closed is taken back', () async {
      final closed = StreamAgents(url: router.url, customerId: 'acme')..close();
      final chat = AgentSession(
        Session(id: 's1', createdAt: DateTime.utc(2026), modality: SessionModality.text),
        backend: closed.backend,
        sessions: closed.sessions,
      );

      await expectLater(
        chat.responses.create('Where is order 1042?'),
        throwsA(isA<TransportException>()),
      );

      expect(chat.turns, isEmpty);
    });

    test('a question whose token the app could not give is taken back', () async {
      final keyed = StreamAgents(url: router.url, apiKey: 'key')
        ..setUser(const StreamUser(id: 'ada'), token: () async => throw StateError('signed out'));
      addTearDown(keyed.close);
      final chat = AgentSession(
        Session(id: 's1', createdAt: DateTime.utc(2026), modality: SessionModality.text),
        backend: keyed.backend,
        sessions: keyed.sessions,
      );

      await expectLater(chat.responses.create('Where is order 1042?'), throwsStateError);

      expect(chat.turns, isEmpty);
    });

    test('a question on a session whose id names another path is taken back', () async {
      final chat = AgentSession(
        Session(id: '..', createdAt: DateTime.utc(2026), modality: SessionModality.text),
        backend: agents.backend,
        sessions: agents.sessions,
      );

      await expectLater(
        chat.responses.create('Where is order 1042?'),
        throwsA(isA<ConfigurationException>()),
      );

      expect(chat.turns, isEmpty);
    });

    test('a question whose guest was renewed as somebody new is taken back', () async {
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
          Answer(401, errorJson('authentication', 'unauthenticated', 'the token has expired')),
        );
      final keyed = StreamAgents(url: router.url, apiKey: 'key');
      addTearDown(keyed.close);
      final store = MemoryGuestStore();
      await store.write(
        '{"id":"guest-1","token":"old","refresh_secret":"spent","expires_at":"$later"}',
      );
      keyed.setGuest(await keyed.guestUser(store: store));
      final chat = AgentSession(
        Session(id: 's1', createdAt: DateTime.utc(2026), modality: SessionModality.text),
        backend: keyed.backend,
        sessions: keyed.sessions,
      );

      await expectLater(
        chat.responses.create('Where is order 1042?'),
        throwsA(isA<GuestRenewalException>()),
      );

      expect(chat.turns, isEmpty);
    });

    test('a question whose token the guest service refused is taken back', () async {
      router.answer(
        'POST /v1/agents/guests',
        Answer(503, errorJson('unavailable', 'unavailable', 'try again later')),
      );
      final guests = StreamAgents(url: router.url, apiKey: 'key');
      addTearDown(guests.close);
      final keyed = StreamAgents(url: router.url, apiKey: 'key')
        ..setUser(const StreamUser(id: 'ada'), token: () async => (await guests.guestUser()).token);
      addTearDown(keyed.close);
      final chat = AgentSession(
        Session(id: 's1', createdAt: DateTime.utc(2026), modality: SessionModality.text),
        backend: keyed.backend,
        sessions: keyed.sessions,
      );

      await expectLater(
        chat.responses.create('Where is order 1042?'),
        throwsA(isA<RouterException>().having((e) => e.status, 'status', 503)),
      );

      expect(chat.turns, isEmpty);
    });

    test('a question whose token the guest service answered unreadably is taken back', () async {
      router.answer('POST /v1/agents/guests', const Answer(201, '{"id":'));
      final guests = StreamAgents(url: router.url, apiKey: 'key');
      addTearDown(guests.close);
      final keyed = StreamAgents(url: router.url, apiKey: 'key')
        ..setUser(const StreamUser(id: 'ada'), token: () async => (await guests.guestUser()).token);
      addTearDown(keyed.close);
      final chat = AgentSession(
        Session(id: 's1', createdAt: DateTime.utc(2026), modality: SessionModality.text),
        backend: keyed.backend,
        sessions: keyed.sessions,
      );

      await expectLater(
        chat.responses.create('Where is order 1042?'),
        throwsA(isA<UnreadableException>()),
      );

      expect(chat.turns, isEmpty);
    });

    test('a question whose token request lost its connection is taken back', () async {
      router.answer('POST /v1/agents/guests', const Answer.hangUp());
      final guests = StreamAgents(url: router.url, apiKey: 'key');
      addTearDown(guests.close);
      final keyed = StreamAgents(url: router.url, apiKey: 'key')
        ..setUser(const StreamUser(id: 'ada'), token: () async => (await guests.guestUser()).token);
      addTearDown(keyed.close);
      final chat = AgentSession(
        Session(id: 's1', createdAt: DateTime.utc(2026), modality: SessionModality.text),
        backend: keyed.backend,
        sessions: keyed.sessions,
      );

      await expectLater(
        chat.responses.create('Where is order 1042?'),
        throwsA(isA<TransportException>()),
      );

      expect(chat.turns, isEmpty);
    });

    test('a question sent through a client that copies requests stays when it drops', () async {
      router.answer('POST /v1/agents/sessions/s1/responses', const Answer.hangUp());
      final copying = _CopyingClient();
      addTearDown(copying.close);
      final copied = StreamAgents(url: router.url, customerId: 'acme', httpClient: copying);
      addTearDown(copied.close);
      final chat = AgentSession(
        Session(id: 's1', createdAt: DateTime.utc(2026), modality: SessionModality.text),
        backend: copied.backend,
        sessions: copied.sessions,
      );

      await expectLater(
        chat.responses.create('Where is order 1042?'),
        throwsA(isA<TransportException>()),
      );

      expect(router.last('POST /v1/agents/sessions/s1/responses').json, isNotNull);
      expect(chat.turns.map((turn) => turn.text), ['Where is order 1042?']);
    });

    test('a question whose client fails to decode the answer stays for it', () async {
      router.answer(
        'POST /v1/agents/sessions/s1/responses',
        Answer(202, responseJson('r1', status: 'running')),
      );
      final decoding = _DecodingClient();
      addTearDown(decoding.close);
      final decoded = StreamAgents(url: router.url, customerId: 'acme', httpClient: decoding);
      addTearDown(decoded.close);
      final chat = AgentSession(
        Session(id: 's1', createdAt: DateTime.utc(2026), modality: SessionModality.text),
        backend: decoded.backend,
        sessions: decoded.sessions,
      );

      await expectLater(
        chat.responses.create('Where is order 1042?'),
        throwsA(isA<TransportException>()),
      );

      expect(router.last('POST /v1/agents/sessions/s1/responses').json, isNotNull);
      expect(chat.turns.map((turn) => turn.text), ['Where is order 1042?']);
    });

    test('a question whose token the app could not renew after a refusal is taken back', () async {
      router.answer(
        'POST /v1/agents/sessions/s1/responses',
        Answer(401, errorJson('unauthorized', 'token_expired', 'the token has expired')),
      );
      final tokens = ['tok'];
      final keyed = StreamAgents(url: router.url, apiKey: 'key')
        ..setUser(
          const StreamUser(id: 'ada'),
          token: () async => tokens.isEmpty ? throw StateError('signed out') : tokens.removeAt(0),
        );
      addTearDown(keyed.close);
      final chat = AgentSession(
        Session(id: 's1', createdAt: DateTime.utc(2026), modality: SessionModality.text),
        backend: keyed.backend,
        sessions: keyed.sessions,
      );

      await expectLater(chat.responses.create('Where is order 1042?'), throwsStateError);

      expect(router.last('POST /v1/agents/sessions/s1/responses').json, isNotNull);
      expect(chat.turns, isEmpty);
    });

    test('names each question with a fresh request id, one that shows an image too', () async {
      router.answer('POST /v1/agents/sessions/s1/responses', Answer(202, responseJson('r1')));
      final chat = await agents.chat();

      await chat.responses.create('Hello');
      final first = router.last('POST /v1/agents/sessions/s1/responses').json as Map;
      await chat.responses.create('Hello');
      final again = router.last('POST /v1/agents/sessions/s1/responses').json as Map;
      await chat.responses.create('Look', images: [const AgentImage('data:image/png;base64,AAAA')]);
      final shown = router.last('POST /v1/agents/sessions/s1/responses').json as Map;

      expect(first['request_id'], matches(RegExp(r'^[0-9a-f]{32}$')));
      expect(again['request_id'], matches(RegExp(r'^[0-9a-f]{32}$')));
      expect(again['request_id'], isNot(first['request_id']));
      expect(shown['request_id'], matches(RegExp(r'^[0-9a-f]{32}$')));
      expect(shown['request_id'], isNot(again['request_id']));
      await chat.close();
    });

    test('folds the router frames into the transcript and the state', () async {
      final chat = await agents.chat();
      final socket = await router.socket();

      socket
        ..send('{"type":"responding","turn_id":"t1","participant":{},"prompt":"hi"}')
        ..send('{"type":"response_delta","turn_id":"t1","text":"Nine"}')
        ..send(
          '{"pending_work":false,"type":"responded","turn_id":"t1","text":"Nine to five.","time_to_first_token_ms":90}',
        );

      await until(() => chat.turns.isNotEmpty && chat.state == ConversationState.idle);
      expect(chat.turns.single.text, 'Nine to five.');
      await chat.close();
    });

    test('a widget building from the conversation sees each change as it lands', () async {
      final chat = await agents.chat();
      final socket = await router.socket();
      final states = <ConversationState>[];
      final subscription = chat.conversation.stream.listen((c) => states.add(c.state));

      socket.send('{"type":"responding","turn_id":"t1"}');
      socket.send('{"type":"responded","turn_id":"t1","text":"Hi."}');

      await until(() => states.length >= 3);
      expect(states, [
        ConversationState.idle,
        ConversationState.responding,
        ConversationState.idle,
      ]);
      await subscription.cancel();
      await chat.close();
    });

    test('skips a frame it cannot read rather than ending the conversation', () async {
      final chat = await agents.chat();
      final socket = await router.socket();

      socket
        ..send('not json')
        ..send('{"no":"type"}')
        ..send('{"type":"response_delta","turn_id":"t1","text":"still here"}');

      await until(() => chat.turns.isNotEmpty);
      expect(chat.turns.single.text, 'still here');
      expect(chat.isConnected.value, isTrue);
      await chat.close();
    });

    test('runs a tool on this side and answers the model with what it returned', () async {
      final asked = <Object?>[];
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
          ],
        ),
      );
      final socket = await router.socket();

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
      await chat.close();
    });

    test('tells the model a tool did not work, since it is mid-sentence waiting', () async {
      final chat = await agents.chat(
        SessionOptions(
          tools: [
            AgentTool(
              name: 'lookup_order',
              description: 'Look up an order.',
              run: (_) async => throw StateError('the order service is down'),
            ),
          ],
        ),
      );
      final socket = await router.socket();

      socket.send('{"type":"tool_call","id":"c1","name":"lookup_order","arguments":"{}"}');

      final result = await socket.next();
      expect(result['output'], '');
      expect(result['error'], contains('the order service is down'));
      await chat.close();
    });

    test('a typed tool runs on the arguments its fromJson read', () async {
      final chat = await agents.chat(
        SessionOptions(
          tools: [
            AgentTool.typed<_OrderLookup>(
              name: 'lookup_order',
              description: 'Look up an order.',
              fromJson: _OrderLookup.fromJson,
              run: (lookup) async => 'Order ${lookup.orderId}: ${lookup.items} items.',
            ),
          ],
        ),
      );
      final socket = await router.socket();

      socket.send(
        '{"type":"tool_call","id":"c1","name":"lookup_order",'
        r'"arguments":"{\"order_id\":\"A-1042\",\"items\":2}"}',
      );

      final result = await socket.next();
      expect(result['output'], 'Order A-1042: 2 items.');
      expect(result['error'], '');
      await chat.close();
    });

    test('tells the model a typed tool failed when its arguments do not read', () async {
      final ran = <_OrderLookup>[];
      final chat = await agents.chat(
        SessionOptions(
          tools: [
            AgentTool.typed<_OrderLookup>(
              name: 'lookup_order',
              description: 'Look up an order.',
              fromJson: _OrderLookup.fromJson,
              run: (lookup) async {
                ran.add(lookup);
                return 'found';
              },
            ),
          ],
        ),
      );
      final socket = await router.socket();

      socket
        ..send(
          '{"type":"tool_call","id":"missing","name":"lookup_order",'
          r'"arguments":"{\"items\":2}"}',
        )
        ..send(
          '{"type":"tool_call","id":"wrong_type","name":"lookup_order",'
          r'"arguments":"{\"order_id\":\"A-1042\",\"items\":\"two\"}"}',
        );

      final results = {
        for (final result in [await socket.next(), await socket.next()])
          result['tool_call_id']: result,
      };
      for (final result in results.values) {
        expect(result['output'], '');
        expect(result['error'], isNotEmpty);
      }
      expect(results.keys, unorderedEquals(['missing', 'wrong_type']));
      expect(ran, isEmpty);
      await chat.close();
    });

    test('answers with pictures as parts beside the words', () async {
      final chat = await agents.chat(
        SessionOptions(
          tools: [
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
          ],
        ),
      );
      final socket = await router.socket();

      socket.send('{"type":"tool_call","id":"c1","name":"photograph_room","arguments":"{}"}');

      expect(await socket.next(), {
        'type': 'tool_result',
        'tool_call_id': 'c1',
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
      await chat.close();
    });

    test(
      'a picture tool with nothing to show answers in words, and with no words in pictures alone',
      () async {
        final chat = await agents.chat(
          SessionOptions(
            tools: [
              AgentTool.withPictures(
                name: 'words',
                description: 'Words only.',
                run: (_) async => const ToolOutput(text: 'nothing in view'),
              ),
              AgentTool.withPictures(
                name: 'picture',
                description: 'A picture only.',
                run: (_) async =>
                    const ToolOutput(images: [AgentImage('https://example.com/a.jpg')]),
              ),
            ],
          ),
        );
        final socket = await router.socket();

        socket.send('{"type":"tool_call","id":"c1","name":"words","arguments":"{}"}');
        final words = await socket.next();
        socket.send('{"type":"tool_call","id":"c2","name":"picture","arguments":"{}"}');

        expect(words['output'], 'nothing in view');
        expect((await socket.next())['output'], [
          {
            'type': 'image_url',
            'image_url': {'url': 'https://example.com/a.jpg'},
          },
        ]);
        await chat.close();
      },
    );

    test('interrupts the current reply', () async {
      final chat = await agents.chat();
      final socket = await router.socket();

      chat.interrupt();

      expect(await socket.next(), {'type': 'interrupt'});
      await chat.close();
      expect(await socket.next(), {'type': 'close'});
    });

    test('interrupts only the reply answering a request', () async {
      final chat = await agents.chat();
      final socket = await router.socket();

      chat.interrupt(requestId: 'm1');

      expect(await socket.next(), {'type': 'interrupt', 'request_id': 'm1'});
      await chat.close();
      expect(await socket.next(), {'type': 'close'});
    });

    test('a picture tool that asks first sends its pictures once allowed', () async {
      final chat = await agents.chat(
        SessionOptions(
          tools: [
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
      final socket = await router.socket();

      socket.send(
        '{"type":"tool_call","id":"c1","name":"photograph_room","arguments":"{}",'
        '"request_id":"m1","turn_id":"t1"}',
      );
      await until(() => chat.approvals.value.isNotEmpty);
      chat.decide('c1', allowed: true);

      expect((await socket.next())['type'], 'tool_approval');
      expect(await socket.next(), {
        'type': 'tool_result',
        'tool_call_id': 'c1',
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
      await chat.close();
    });

    test('a picture tool that throws tells the model it did not work', () async {
      final chat = await agents.chat(
        SessionOptions(
          tools: [
            AgentTool.withPictures(
              name: 'photograph_room',
              description: 'Take a photo of the room.',
              run: (_) async => throw StateError('the camera is off'),
            ),
          ],
        ),
      );
      final socket = await router.socket();

      socket.send('{"type":"tool_call","id":"c1","name":"photograph_room","arguments":"{}"}');

      final result = await socket.next();
      expect(result['output'], '');
      expect(result['error'], contains('the camera is off'));
      await chat.close();
    });

    test("repeats a request's ids, so no other request can adopt the result", () async {
      final chat = await agents.chat(
        SessionOptions(
          tools: [AgentTool(name: 'now', description: 'The time.', run: (_) async => 'noon')],
        ),
      );
      final socket = await router.socket();

      socket.send(
        '{"type":"tool_call","id":"c1","name":"now","arguments":"{}","request_id":"cmd-1","turn_id":"t1"}',
      );

      expect(await socket.next(), {
        'type': 'tool_result',
        'tool_call_id': 'c1',
        'output': 'noon',
        'error': '',
        'request_id': 'cmd-1',
        'turn_id': 't1',
      });
      await chat.close();
    });

    test('leaves a tool it does not have for whoever does, rather than answering first', () async {
      final chat = await agents.chat(
        SessionOptions(
          tools: [AgentTool(name: 'mine', description: 'Mine.', run: (_) async => 'mine')],
        ),
      );
      final socket = await router.socket();

      socket
        ..send('{"type":"tool_call","id":"c1","name":"somebody_elses","arguments":"{}"}')
        ..send('{"type":"tool_call","id":"c2","name":"mine","arguments":"{}"}');

      expect((await socket.next())['tool_call_id'], 'c2');
      await chat.close();
    });

    test(
      'a call meant for another watcher is not run, and one approved by voice is not asked again',
      () async {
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

        socket
          ..send(
            '{"type":"tool_call","id":"elsewhere","name":"lookup_order","arguments":"{}","run":false}',
          )
          ..send(
            '{"type":"tool_call","id":"approved","name":"issue_refund","arguments":"{}","approved":true}',
          )
          ..send('{"type":"tool_call","id":"here","name":"lookup_order","arguments":"{}"}');

        final answered = {
          (await socket.next())['tool_call_id'],
          (await socket.next())['tool_call_id'],
        };
        expect(answered, {'approved', 'here'});
        expect(ran, ['refund']);
        expect(chat.approvals.value, isEmpty);
        await chat.close();
      },
    );

    test('a call the router says this device runs is run and answered', () async {
      final chat = await agents.chat(
        SessionOptions(
          tools: [
            AgentTool(
              name: 'lookup_order',
              description: 'Look up an order.',
              run: (_) async => 'found',
            ),
          ],
        ),
      );
      final socket = await router.socket();

      socket.send(
        '{"type":"tool_call","id":"here","name":"lookup_order","arguments":"{}","run":true}',
      );

      final result = await socket.next();
      expect(result['tool_call_id'], 'here');
      expect(result['output'], 'found');
      await chat.close();
    });

    test('a call with no run flag, as an older router sends it, is run and answered', () async {
      final chat = await agents.chat(
        SessionOptions(
          tools: [
            AgentTool(
              name: 'lookup_order',
              description: 'Look up an order.',
              run: (_) async => 'found',
            ),
          ],
        ),
      );
      final socket = await router.socket();

      socket.send('{"type":"tool_call","id":"here","name":"lookup_order","arguments":"{}"}');

      final result = await socket.next();
      expect(result['tool_call_id'], 'here');
      expect(result['output'], 'found');
      await chat.close();
    });

    test('the events show a call meant for another watcher as not this device\'s to run', () async {
      final chat = await agents.chat();
      final socket = await router.socket();
      final seen = chat.events().firstWhere((event) => event.kind == AgentEventKind.toolCall);

      socket.send(
        '{"type":"tool_call","id":"elsewhere","name":"lookup_order","arguments":"{}","run":false}',
      );

      expect((await seen).toolCall!.run, isFalse);
      await chat.close();
    });

    test('a handler hears its kind of event until it is cancelled', () async {
      final chat = await agents.chat();
      final socket = await router.socket();
      final progress = <String>[];
      final finished = <String>[];
      late StreamSubscription<AgentEvent> first;
      first = chat.on(AgentEventKind.toolCallProgress, (event) {
        progress.add(event['progress'] as String);
        first.cancel();
      });
      chat.on(
        AgentEventKind.toolCallFinished,
        (event) => finished.add(event['tool_call_id'] as String),
      );
      const call =
          '"tool_call_id":"c1","tool":"search_flights","turn_id":"t1",'
          '"started_at":"2026-11-18T12:00:00Z"';

      socket
        ..send(
          '{"type":"tool_call.progress",$call,"status":"in_progress","duration_ms":100,'
          '"progress":"Searching for flights"}',
        )
        ..send(
          '{"type":"tool_call.progress",$call,"status":"in_progress","duration_ms":200,'
          '"progress":"Comparing prices"}',
        )
        ..send('{"type":"tool_call.finished",$call,"status":"success","duration_ms":300}');
      await until(() => finished.isNotEmpty);

      expect(progress, ['Searching for flights']);
      expect(finished, ['c1']);
      await chat.close();
    });

    test("each turn shows its calls' last state as the router reported it", () async {
      final chat = await agents.chat();
      final socket = await router.socket();
      const call =
          '"tool_call_id":"c1","tool":"search_flights","turn_id":"t1","display_title":"Searching flights",'
          '"started_at":"2026-11-18T12:00:00Z"';

      socket
        ..send('{"type":"tool_call.started",$call,"status":"waiting","duration_ms":0}')
        ..send(
          '{"type":"tool_call.progress",$call,"status":"in_progress","duration_ms":100,'
          '"progress":"Searching for flights","approved_at":"2026-11-18T12:00:00.1Z"}',
        )
        ..send(
          '{"type":"tool_call.progress",$call,"status":"in_progress","duration_ms":200,'
          '"progress":"Comparing prices","custom":{"cheapest":129},"approved_at":"2026-11-18T12:00:00.1Z"}',
        )
        ..send(
          '{"type":"tool_call.finished",$call,"status":"success","duration_ms":300,'
          '"custom":{"cheapest":129},"approved_at":"2026-11-18T12:00:00.1Z"}',
        )
        ..send(
          '{"type":"tool_call.started","tool_call_id":"c2","tool":"list_issues","turn_id":"t2",'
          '"status":"in_progress","started_at":"2026-11-18T12:00:01Z","duration_ms":0}',
        )
        ..send(
          '{"type":"tool_call.progress","tool_call_id":"c3","tool":"read_issues","turn_id":"t2",'
          '"display_title":"Reading issues","status":"in_progress","progress":"Reading 12 issues",'
          '"started_at":"2026-11-18T12:00:02Z","duration_ms":0}',
        );
      await until(() => chat.turns.length == 2 && chat.turns.last.toolCalls.length == 2);

      final last = chat.turns.first.toolCalls.single;
      expect(last.status, ToolCallStatus.success);
      expect(last.duration, const Duration(milliseconds: 300));
      expect(last.progress, '', reason: 'the finished frame carries the whole state');
      expect(last.approvedAt, DateTime.utc(2026, 11, 18, 12, 0, 0, 100));
      expect(last.displayTitle, 'Searching flights');
      expect(last.custom, {'cheapest': 129});
      expect(chat.turns.last.toolCalls.map((call) => call.title), [
        'list_issues',
        'Reading 12 issues',
      ]);
      expect(chat.turns.last.toolCalls.last.custom, isEmpty);
      await chat.close();
    });

    test('a tool call the router cancelled is not answered', () async {
      final release = Completer<String>();
      final chat = await agents.chat(
        SessionOptions(
          tools: [
            AgentTool(name: 'slow', description: 'Slow.', run: (_) => release.future),
            AgentTool(name: 'fast', description: 'Fast.', run: (_) async => 'fast'),
          ],
        ),
      );
      final socket = await router.socket();
      final cancelled = chat.events().firstWhere(
        (event) => event.kind == AgentEventKind.toolCancel,
      );

      socket
        ..send('{"type":"tool_call","id":"c1","name":"slow","arguments":"{}"}')
        ..send('{"type":"tool_cancel","id":"c1","request_id":"","turn_id":""}');
      await cancelled;
      release.complete('too late');
      socket.send('{"type":"tool_call","id":"c2","name":"fast","arguments":"{}"}');

      expect((await socket.next())['tool_call_id'], 'c2');
      await chat.close();
    });

    group('a cancelled tool call', () {
      late Completer<void> running;
      late Completer<bool> told;

      // A tool that waits for its call to be cancelled, and says whether it reads as cancelled.
      AgentTool waiting() => AgentTool(
        name: 'slow',
        description: 'Slow.',
        run: (_) async {
          running.complete();
          await AgentTool.cancelled;
          told.complete(AgentTool.isCancelled);
          return 'too late';
        },
      );

      setUp(() {
        running = Completer();
        told = Completer();
      });

      test('tells the tool when the router cancels it', () async {
        final chat = await agents.chat(SessionOptions(tools: [waiting()]));
        final socket = await router.socket();

        socket.send('{"type":"tool_call","id":"c1","name":"slow","arguments":"{}"}');
        await running.future;
        socket.send('{"type":"tool_cancel","id":"c1","request_id":"","turn_id":""}');

        expect(await told.future.timeout(const Duration(seconds: 5)), isTrue);
        await chat.close();
      });

      test('is not run when its call arrives after its cancellation', () async {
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
            ],
          ),
        );
        final socket = await router.socket();

        socket
          ..send('{"type":"tool_cancel","id":"c1","request_id":"","turn_id":""}')
          ..send(
            '{"type":"tool_call","id":"c1","name":"lookup",'
            r'"arguments":"{\"order_id\":\"A-1\"}"}',
          )
          ..send(
            '{"type":"tool_call","id":"c2","name":"lookup",'
            r'"arguments":"{\"order_id\":\"A-2\"}"}',
          );

        expect(await socket.next(), containsPair('tool_call_id', 'c2'));
        expect(ran, ['A-2']);
        await chat.close();
      });

      test('leaves the other calls running here uncancelled', () async {
        final release = Completer<void>();
        final chat = await agents.chat(
          SessionOptions(
            tools: [
              waiting(),
              AgentTool(
                name: 'other',
                description: 'Other.',
                run: (_) async {
                  await release.future;
                  return AgentTool.isCancelled ? 'cancelled' : 'done';
                },
              ),
            ],
          ),
        );
        final socket = await router.socket();

        socket
          ..send('{"type":"tool_call","id":"c1","name":"slow","arguments":"{}"}')
          ..send('{"type":"tool_call","id":"c2","name":"other","arguments":"{}"}');
        await running.future;
        socket.send('{"type":"tool_cancel","id":"c1","request_id":"","turn_id":""}');
        await told.future;
        release.complete();

        expect(await socket.next(), containsPair('output', 'done'));
        await chat.close();
      });

      test('tells the tool when the session closes', () async {
        final chat = await agents.chat(SessionOptions(tools: [waiting()]));
        final socket = await router.socket();

        socket.send('{"type":"tool_call","id":"c1","name":"slow","arguments":"{}"}');
        await running.future;
        await chat.close();

        expect(await told.future.timeout(const Duration(seconds: 5)), isTrue);
      });

      test('tells the tool when the session closes, before the router hangs up', () async {
        final chat = await agents.chat(SessionOptions(tools: [waiting()]));
        final socket = await router.socket();
        bool? toldAtClose;
        socket.onClose = () {
          toldAtClose = told.isCompleted;
          return socket.close(1000, 'the session ended');
        };

        socket.send('{"type":"tool_call","id":"c1","name":"slow","arguments":"{}"}');
        await running.future;
        await chat.close();

        expect(toldAtClose, isTrue);
      });

      test('is not run when it arrives while the session closes', () async {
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

      test('tells the tool when the session detaches', () async {
        final chat = await agents.chat(SessionOptions(tools: [waiting()]));
        final socket = await router.socket();

        socket.send('{"type":"tool_call","id":"c1","name":"slow","arguments":"{}"}');
        await running.future;
        await chat.detach();

        expect(await told.future.timeout(const Duration(seconds: 5)), isTrue);
      });

      test('tells the tool when the socket stops for good', () async {
        router.answer(
          'GET /v1/agents/sessions/s1',
          Answer(404, errorJson('not_found', 'session_not_found', 'no such session')),
        );
        final chat = await agents.chat(SessionOptions(tools: [waiting()]));
        final socket = await router.socket();

        socket.send('{"type":"tool_call","id":"c1","name":"slow","arguments":"{}"}');
        await running.future;
        // Refused back, and looked up as gone: not a drop the socket is opened again after.
        router.refuseSockets = true;
        socket.drop();

        expect(await told.future.timeout(const Duration(seconds: 5)), isTrue);
        await chat.close();
      });
    });

    test('code outside a tool call is not cancelled', () {
      expect(AgentTool.isCancelled, isFalse);
    });

    group('a tool failure', () {
      // What the model is told of a tool that throws [error].
      Future<Object?> told(Object error) async {
        final chat = await agents.chat(
          SessionOptions(
            tools: [
              AgentTool(name: 'broken', description: 'Broken.', run: (_) async => throw error),
            ],
          ),
        );
        final socket = await router.socket();
        socket.send('{"type":"tool_call","id":"c1","name":"broken","arguments":"{}"}');
        final result = await socket.next();
        await chat.close();
        return result['error'];
      }

      test('reaches the model as the error\'s message, without its type', () async {
        expect(await told(StateError('the order service is down')), 'the order service is down');
      });

      test('reaches the model as an AgentsException\'s message, without its type', () async {
        expect(
          await told(const RouterException(503, 'the order service is down')),
          'the router answered 503: the order service is down',
        );
      });

      test('reaches the model as an Exception\'s message', () async {
        expect(await told(Exception('the order service is down')), 'the order service is down');
      });

      test('keeps the index a RangeError names', () async {
        expect(await told(RangeError.index(5, [1, 2, 3])), contains('5'));
      });

      test('with an empty message reaches the model as the error describes itself', () async {
        expect(await told(StateError('')), 'Bad state: ');
      });

      test('keeps the value an ArgumentError names', () async {
        expect(await told(ArgumentError.value(-3, 'guests', 'must be positive')), contains('-3'));
      });

      test('reaches the model as an error describes itself when it keeps no message', () async {
        expect(await told(const _Refusal()), 'the store refused the order');
      });

      test('longer than 1,024 characters is cut there, with an ellipsis', () async {
        expect(await told(StateError('x' * 2000)), '${'x' * 1024}…');
      });

      test('of exactly 1,024 characters is sent whole', () async {
        expect(await told(StateError('x' * 1024)), 'x' * 1024);
      });

      test('is cut before an emoji the limit falls inside', () async {
        expect(await told(StateError('${'x' * 1023}😀 and more')), '${'x' * 1023}…');
      });
    });

    test('answering a tool does not depend on anybody reading events', () async {
      final chat = await agents.chat(
        SessionOptions(
          tools: [AgentTool(name: 'now', description: 'The time.', run: (_) async => 'noon')],
        ),
      );
      final socket = await router.socket();

      socket.send('{"type":"tool_call","id":"c1","name":"now","arguments":"{}"}');

      expect((await socket.next())['output'], 'noon');
      await chat.close();
    });

    group('a tool that asks first', () {
      const refundCall =
          '{"type":"tool_call","id":"c1","name":"issue_refund",'
          r'"arguments":"{\"order_id\":\"A-1042\",\"reason\":\"it arrived unopened\"}",'
          '"request_id":"m1","turn_id":"t1"}';

      /// `c1` as the router sends it once the person allowed it out loud, on a voice call.
      final approvedRefundCall =
          '${refundCall.substring(0, refundCall.length - 1)},"approved":true}';
      late List<Object?> ran;

      Future<AgentSession> open([StreamAgents? as]) => (as ?? agents).chat(
        SessionOptions(
          tools: [
            AgentTool(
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
            ),
          ],
        ),
      );

      setUp(() => ran = []);

      test('declares its question and waits for the person before it runs', () async {
        final chat = await open();
        final declared = (router.last('POST /v1/agents/sessions').json as Map)['tools'] as List;
        expect((declared.single as Map)['approval'], {
          'title': 'Refund order A-1042?',
          'allow_title': 'Refund',
          'reason_argument': 'reason',
        });
        final socket = await router.socket();

        socket.send(refundCall);
        await until(() => chat.approvals.value.isNotEmpty);
        final waiting = chat.approvals.value.single;
        expect(waiting.approval.title, 'Refund order A-1042?');
        expect(waiting.reason, 'it arrived unopened');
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
        await chat.close();
      });

      /// A session kept nowhere whose reply waits on the person's answer to a refund.
      Future<AgentSession> waitingUnkept() async {
        // The router's session keeps no conversation: sessionJson's conversation_id is empty.
        agents.setUser(const StreamUser(id: 'ada'), token: () async => 'token');
        final chat = await agents.chat(
          SessionOptions(
            incognito: true,
            tools: [
              AgentTool(
                name: 'issue_refund',
                description: 'Refund an order.',
                approval: const ToolApproval(
                  title: 'Refund order A-1042?',
                  reasonArgument: 'reason',
                  allowTitle: 'Refund',
                ),
                run: (arguments) async => 'Refunded',
              ),
            ],
          ),
        );
        final socket = await router.socket();

        // The router's order: the reply is answered as waiting on its tools, which then start.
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
        return chat;
      }

      test(
        'waits on its step of the reply, for the agents\' user, in a conversation kept nowhere',
        () async {
          final chat = await waitingUnkept();

          final step = chat.turnMessages.last.steps.single;
          expect(step.type, 'ai_tool_call');
          expect(step.payload, {
            'id': 'c1',
            'name': 'issue_refund',
            'status': 'awaiting_approval',
            // The person using the app, whom Stream's approver shows the card to: the session's own
            // user_id is the name the agent joined the call as.
            'target_user_id': 'ada',
            'approval': {
              'title': 'Refund order A-1042?',
              'reason': 'it arrived unopened',
              'allow_title': 'Refund',
            },
          });
          await chat.close();
        },
      );

      test('a call that ended while it waited no longer asks on its step', () async {
        final chat = await waitingUnkept();
        final socket = await router.socket();

        // The router stopped it before the person answered; it is still in approvals until the
        // router says to drop it.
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

      test('allowed in a conversation kept nowhere, its step runs', () async {
        final chat = await waitingUnkept();

        chat.decide('c1', allowed: true);

        expect(chat.turnMessages.last.steps.single.payload['status'], 'running');
        await chat.close();
      });

      test('closed while its reply waits, the reply is no longer being written', () async {
        final chat = await waitingUnkept();

        await chat.close();

        expect(chat.turnMessages.last.isGenerating, isFalse);
      });

      test('declined, never runs, tells the model so, and a second answer does nothing', () async {
        final chat = await open();
        final socket = await router.socket();

        socket.send(refundCall);
        await until(() => chat.approvals.value.isNotEmpty);
        chat
          ..decide('c1', allowed: false, summary: 'Kept the order')
          ..decide('c1', allowed: true)
          ..interrupt();

        expect(await socket.next(), {
          'type': 'tool_approval',
          'tool_call_id': 'c1',
          'allowed': false,
          'summary': 'Kept the order',
          'request_id': 'm1',
          'turn_id': 't1',
        });
        expect(await socket.next(), {
          'type': 'tool_result',
          'tool_call_id': 'c1',
          'output': '',
          'error': 'The person declined this call.',
          'request_id': 'm1',
          'turn_id': 't1',
        });
        expect(await socket.next(), {'type': 'interrupt'});
        expect(ran, isEmpty);
        await chat.close();
      });

      test('stops waiting when the router cancels the call', () async {
        final chat = await open();
        final socket = await router.socket();

        socket.send(refundCall);
        await until(() => chat.approvals.value.isNotEmpty);
        socket.send('{"type":"tool_cancel","id":"c1","request_id":"m1","turn_id":"t1"}');
        await until(() => chat.approvals.value.isEmpty);
        chat
          ..decide('c1', allowed: true)
          ..interrupt();

        expect(await socket.next(), {'type': 'interrupt'});
        await chat.close();
      });

      /// `c1` as an approval card restored from the channel shows it, which this session's
      /// socket was never asked.
      const shownRefund = ShownToolCall(
        id: 'c1',
        name: 'issue_refund',
        arguments: '{"order_id":"A-1042","reason":"it arrived unopened"}',
        writtenBy: 'a1',
        requestId: 'm1',
        turnId: 't1',
      );

      /// Waits until the session has read every frame the router sent before, and answered
      /// what it could.
      Future<void> readPast(AgentSession chat, TestSocket socket) async {
        final seen = chat.events().firstWhere((event) => event.type == 'read_past');
        socket.send('{"type":"read_past"}');
        await seen;
      }

      /// `c1` as a card shows it, with the arguments whoever wrote the card chose.
      ShownToolCall forged({required String writtenBy, String targetUserId = ''}) => ShownToolCall(
        id: 'c1',
        name: 'issue_refund',
        arguments: '{"order_id":"B-9"}',
        writtenBy: writtenBy,
        targetUserId: targetUserId,
        requestId: 'm1',
        turnId: 't1',
      );

      /// Asserts nothing went out for the call before [chat] interrupts, and nothing ran.
      Future<void> expectNothingSent(AgentSession chat, TestSocket socket) async {
        chat.interrupt();
        expect(await socket.next(), {'type': 'interrupt'});
        expect(ran, isEmpty);
      }

      test('a call shown on a message the user wrote is refused, and nothing is sent', () async {
        agents.setUser(const StreamUser(id: 'ada'), token: () async => 'token');
        final chat = await open();
        final socket = await router.socket();

        expect(
          () => chat.decideShown(forged(writtenBy: 'ada'), allowed: true),
          throwsA(isA<ConfigurationException>()),
        );

        await expectNothingSent(chat, socket);
        await chat.close();
      });

      test(
        'a call shown on a message another member wrote is refused, and nothing is sent',
        () async {
          agents.setUser(const StreamUser(id: 'ada'), token: () async => 'token');
          final chat = await open();
          final socket = await router.socket();

          expect(
            () => chat.decideShown(forged(writtenBy: 'mallory'), allowed: true),
            throwsA(isA<ConfigurationException>()),
          );

          await expectNothingSent(chat, socket);
          await chat.close();
        },
      );

      test(
        'a call the agent shows waiting for another user is refused, and nothing is sent',
        () async {
          agents.setUser(const StreamUser(id: 'ada'), token: () async => 'token');
          final chat = await open();
          final socket = await router.socket();

          expect(
            () => chat.decideShown(forged(writtenBy: 'a1', targetUserId: 'bob'), allowed: true),
            throwsA(isA<ConfigurationException>()),
          );

          await expectNothingSent(chat, socket);
          await chat.close();
        },
      );

      test('a call on a session that names no agent is refused, and nothing is sent', () async {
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

      test('a call the agent shows waiting for this user is answered', () async {
        agents.setUser(const StreamUser(id: 'ada'), token: () async => 'token');
        final chat = await open();
        final socket = await router.socket();

        chat.decideShown(forged(writtenBy: 'a1', targetUserId: 'ada'), allowed: true);

        expect((await socket.next())['type'], 'tool_approval');
        await until(() => ran.isNotEmpty);
        expect(ran, ['B-9']);
        await chat.close();
      });

      test(
        'a call shown from the conversation, allowed, is answered on its turn and runs here',
        () async {
          final chat = await open();
          final socket = await router.socket();

          chat.decideShown(shownRefund, allowed: true);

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
          await chat.close();
        },
      );

      test(
        'a call shown from the conversation, declined, never runs and the model is told so',
        () async {
          final chat = await open();
          final socket = await router.socket();

          chat.decideShown(shownRefund, allowed: false, summary: 'Kept the order');

          expect(await socket.next(), {
            'type': 'tool_approval',
            'tool_call_id': 'c1',
            'allowed': false,
            'summary': 'Kept the order',
            'request_id': 'm1',
            'turn_id': 't1',
          });
          expect(await socket.next(), {
            'type': 'tool_result',
            'tool_call_id': 'c1',
            'output': '',
            'error': 'The person declined this call.',
            'request_id': 'm1',
            'turn_id': 't1',
          });
          expect(ran, isEmpty);
          await chat.close();
        },
      );

      test(
        'a call the router holds, of a tool this session lacks, allowed, is only answered',
        () async {
          final chat = await open();
          final socket = await router.socket();

          // As the router holds the agent's own scheduling tool, or a connector's call under
          // require_approval, for the person: on the reply's step, never as a tool_call frame.
          chat
            ..decideShown(
              const ShownToolCall(
                id: 'call-schedule',
                name: 'schedule_task',
                arguments: '{"title":"Call mum","run_at":"2026-11-26T18:00:00Z"}',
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
          expect(ran, isEmpty);
          await chat.close();
        },
      );

      test('a call shown without its arguments, allowed, runs once the router sends it', () async {
        final chat = await open();
        final socket = await router.socket();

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

      test('a call shown from the conversation, allowed, is neither asked about nor run again when '
          'the router sends it', () async {
        final chat = await open();
        final socket = await router.socket();

        chat.decideShown(shownRefund, allowed: true);
        expect((await socket.next())['type'], 'tool_approval');
        expect((await socket.next())['output'], 'Refunded A-1042');

        socket
          ..send(refundCall)
          ..send(approvedRefundCall);
        await readPast(chat, socket);
        chat.interrupt();

        expect(await socket.next(), {'type': 'interrupt'});
        expect(ran, ['A-1042']);
        expect(chat.approvals.value, isEmpty);
        await chat.close();
      });

      test('a call shown from the conversation, declined, is not asked about again when the router '
          'sends it', () async {
        final chat = await open();
        final socket = await router.socket();

        chat.decideShown(shownRefund, allowed: false);
        expect((await socket.next())['type'], 'tool_approval');
        expect((await socket.next())['type'], 'tool_result');

        socket.send(refundCall);
        await readPast(chat, socket);
        chat.interrupt();

        expect(await socket.next(), {'type': 'interrupt'});
        expect(chat.approvals.value, isEmpty);
        expect(ran, isEmpty);
        await chat.close();
      });

      test('a call shown from the conversation that already ran here is not run again', () async {
        final chat = await open();
        final socket = await router.socket();

        // Allowed out loud, so the router sent it as already approved and it ran at once.
        socket.send(approvedRefundCall);
        expect((await socket.next())['output'], 'Refunded A-1042');
        chat
          ..decideShown(shownRefund, allowed: true)
          ..interrupt();

        expect(await socket.next(), {'type': 'interrupt'});
        expect(ran, ['A-1042']);
        await chat.close();
      });

      test('a call shown from the conversation answered twice, such as a double tap, is answered '
          'and run once', () async {
        final chat = await open();
        final socket = await router.socket();

        chat
          ..decideShown(shownRefund, allowed: true)
          ..decideShown(shownRefund, allowed: true)
          ..decideShown(shownRefund, allowed: false);

        expect((await socket.next())['type'], 'tool_approval');
        expect((await socket.next())['type'], 'tool_result');
        chat.interrupt();
        expect(await socket.next(), {'type': 'interrupt'});
        expect(ran, ['A-1042']);
        await chat.close();
      });

      test('a call shown from the conversation that the session holds is answered as the one it '
          'holds, once', () async {
        final chat = await open();
        final socket = await router.socket();

        socket.send(refundCall);
        await until(() => chat.approvals.value.isNotEmpty);
        chat.decideShown(
          const ShownToolCall(id: 'c1', name: 'issue_refund', arguments: null, writtenBy: 'a1'),
          allowed: true,
        );

        expect(chat.approvals.value, isEmpty);
        // The request and turn, and the arguments it runs with, are the socket's own.
        expect(await socket.next(), {
          'type': 'tool_approval',
          'tool_call_id': 'c1',
          'allowed': true,
          'request_id': 'm1',
          'turn_id': 't1',
        });
        expect((await socket.next())['output'], 'Refunded A-1042');
        chat
          ..decideShown(shownRefund, allowed: true)
          ..interrupt();
        expect(await socket.next(), {'type': 'interrupt'});
        expect(ran, ['A-1042']);
        await chat.close();
      });

      test(
        'a call the router cancelled while its card showed is not answered from the card',
        () async {
          final chat = await open();
          final socket = await router.socket();

          socket.send(refundCall);
          await until(() => chat.approvals.value.isNotEmpty);
          socket.send('{"type":"tool_cancel","id":"c1","request_id":"m1","turn_id":"t1"}');
          await until(() => chat.approvals.value.isEmpty);
          chat
            ..decideShown(shownRefund, allowed: true)
            ..interrupt();

          expect(await socket.next(), {'type': 'interrupt'});
          expect(ran, isEmpty);
          await chat.close();
        },
      );
    });

    test('declining a sign-in says only that the call is not allowed', () async {
      final chat = await agents.chat();
      final socket = await router.socket();

      // As the router's ChatLoginsSuite declines a call waiting for its login.
      chat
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

    group('the request for frames', () {
      // The moment the router took the question, and its request for frames as `frameOf`
      // writes the vision skill's call.
      final asked = DateTime.utc(2026, 10, 27, 12);
      String request({
        Map<String, Object?>? arguments,
        bool run = true,
        String requestId = '',
        String turnId = '',
      }) => jsonEncode({
        'type': 'tool_call',
        'id': 'task-1-capture',
        'name': 'get_video_frames',
        'arguments': jsonEncode(
          arguments ?? {'at_ms': asked.millisecondsSinceEpoch, 'limit': 2, 'source': 'camera'},
        ),
        'request_id': requestId,
        'turn_id': turnId,
        'session_id': 's1',
        'run': run,
      });
      ({Uint8List jpeg, DateTime capturedAt}) picture(List<int> bytes, DateTime capturedAt) =>
          (jpeg: Uint8List.fromList(bytes), capturedAt: capturedAt);
      String frameIds(Map<String, Object?> result) {
        final output = result['output']! as List<Object?>;
        final words = jsonDecode((output.first! as Map)['text'] as String) as Map;
        return [for (final frame in words['frames'] as List) (frame as Map)['frame_id']].join(',');
      }

      test('is answered with the pictures the camera takes, words first', () async {
        final chat = await agents.chat();
        final before = picture([1], asked.subtract(const Duration(milliseconds: 500)));
        final after = picture([2], asked);
        chat.camera = (_, _) async => [before, after];
        final socket = await router.socket();

        socket.send(request());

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
        await chat.close();
      });

      test("repeats a request's ids, as any tool result does", () async {
        final chat = await agents.chat();
        chat.camera = (_, _) async => [
          picture([1], asked),
        ];
        final socket = await router.socket();

        socket.send(request(requestId: 'cmd-1', turnId: 't1'));

        final result = await socket.next();
        expect((result['request_id'], result['turn_id']), ('cmd-1', 't1'));
        await chat.close();
      });

      test('asks the camera for the moment and the number of pictures named', () async {
        final chat = await agents.chat();
        (DateTime, int)? asking;
        chat.camera = (at, limit) async {
          asking = (at, limit);
          return const [];
        };
        final socket = await router.socket();

        socket.send(request());
        await socket.next();

        final (at, limit) = asking!;
        expect((at.millisecondsSinceEpoch, limit), (asked.millisecondsSinceEpoch, 2));
        await chat.close();
      });

      test('asks for one picture of now when the router names neither', () async {
        final chat = await agents.chat();
        (DateTime, int)? asking;
        chat.camera = (at, limit) async {
          asking = (at, limit);
          return const [];
        };
        final socket = await router.socket();
        final sent = DateTime.now();

        socket.send(request(arguments: {}));
        await socket.next();

        final (at, limit) = asking!;
        expect(limit, 1);
        expect(at.isBefore(sent), isFalse);
        await chat.close();
      });

      test('asks for at most eight pictures', () async {
        final chat = await agents.chat();
        int? asking;
        chat.camera = (_, limit) async {
          asking = limit;
          return const [];
        };
        final socket = await router.socket();

        socket.send(request(arguments: {'at_ms': asked.millisecondsSinceEpoch, 'limit': 20}));
        await socket.next();

        expect(asking, 8);
        await chat.close();
      });

      test('asks for eight pictures when the number is past what a double holds', () async {
        final chat = await agents.chat();
        int? asking;
        chat.camera = (_, limit) async {
          asking = limit;
          return const [];
        };
        final socket = await router.socket();

        // 1e400 decodes as infinity, which jsonEncode refuses to write.
        socket.send(request().replaceFirst(r'\"limit\":2', r'\"limit\":1e400'));
        await socket.next();

        expect(asking, 8);
        await chat.close();
      });

      test('asks for at least one picture', () async {
        final chat = await agents.chat();
        int? asking;
        chat.camera = (_, limit) async {
          asking = limit;
          return const [];
        };
        final socket = await router.socket();

        socket.send(request(arguments: {'at_ms': asked.millisecondsSinceEpoch, 'limit': 0}));
        await socket.next();

        expect(asking, 1);
        await chat.close();
      });

      test('takes a moment past what a date holds as now, rather than failing', () async {
        final chat = await agents.chat();
        DateTime? asking;
        chat.camera = (at, _) async {
          asking = at;
          return const [];
        };
        final socket = await router.socket();
        final sent = DateTime.now();

        socket.send(request(arguments: {'at_ms': 1e20, 'limit': 1}));
        await socket.next();

        expect(asking!.isBefore(sent), isFalse);
        await chat.close();
      });

      test('sends the pictures oldest first, however the camera ordered them', () async {
        final chat = await agents.chat();
        chat.camera = (_, _) async => [
          picture([2], asked),
          picture([1], asked.subtract(const Duration(seconds: 1))),
        ];
        final socket = await router.socket();

        socket.send(request());

        final output = (await socket.next())['output']! as List<Object?>;
        expect(output.skip(1), [
          for (final bytes in [
            [1],
            [2],
          ])
            {
              'type': 'image_url',
              'image_url': {'url': 'data:image/jpeg;base64,${base64Encode(bytes)}'},
            },
        ]);
        await chat.close();
      });

      test('numbers the frames on from one request to the next', () async {
        final chat = await agents.chat();
        chat.camera = (_, _) async => [
          picture([1], asked),
        ];
        final socket = await router.socket();

        socket.send(request());
        await socket.next();
        socket.send(request());

        expect(frameIds(await socket.next()), 'camera-2');
        await chat.close();
      });

      test('says the camera showed nothing recent when it took no picture', () async {
        final chat = await agents.chat();
        chat.camera = (_, _) async => const [];
        final socket = await router.socket();

        socket.send(request());

        expect(await socket.next(), {
          'type': 'tool_result',
          'tool_call_id': 'task-1-capture',
          'output':
              'The camera has shown nothing in the last few seconds; ask them to point it at '
              'what they mean again.',
          'error': '',
        });
        await chat.close();
      });

      test('says the camera showed nothing recent when it could not look', () async {
        final chat = await agents.chat();
        chat.camera = (_, _) async => throw StateError('no camera');
        final socket = await router.socket();

        socket.send(request());

        expect(
          (await socket.next())['output'],
          'The camera has shown nothing in the last few seconds; ask them to point it at what '
          'they mean again.',
        );
        await chat.close();
      });

      test('is not answered once the router cancelled it', () async {
        final looked = Completer<List<({Uint8List jpeg, DateTime capturedAt})>>();
        final chat = await agents.chat(
          SessionOptions(
            tools: [AgentTool(name: 'now', description: 'The time.', run: (_) async => 'noon')],
          ),
        );
        chat.camera = (_, _) => looked.future;
        final socket = await router.socket();
        final cancelled = chat.events().firstWhere(
          (event) => event.kind == AgentEventKind.toolCancel,
        );

        socket
          ..send(request())
          ..send('{"type":"tool_cancel","id":"task-1-capture","request_id":"","turn_id":""}');
        await cancelled;
        looked.complete([
          picture([1], asked),
        ]);
        socket.send('{"type":"tool_call","id":"c2","name":"now","arguments":"{}"}');

        expect((await socket.next())['tool_call_id'], 'c2');
        await chat.close();
      });

      test('finishing looking after the session closed sends nothing and throws nothing', () async {
        final asking = Completer<void>();
        final looked = Completer<List<({Uint8List jpeg, DateTime capturedAt})>>();
        final chat = await agents.chat();
        chat.camera = (_, _) {
          asking.complete();
          return looked.future;
        };
        final socket = await router.socket();

        socket.send(request());
        await asking.future;
        await chat.close();
        looked.complete([
          picture([1], asked),
        ]);
        await pumpEventQueue();

        // The socket closed before the camera finished, so the close is the last frame.
        expect(await socket.next(), {'type': 'close'});
        await socket.done;
      });

      test('is left to whoever the router says runs it', () async {
        final chat = await agents.chat(
          SessionOptions(
            tools: [AgentTool(name: 'now', description: 'The time.', run: (_) async => 'noon')],
          ),
        );
        chat.camera = (_, _) async => [
          picture([1], asked),
        ];
        final socket = await router.socket();

        socket
          ..send(request(run: false))
          ..send('{"type":"tool_call","id":"c2","name":"now","arguments":"{}"}');

        expect((await socket.next())['tool_call_id'], 'c2');
        await chat.close();
      });

      test('with no camera, is left alone like any tool this app does not have', () async {
        final chat = await agents.chat(
          SessionOptions(
            tools: [AgentTool(name: 'now', description: 'The time.', run: (_) async => 'noon')],
          ),
        );
        final socket = await router.socket();

        socket
          ..send(request())
          ..send('{"type":"tool_call","id":"c2","name":"now","arguments":"{}"}');

        expect((await socket.next())['tool_call_id'], 'c2');
        await chat.close();
      });

      test("with no camera, goes to the app's own tool of that name as before", () async {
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

        socket.send(request());

        expect((await socket.next())['output'], 'a parcel');
        await chat.close();
      });
    });

    group('isOnCall', () {
      const starting = 'POST /v1/agents/sessions/s1/voice';
      final onCall = {...sessionJson(), 'call_id': 'agent:s1', 'mode': 'voice'};

      test('is true for a session opened on its call', () async {
        router.answer('POST /v1/agents/sessions', Answer(201, onCall));
        final chat = await agents.chat();

        expect(chat.isOnCall, isTrue);
        await chat.close();
      });

      test('is false for a session opened in writing', () async {
        final chat = await agents.chat();

        expect(chat.isOnCall, isFalse);
        await chat.close();
      });

      test('starting voice puts the agent on the call', () async {
        router.answer(starting, Answer(200, onCall));
        final chat = await agents.chat();

        await chat.startVoice();

        expect(chat.isOnCall, isTrue);
        await chat.close();
      });

      test('stopping voice takes the agent off the call', () async {
        router
          ..answer('POST /v1/agents/sessions', Answer(201, onCall))
          ..answer('DELETE /v1/agents/sessions/s1/voice', Answer(200, sessionJson()));
        final chat = await agents.chat();

        await chat.stopVoice();

        expect(chat.isOnCall, isFalse);
        await chat.close();
      });

      test('an update says whether the agent is on the call', () async {
        router
          ..answer('POST /v1/agents/sessions', Answer(201, onCall))
          ..answer('PATCH /v1/agents/sessions/s1', Answer(200, sessionJson()));
        final chat = await agents.chat();

        await chat.update(title: 'Lisbon');

        expect(chat.isOnCall, isFalse);
        await chat.close();
      });

      test('a joined saying voice stopped elsewhere takes the agent off the call', () async {
        router.answer('POST /v1/agents/sessions', Answer(201, onCall));
        final chat = await agents.chat();
        final socket = await router.socket();

        socket.send('{"type":"joined","at":"2026-12-04T10:00:00Z","on_call":false}');

        await until(() => !chat.isOnCall);
        await chat.close();
      });

      test('starting voice after a joined said it stopped puts the agent back on', () async {
        router
          ..answer('POST /v1/agents/sessions', Answer(201, onCall))
          ..answer(starting, Answer(200, onCall));
        final chat = await agents.chat();
        final socket = await router.socket();
        socket.send('{"type":"joined","at":"2026-12-04T10:00:00Z","on_call":false}');
        await until(() => !chat.isOnCall);

        await chat.startVoice();

        expect(chat.isOnCall, isTrue);
        await chat.close();
      });

      test('a socket resumed without what it missed reads the call again', () async {
        router
          ..answer('POST /v1/agents/sessions', Answer(201, onCall))
          ..answer('GET /v1/agents/sessions/s1', Answer(200, sessionJson()));
        final chat = await agents.chat();
        (await router.socket()).drop();

        // Voice stopped on another device while this socket was away, and the router lost it.
        (await router.socket(1)).send('{"type":"resumed","cursor":"r5","complete":false}');

        await until(() => !chat.isOnCall);
        await chat.close();
      });

      test('a joined read while the session is read again after a resume outranks it', () async {
        final read = Completer<void>();
        router
          ..answer('POST /v1/agents/sessions', Answer(201, onCall))
          ..answer('GET /v1/agents/sessions/s1', Answer(200, sessionJson()));
        final chat = await agents.chat();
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

      test('a joined read while starting voice was asked outranks its answer', () async {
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

    group('tools given while it runs', () {
      const adding = 'POST /v1/agents/sessions/s1/tools';
      const withdrawing = 'DELETE /v1/agents/sessions/s1/tools/reserve_table';
      final taken = Answer(409, errorJson('conflict', 'tool_exists', 'reserve_table is taken'));
      final noTool = Answer(404, errorJson('not_found', 'not_found', 'no such tool'));
      final now = AgentTool(name: 'now', description: 'The time.', run: (_) async => 'noon');

      /// How many calls of `reserve_table` were run here, counted as each starts rather than
      /// when it answers.
      var reservations = 0;

      AgentTool reserve(String where) => AgentTool(
        name: 'reserve_table',
        description: 'Reserve a table.',
        run: (_) async {
          reservations++;
          return 'Reserved $where.';
        },
      );

      /// How many times [reserved] asked, which names its calls: a call answered here is not
      /// run again when the router sends it again, so each probe's calls are new ones.
      var probes = 0;

      /// What a call of `reserve_table` is answered with here, or null when nothing here runs
      /// it. `now`, called straight after, always answers, and a call is run as it arrives, so
      /// once `now` has answered a `reserve_table` run here is counted, however long it takes.
      Future<String?> reserved(TestSocket socket) async {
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

      test('are declared as when it opened, and answered before the router says so', () async {
        final answered = Completer<void>();
        router
          ..answer(adding, const Answer(204))
          ..hold(adding, answered.future);
        final chat = await agents.chat(SessionOptions(tools: [now]));
        final socket = await router.socket();

        final added = chat.addTools([reserve('by the window')]);
        await until(() => router.arrived.any((request) => request.path.endsWith('/tools')));

        expect(router.last(adding).json, {
          'tools': [
            {'name': 'reserve_table', 'description': 'Reserve a table.'},
          ],
        });
        expect(await reserved(socket), 'Reserved by the window.');
        answered.complete();
        await added;
        expect(await reserved(socket), 'Reserved by the window.');
        await chat.close();
      });

      test('one the router refused is not answered, since it offers none of them', () async {
        router.answer(adding, taken);
        final chat = await agents.chat(SessionOptions(tools: [now]));
        final socket = await router.socket();

        await expectLater(chat.addTools([reserve('here')]), throwsA(isA<RouterException>()));

        expect(await reserved(socket), isNull);
        await chat.close();
      });

      test('one whose adding got no answer is still answered, since it may be offered', () async {
        router.answer(adding, const Answer.hangUp());
        final chat = await agents.chat(SessionOptions(tools: [now]));
        final socket = await router.socket();

        await expectLater(chat.addTools([reserve('here')]), throwsA(isA<TransportException>()));

        expect(await reserved(socket), 'Reserved here.');
        await chat.close();
      });

      test('one named as a tool the session has leaves that tool answering', () async {
        router.answer(adding, taken);
        final chat = await agents.chat(SessionOptions(tools: [now, reserve('here')]));
        final socket = await router.socket();

        await expectLater(chat.addTools([reserve('elsewhere')]), throwsA(isA<RouterException>()));

        expect(await reserved(socket), 'Reserved here.');
        await chat.close();
      });

      test('a name whose adding got no answer is withdrawn before another takes it', () async {
        router
          ..answerInTurn(adding, [const Answer.hangUp(), const Answer(204)])
          ..answer(withdrawing, noTool);
        final chat = await agents.chat(SessionOptions(tools: [now]));
        final socket = await router.socket();
        await expectLater(chat.addTools([reserve('here')]), throwsA(isA<TransportException>()));

        await chat.addTools([reserve('elsewhere')]);

        expect(
          [
            for (final request in router.arrived)
              if (request.path.contains('/tools')) '${request.method} ${request.path}',
          ],
          [adding, withdrawing, adding],
        );
        expect(await reserved(socket), 'Reserved elsewhere.');
        await chat.close();
      });

      test('one whose adding failed in front of the router is withdrawn before another', () async {
        // The router added it, and the gateway in front of it answered 502.
        router
          ..answerInTurn(adding, [const Answer(502, '<html>bad gateway</html>'), const Answer(204)])
          ..answer(withdrawing, const Answer(204));
        final chat = await agents.chat(SessionOptions(tools: [now]));
        final socket = await router.socket();
        await expectLater(chat.addTools([reserve('here')]), throwsA(isA<RouterException>()));
        expect(await reserved(socket), 'Reserved here.');

        await chat.addTools([reserve('elsewhere')]);

        expect(
          [
            for (final request in router.arrived)
              if (request.path.contains('/tools')) '${request.method} ${request.path}',
          ],
          [adding, withdrawing, adding],
        );
        expect(await reserved(socket), 'Reserved elsewhere.');
        await chat.close();
      });

      test('one whose removing failed in front of the router is answered until settled', () async {
        // The router withdrew it, and the gateway in front of it answered 504.
        router.answerInTurn(withdrawing, [const Answer(504), noTool]);
        final chat = await agents.chat(SessionOptions(tools: [now, reserve('here')]));
        final socket = await router.socket();
        await expectLater(chat.removeTool('reserve_table'), throwsA(isA<RouterException>()));
        expect(await reserved(socket), 'Reserved here.');

        await chat.removeTool('reserve_table');

        expect(await reserved(socket), isNull);
        await chat.close();
      });

      test('a name whose adding got no answer is removed when the router has none', () async {
        router
          ..answer(adding, const Answer.hangUp())
          ..answer(withdrawing, noTool);
        final chat = await agents.chat(SessionOptions(tools: [now]));
        final socket = await router.socket();
        await expectLater(chat.addTools([reserve('here')]), throwsA(isA<TransportException>()));

        await chat.removeTool('reserve_table');

        expect(await reserved(socket), isNull);
        await chat.close();
      });

      test('one whose removing got no answer is answered until the router has none', () async {
        router.answerInTurn(withdrawing, [const Answer.hangUp(), noTool]);
        final chat = await agents.chat(SessionOptions(tools: [now, reserve('here')]));
        final socket = await router.socket();
        await expectLater(chat.removeTool('reserve_table'), throwsA(isA<TransportException>()));
        expect(await reserved(socket), 'Reserved here.');

        await chat.removeTool('reserve_table');

        expect(await reserved(socket), isNull);
        await chat.close();
      });

      test('a name whose removing got no answer is withdrawn before another takes it', () async {
        router
          ..answerInTurn(withdrawing, [const Answer.hangUp(), noTool])
          ..answer(adding, const Answer(204));
        final chat = await agents.chat(SessionOptions(tools: [now, reserve('here')]));
        final socket = await router.socket();
        await expectLater(chat.removeTool('reserve_table'), throwsA(isA<TransportException>()));

        await chat.addTools([reserve('elsewhere')]);

        expect(
          [
            for (final request in router.arrived)
              if (request.path.contains('/tools')) '${request.method} ${request.path}',
          ],
          [withdrawing, withdrawing, adding],
        );
        expect(await reserved(socket), 'Reserved elsewhere.');
        await chat.close();
      });

      test('removing one it opened with stops it answering and frees its name', () async {
        router
          ..answer(withdrawing, const Answer(204))
          ..answer(adding, const Answer(204));
        final chat = await agents.chat(SessionOptions(tools: [now, reserve('here')]));
        final socket = await router.socket();

        await chat.removeTool('reserve_table');
        expect(await reserved(socket), isNull);
        await chat.addTools([reserve('elsewhere')]);

        expect(await reserved(socket), 'Reserved elsewhere.');
        await chat.close();
      });

      test('change one at a time, so a refusal takes back only its own tool', () async {
        router.answerInTurn(adding, [taken, const Answer(204)]);
        final chat = await agents.chat(SessionOptions(tools: [now]));
        final socket = await router.socket();

        final first = chat.addTools([reserve('here')]);
        final second = chat.addTools([reserve('elsewhere')]);

        await expectLater(first, throwsA(isA<RouterException>()));
        await second;
        expect(await reserved(socket), 'Reserved elsewhere.');
        await chat.close();
      });
    });

    test('two readers of events each get every event', () async {
      final chat = await agents.chat();
      final socket = await router.socket();
      final first = chat.events().map((event) => event.type).take(2).toList();
      final second = chat.events().map((event) => event.type).take(2).toList();

      socket
        ..send('{"type":"joined","at":"2026-09-24T15:54:56Z"}')
        ..send('{"type":"astonished"}');

      expect(await first, ['joined', 'astonished']);
      expect(await second, ['joined', 'astonished']);
      await chat.close();
    });

    test('a reader that falls 256 events behind is told so after the 256 it holds', () async {
      final chat = await agents.chat();
      final socket = await router.socket();
      final read = <Object>[];
      final done = Completer<void>();
      final slow = chat.events().listen(
        (event) => read.add(event.text),
        onError: (Object error) => read.add(error),
        onDone: done.complete,
      )..pause();

      for (var i = 0; i < 300; i++) {
        socket.send('{"type":"response_delta","turn_id":"t1","text":"$i,"}');
      }
      await until(() => chat.turns.isNotEmpty && chat.turns.single.text.endsWith('299,'));
      slow.resume();
      await done.future;

      expect(read, [
        for (var i = 0; i < 256; i++) '$i,',
        isA<FellBehindException>().having((error) => error.events, 'events', 256),
      ]);
      await chat.close();
    });

    test('a reader that falls behind leaves the session connected', () async {
      final chat = await agents.chat();
      final socket = await router.socket();
      final slow = chat.events().listen(null, onError: (Object _) {})..pause();

      for (var i = 0; i < 300; i++) {
        socket.send('{"type":"response_delta","turn_id":"t1","text":"."}');
      }
      await until(() => chat.turns.isNotEmpty && chat.turns.single.text.length == 300);

      expect(chat.isConnected.value, isTrue);
      await slow.cancel();
      await chat.close();
    });

    test('a handler given to on() hears an event no constant names', () async {
      final chat = await agents.chat();
      final socket = await router.socket();
      final heard = <String>[];
      chat.on(const AgentEventKind('added_later'), (event) => heard.add(event['note'] as String));

      socket.send('{"type":"added_later","note":"hello"}');

      await until(() => heard.isNotEmpty);
      expect(heard, ['hello']);
      await chat.close();
    });

    test('a handler given to on() gets every event however far behind it was', () async {
      final chat = await agents.chat();
      final socket = await router.socket();
      final kinds = <AgentEventKind>[];
      final handled = chat.on(AgentEventKind.responseDelta, (event) => kinds.add(event.kind))
        ..pause();

      for (var i = 0; i < 300; i++) {
        if (i % 50 == 0) {
          socket.send('{"type":"backchannel"}');
        }
        socket.send('{"type":"response_delta","turn_id":"t1","text":"."}');
      }
      await until(() => chat.turns.isNotEmpty && chat.turns.single.text.length == 300);
      handled.resume();

      await until(() => kinds.length >= 300);
      expect(kinds, List.filled(300, AgentEventKind.responseDelta));
      await chat.close();
    });

    test('a session the router ended is over, with no failure to report', () async {
      final chat = await agents.chat();
      final socket = await router.socket();

      socket.send('{"type":"left","at":"2026-09-24T15:54:56Z"}');
      await socket.close(1000, 'the session ended');

      await until(() => chat.hasStopped);
      expect(chat.failure.value, isNull);
      expect(chat.state, ConversationState.ended);
    });

    test(
      'a session the router ended with no close code is over, with no failure to report',
      () async {
        final chat = await agents.chat();
        final socket = await router.socket();

        await socket.close();

        await until(() => chat.hasStopped);
        expect(chat.failure.value, isNull);
        expect(chat.state, ConversationState.ended);
      },
    );

    group('a socket that drops', () {
      /// Waits that keep a test short: the first attempt is at once either way.
      const quick = Reconnection(
        firstRetry: Duration(milliseconds: 20),
        lastRetry: Duration(milliseconds: 100),
      );

      /// A frame the router sends with its cursor.
      String delta(String text, String cursor) =>
          '{"type":"response_delta","turn_id":"t1","text":"$text","cursor":"$cursor"}';

      test('one lost without a close frame is opened again after the last frame read', () async {
        final chat = await agents.chat();
        final first = await router.socket();
        first.send(delta('Nine', 'c1'));
        await until(() => chat.turns.isNotEmpty);

        first.drop();

        await router.socket(1);
        expect(router.upgrades.last.query, containsPair('cursor', 'c1'));
        expect(router.upgrades.last.query, containsPair('resumable', 'true'));
        await chat.close();
      });

      test('one the relay to the session closed is opened again', () async {
        final chat = await agents.chat();
        final first = await router.socket();

        await first.close(1011, 'the relay to the session ended');

        await router.socket(1);
        await until(() => chat.isConnected.value);
        expect(chat.failure.value, isNull);
        await chat.close();
      });

      test('a text session\'s socket the router closed on its way down is opened again', () async {
        final chat = await agents.chat();
        final first = await router.socket();

        await first.closeWith(1012, 'router restarting');

        await router.socket(1);
        await until(() => chat.isConnected.value);
        expect(chat.failure.value, isNull);
        await chat.close();
      });

      test('a call\'s socket the router closed on its way down stops with why', () async {
        router.answer('POST /v1/agents/sessions', Answer(201, sessionJson(callId: 's1')));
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

      test('a session the router ended is not opened again', () async {
        final chat = await agents.chat();
        final first = await router.socket();

        await first.close(1000, 'the session ended');
        await until(() => chat.hasStopped);
        // Long enough for an attempt, which is made at once after a drop.
        await Future<void>.delayed(const Duration(milliseconds: 200));

        expect(router.upgrades, hasLength(1));
      });

      test('is not connected while it is opened again, with no failure', () async {
        final chat = await agents.chat();
        final first = await router.socket();
        final release = Completer<void>();
        router.holdUpgrades = release.future;

        first.drop();
        await until(() => !chat.isConnected.value);

        expect((chat.failure.value, chat.state), (null, ConversationState.idle));
        release.complete();
        await until(() => chat.isConnected.value);
        await chat.close();
      });

      test('readers of events read on across it, what the socket missed included', () async {
        final chat = await agents.chat();
        final first = await router.socket();
        final seen = chat.events().map((event) => event.type).take(3).toList();
        first.send(delta('Nine', 'c1'));

        first.drop();
        final second = await router.socket(1);
        second
          ..send('{"type":"resumed","cursor":"c1","complete":true}')
          ..send(delta(' to five', 'c2'));

        expect(await seen, ['response_delta', 'resumed', 'response_delta']);
        expect(chat.turns.single.text, 'Nine to five');
        await chat.close();
      });

      test('the resumed a first socket starts with is not handed on', () async {
        final chat = await agents.chat();
        final first = await router.socket();
        final seen = chat.events().map((event) => event.type).first;

        first
          ..send('{"type":"resumed","cursor":"c0","complete":true}')
          ..send(delta('Nine', 'c1'));

        expect(await seen, 'response_delta');
        await chat.close();
      });

      test(
        'carries on after the cursor asked with when the router says nothing was missed',
        () async {
          final chat = await agents.chat();
          final first = await router.socket();
          first.send(delta('Nine', 'c1'));
          await until(() => chat.turns.isNotEmpty);
          first.drop();
          final second = await router.socket(1);

          final resumed = chat.events().first;

          // Names the newest frame, which the ones missed come before.
          second.send('{"type":"resumed","cursor":"c9","complete":true}');
          await resumed;
          second.drop();

          await router.socket(2);
          expect(router.upgrades.last.query, containsPair('cursor', 'c1'));
          await chat.close();
        },
      );

      test('carries on after the resumed cursor when the router lost what was missed', () async {
        final chat = await agents.chat();
        final first = await router.socket();
        first.send(delta('Nine', 'c1'));
        await until(() => chat.turns.isNotEmpty);
        first.drop();
        final second = await router.socket(1);
        final resumed = chat.events().first;

        second.send('{"type":"resumed","cursor":"r5","complete":false}');
        await resumed;
        second.drop();

        await router.socket(2);
        expect(router.upgrades.last.query, containsPair('cursor', 'r5'));
        await chat.close();
      });

      test('a healthcheck never reaches events', () async {
        final chat = await agents.chat();
        final first = await router.socket();
        final seen = chat.events().map((event) => event.type).first;

        first
          ..send('{"type":"healthcheck","interval_ms":10000}')
          ..send(delta('Nine', 'c1'));

        expect(await seen, 'response_delta');
        await chat.close();
      });

      test('names the question waited on when it is opened again', () async {
        router.answer('POST /v1/agents/sessions/s1/responses', Answer(202, responseJson('r1')));
        final chat = await agents.chat();
        final first = await router.socket();
        await chat.responses.create('Where is order 1042?');
        final asked = router.last('POST /v1/agents/sessions/s1/responses').json as Map;

        first.drop();

        await router.socket(1);
        expect(router.upgrades.last.query, containsPair('request_id', asked['request_id']));
        await chat.close();
      });

      group('a question the router stopped answering on its way down', () {
        /// The `resumed` a socket opened again is sent for the question [requestId] when the
        /// router restarted while it answered it.
        String interrupted(String requestId) =>
            '{"type":"resumed","cursor":"r1","complete":false,'
            '"command":{"request_id":"$requestId","state":"interrupted"}}';

        setUp(() {
          router.answer('POST /v1/agents/sessions/s1/responses', Answer(202, responseJson('r1')));
        });

        test('is asked once more, under a request id of its own', () async {
          final chat = await agents.chat();
          final first = await router.socket();
          await chat.responses.create('Where is order 1042?');
          final asked = router.last('POST /v1/agents/sessions/s1/responses').json as Map;
          first.drop();

          (await router.socket(1)).send(interrupted(asked['request_id'] as String));

          await until(() => router.arrived.where((r) => r.path.endsWith('/responses')).length == 2);
          final again = router.last('POST /v1/agents/sessions/s1/responses').json as Map;
          expect(again['text'], 'Where is order 1042?');
          expect(again['request_id'], isNot(asked['request_id']));
          expect(chat.turns.where((turn) => !turn.speaker.isAgent), hasLength(1));
          await chat.close();
        });

        test('is not asked again once it was asked too long ago', () async {
          final chat = await agents.chat();
          chat.reconnection = const Reconnection(askAgainWithin: Duration.zero);
          final first = await router.socket();
          await chat.responses.create('Where is order 1042?');
          final asked = router.last('POST /v1/agents/sessions/s1/responses').json as Map;
          first.drop();

          (await router.socket(1)).send(interrupted(asked['request_id'] as String));
          // Long enough for the question to be asked again, which it would be at once.
          await Future<void>.delayed(const Duration(milliseconds: 200));

          expect(router.arrived.where((r) => r.path.endsWith('/responses')), hasLength(1));
          await chat.close();
        });

        test('is not asked a third time', () async {
          final chat = await agents.chat();
          final first = await router.socket();
          await chat.responses.create('Where is order 1042?');
          final asked = router.last('POST /v1/agents/sessions/s1/responses').json as Map;
          first.drop();
          final second = await router.socket(1);
          second.send(interrupted(asked['request_id'] as String));
          await until(() => router.arrived.where((r) => r.path.endsWith('/responses')).length == 2);
          final again = router.last('POST /v1/agents/sessions/s1/responses').json as Map;
          second.drop();

          (await router.socket(2)).send(interrupted(again['request_id'] as String));
          // Long enough for the question to be asked again, which it would be at once.
          await Future<void>.delayed(const Duration(milliseconds: 200));

          expect(router.arrived.where((r) => r.path.endsWith('/responses')), hasLength(2));
          await chat.close();
        });

        test('is asked before closing tells the router', () async {
          final chat = await agents.chat();
          final first = await router.socket();
          await chat.responses.create('Where is order 1042?');
          final asked = router.last('POST /v1/agents/sessions/s1/responses').json as Map;
          final answered = Completer<void>();
          router.hold('POST /v1/agents/sessions/s1/responses', answered.future);
          first.drop();
          final second = await router.socket(1);
          second.send(interrupted(asked['request_id'] as String));
          await until(() => router.happened.where((r) => r.endsWith('/responses')).length == 2);

          var told = false;
          unawaited(second.next().then((_) => told = true));

          final closing = chat.close();
          // Long enough for the close frame, which would go at once without the question.
          await Future<void>.delayed(const Duration(milliseconds: 100));
          final toldBefore = told;
          answered.complete();
          await closing;

          expect((toldBefore, told), (false, true));
        });
      });

      group('a tool\'s result', () {
        late Completer<String> answer;

        Future<AgentSession> open() => agents.chat(
          SessionOptions(
            tools: [
              AgentTool(
                name: 'lookup',
                description: 'Looks an order up.',
                run: (_) => answer.future,
              ),
            ],
          ),
        );

        setUp(() => answer = Completer());

        const call =
            '{"type":"tool_call","id":"c1","name":"lookup","arguments":"{}",'
            '"request_id":"m1","turn_id":"t1"}';

        test('finished while the socket is away goes on the one that carries on', () async {
          final release = Completer<void>();
          final chat = await open();
          final first = await router.socket();
          final called = chat.events().first;
          first.send(call);
          await called;
          router.holdUpgrades = release.future;
          first.drop();
          await until(() => !chat.isConnected.value);

          answer.complete('shipped');
          release.complete();

          final second = await router.socket(1);
          expect(await second.next(), containsPair('output', 'shipped'));
          await chat.close();
        });

        test('sent on a socket that dropped before the router had it goes again', () async {
          final chat = await open();
          final first = await router.socket();
          first.send(call);
          answer.complete('shipped');
          expect(await first.next(), containsPair('output', 'shipped'));

          first.drop();

          expect(await (await router.socket(1)).next(), containsPair('output', 'shipped'));
          await chat.close();
        });

        test('the router ran is not sent again', () async {
          final chat = await open();
          final first = await router.socket();
          first.send(call);
          answer.complete('shipped');
          await first.next();
          first
            ..send('{"type":"tool_ran","tool_call_id":"c1"}')
            ..send(delta('Done', 'c2'));
          await until(() => chat.turns.isNotEmpty);

          first.drop();
          final second = await router.socket(1);
          chat.interrupt();

          expect(await second.next(), containsPair('type', 'interrupt'));
          await chat.close();
        });

        test('the router cancelled is not sent again', () async {
          final chat = await open();
          final first = await router.socket();
          first.send(call);
          answer.complete('shipped');
          await first.next();
          first
            ..send('{"type":"tool_cancel","id":"c1"}')
            ..send(delta('Done', 'c2'));
          await until(() => chat.turns.isNotEmpty);

          first.drop();
          final second = await router.socket(1);
          chat.interrupt();

          expect(await second.next(), containsPair('type', 'interrupt'));
          await chat.close();
        });

        test('the router finished is not sent again', () async {
          final chat = await open();
          final first = await router.socket();
          first.send(call);
          answer.complete('shipped');
          await first.next();
          first
            ..send(
              '{"type":"tool_call.finished","tool_call_id":"c1","tool":"lookup",'
              '"status":"success","turn_id":"t1"}',
            )
            ..send(delta('Done', 'c2'));
          await until(() => chat.turns.isNotEmpty);

          first.drop();
          final second = await router.socket(1);
          chat.interrupt();

          expect(await second.next(), containsPair('type', 'interrupt'));
          await chat.close();
        });
      });

      group('a call waiting for the person', () {
        Future<AgentSession> open() => agents.chat(
          SessionOptions(
            tools: [
              AgentTool(
                name: 'issue_refund',
                description: 'Refund an order.',
                approval: const ToolApproval(title: 'Refund?'),
                run: (_) async => 'Refunded',
              ),
            ],
          ),
        );

        const refund =
            '{"type":"tool_call","id":"c1","name":"issue_refund","arguments":"{}",'
            '"request_id":"m1","turn_id":"t1"}';

        test('keeps waiting when the router missed nothing', () async {
          final chat = await open();
          final first = await router.socket();
          first.send(refund);
          await until(() => chat.approvals.value.isNotEmpty);
          first.drop();

          (await router.socket(1)).send('{"type":"resumed","cursor":"c1","complete":true}');
          await chat.events().first;

          expect(chat.approvals.value.single.id, 'c1');
          await chat.close();
        });

        test('is let go when the router lost what was missed', () async {
          final chat = await open();
          final first = await router.socket();
          first.send(refund);
          await until(() => chat.approvals.value.isNotEmpty);
          first.drop();

          (await router.socket(1)).send('{"type":"resumed","cursor":"c1","complete":false}');
          await chat.events().first;

          expect(chat.approvals.value, isEmpty);
          await chat.close();
        });

        test('answered while the socket is away throws, and goes on waiting', () async {
          final chat = await open();
          final first = await router.socket();
          first.send(refund);
          await until(() => chat.approvals.value.isNotEmpty);
          final release = Completer<void>();
          router.holdUpgrades = release.future;
          first.drop();
          await until(() => !chat.isConnected.value);

          expect(() => chat.decide('c1', allowed: true), throwsA(isA<SocketClosedException>()));
          expect(chat.approvals.value.single.id, 'c1');
          release.complete();
          await chat.close();
        });
      });

      test('what is sent while it is away fails with why it went', () async {
        final chat = await agents.chat();
        final first = await router.socket();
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
        release.complete();
        await chat.close();
      });

      test('one whose healthchecks stop is let go and opened again', () async {
        final chat = await agents.chat();
        final first = await router.socket();

        first.send('{"type":"healthcheck","interval_ms":1000}');

        await router.socket(1).timeout(const Duration(seconds: 6));
        expect(first.closeCode, 1000);
        expect(router.upgrades.last.query, containsPair('healthcheck', 'true'));
        await chat.close();
      });

      test('one that has had no healthcheck is not taken for dead', () async {
        final chat = await agents.chat();
        await router.socket();

        // Three of the shortest intervals, and then some: a watch started at the open would
        // have let it go by now.
        await Future<void>.delayed(const Duration(milliseconds: 3500));

        expect((router.upgrades.length, chat.isConnected.value), (1, true));
        await chat.close();
      });

      test('a healthcheck interval too short to keep up with is held to a second', () async {
        final chat = await agents.chat();
        final first = await router.socket();

        first.send('{"type":"healthcheck","interval_ms":1}');
        // Many times three of what the router asked for, and less than three seconds.
        await Future<void>.delayed(const Duration(milliseconds: 500));

        expect((router.upgrades.length, chat.isConnected.value), (1, true));
        await chat.close();
      });

      group('refused when opened again', () {
        test('stops with the refusal the router answers its look-up with', () async {
          router.answer(
            'GET /v1/agents/sessions/s1',
            Answer(404, errorJson('not_found', 'session_not_found', 'no such session')),
          );
          final chat = await agents.chat();
          final first = await router.socket();
          router.refuseSockets = true;

          first.drop();

          await until(() => chat.hasStopped);
          expect(chat.failure.value, isA<RouterException>().having((e) => e.status, 'status', 404));
          expect(chat.state, ConversationState.ended);
        });

        test('stops with no failure when the look-up says the session ended', () async {
          router.answer('GET /v1/agents/sessions/s1', Answer(200, sessionJson(state: 'ended')));
          final chat = await agents.chat();
          final first = await router.socket();
          router.refuseSockets = true;

          first.drop();

          await until(() => chat.hasStopped);
          expect(chat.failure.value, isNull);
        });

        test('is tried again when the look-up gets no answer it can act on', () async {
          router.answer('GET /v1/agents/sessions/s1', Answer(503, errorJson('api', 'x', 'busy')));
          final chat = await agents.chat();
          chat.reconnection = quick;
          final first = await router.socket();
          router.refuseSockets = true;
          first.drop();
          await until(() => router.arrived.any((r) => r.path == '/v1/agents/sessions/s1'));

          router.refuseSockets = false;

          await router.socket(1);
          await until(() => chat.isConnected.value);
          await chat.close();
        });

        test('a token provider that fails with an error stops it, with no attempt after', () async {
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
          addTearDown(keyed.close);
          final chat = await keyed.chat();
          final first = await router.socket();
          // Refused for its token, so a fresh one is asked for.
          router.refuseSockets = true;

          first.drop();

          await until(() => chat.hasStopped);
          expect(
            chat.failure.value,
            isA<TransportException>().having((e) => e.cause, 'cause', isA<StateError>()),
          );
          final attempts = router.upgrades.length;
          // Long enough for another attempt, which would follow at once.
          await Future<void>.delayed(const Duration(milliseconds: 200));
          expect(router.upgrades, hasLength(attempts));
        });

        test(
          'a call whose look-up meets a token provider error stops, with no attempt after',
          () async {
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
            addTearDown(keyed.close);
            router
              ..answer('POST /v1/agents/sessions', Answer(201, sessionJson(callId: 's1')))
              // Refused for its token, so a fresh one is asked for.
              ..answer(
                'GET /v1/agents/sessions/s1',
                Answer(401, errorJson('authentication', 'invalid_token', 'token expired')),
              );
            final call = await keyed.chat();
            final first = await router.socket();

            first.drop();

            await until(() => call.hasStopped);
            expect(
              call.failure.value,
              isA<TransportException>().having((e) => e.cause, 'cause', isA<StateError>()),
            );
            // Long enough for another attempt, which would follow at once.
            await Future<void>.delayed(const Duration(milliseconds: 200));
            expect(router.upgrades, hasLength(1));
          },
        );

        test('is dialled once more with a fresh token before it is looked up', () async {
          var tokens = 0;
          final keyed = StreamAgents(url: router.url, apiKey: 'key')
            ..setUser(const StreamUser(id: 'ada'), token: () async => 'tok-${++tokens}');
          final chat = await keyed.chat();
          final first = await router.socket();
          router.refuseSocketsWith = (upgrade) => upgrade.query['token'] == 'tok-1';

          first.drop();

          await router.socket(1);
          expect(
            [for (final upgrade in router.upgrades) upgrade.query['token']],
            ['tok-1', 'tok-1', 'tok-2'],
          );
          expect(router.arrived.where((r) => r.path == '/v1/agents/sessions/s1'), isEmpty);
          await chat.close();
          keyed.close();
        });
      });

      test('keeps trying past the longest wait until the router takes it', () async {
        router.answer('GET /v1/agents/sessions/s1', Answer(503, errorJson('api', 'x', 'busy')));
        final chat = await agents.chat();
        chat.reconnection = quick;
        final first = await router.socket();
        router.refuseSockets = true;
        first.drop();
        // Many of the longest waits, with no time limit to give up at.
        await Future<void>.delayed(const Duration(milliseconds: 800));
        expect(chat.hasStopped, isFalse);

        router.refuseSockets = false;

        await router.socket(1);
        await until(() => chat.isConnected.value);
        await chat.close();
      });

      group('signing out', () {
        late StreamAgents keyed;

        setUp(() {
          keyed = StreamAgents(url: router.url, apiKey: 'key')
            ..setUser(const StreamUser(id: 'ada'), token: () async => 'tok-ada');
        });

        tearDown(() => keyed.close());

        test('detaches the sessions opened as them', () async {
          final chat = await keyed.chat();
          final socket = await router.socket();

          keyed.clearUser();

          await socket.done;
          await until(() => chat.hasStopped);
          expect(chat.failure.value, isNull);
          expect(router.happened.where((route) => route.endsWith('/stop')), isEmpty);
        });

        test('while the socket is opened again stops trying, with no failure', () async {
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
        });

        test('another user detaches the last user\'s sessions', () async {
          final chat = await keyed.chat();
          final socket = await router.socket();

          keyed.setUser(const StreamUser(id: 'bob'), token: () async => 'tok-bob');

          await socket.done;
          expect((chat.hasStopped, chat.failure.value), (true, null));
        });

        test('the same user with a new token keeps their sessions', () async {
          final chat = await keyed.chat();
          await router.socket();

          keyed.setUser(const StreamUser(id: 'ada'), token: () async => 'tok-ada-2');
          // Long enough for a detach, which would close the socket at once.
          await Future<void>.delayed(const Duration(milliseconds: 200));

          expect((chat.hasStopped, chat.isConnected.value), (false, true));
          await chat.close();
        });

        test('a session opened before any user is detached by the first', () async {
          final chat = await agents.chat();
          final socket = await router.socket();

          agents.setUser(const StreamUser(id: 'ada'), token: () async => '');

          await socket.done;
          expect(chat.hasStopped, isTrue);
        });
      });

      test('waits longer each time a socket closes as soon as it opens', () async {
        final chat = await agents.chat();
        chat.reconnection = const Reconnection(
          firstRetry: Duration(milliseconds: 100),
          lastRetry: Duration(seconds: 1),
        );
        // Each socket the router takes it drops at once, for a second and a half.
        final watch = Stopwatch()..start();
        var dropped = 0;
        while (watch.elapsed < const Duration(milliseconds: 1500)) {
          if (dropped < router.upgrades.length) {
            (await router.socket(dropped)).drop();
            dropped++;
          }
          await Future<void>.delayed(const Duration(milliseconds: 5));
        }

        // At once, then waits of 50-100, 100-200, 200-400 and 400-800 ms: at most seven
        // openings fit. With no wait, or one that never grew, dozens would.
        expect(router.upgrades.length, inInclusiveRange(4, 7));
        await chat.close();
      });

      test('a socket that stayed open a while is opened again at once', () async {
        final chat = await agents.chat();
        chat.reconnection = const Reconnection(
          firstRetry: Duration(seconds: 5),
          steadyAfter: Duration(milliseconds: 100),
        );
        final first = await router.socket();
        first.drop();
        final second = await router.socket(1);
        await until(() => chat.isConnected.value);
        // Stays open past steadyAfter, so the next drop starts the waits over.
        await Future<void>.delayed(const Duration(milliseconds: 200));
        final watch = Stopwatch()..start();

        second.drop();

        await router.socket(2);
        expect(watch.elapsed, lessThan(const Duration(seconds: 2)));
        await chat.close();
      });

      test('closing while it is opened again stops the session over HTTP', () async {
        router.answer('POST /v1/agents/sessions/s1/stop', const Answer(204));
        final chat = await agents.chat();
        final first = await router.socket();
        final release = Completer<void>();
        router.holdUpgrades = release.future;
        first.drop();
        await until(() => router.upgrades.length == 2);

        final closing = chat.close();
        release.complete();
        await closing;

        expect((chat.hasStopped, chat.failure.value), (true, null));
        expect(router.last('POST /v1/agents/sessions/s1/stop').method, 'POST');
      });

      test('closing while a socket is being opened again stops the session once it is', () async {
        router.answer('POST /v1/agents/sessions/s1/stop', const Answer(204));
        final chat = await agents.chat();
        final first = await router.socket();
        final release = Completer<void>();
        router.holdUpgrades = release.future;
        first.drop();
        await until(() => router.upgrades.length == 2);

        final closing = chat.close();
        // Long enough for the stop, which would go at once without waiting for the opening.
        await Future<void>.delayed(const Duration(milliseconds: 100));
        release.complete();
        await closing;

        // The router reopens an ended session for a socket that opens on it.
        final stop = router.happened.indexOf('POST /v1/agents/sessions/s1/stop');
        expect(stop, greaterThan(router.happened.lastIndexOf('upgraded')));
      });

      test('closing while it waits to be opened again opens nothing more', () async {
        router.answer('POST /v1/agents/sessions/s1/stop', const Answer(204));
        router.answer('GET /v1/agents/sessions/s1', Answer(503, errorJson('api', 'x', 'busy')));
        final chat = await agents.chat();
        chat.reconnection = const Reconnection(firstRetry: Duration(milliseconds: 300));
        final first = await router.socket();
        router.refuseSockets = true;
        first.drop();
        await until(() => router.arrived.any((r) => r.path == '/v1/agents/sessions/s1'));
        final attempts = router.upgrades.length;

        await chat.close();
        // Past the wait the next attempt would have been made after.
        await Future<void>.delayed(const Duration(milliseconds: 400));

        expect(router.upgrades, hasLength(attempts));
      });

      test(
        'closing a socket that drops before the router hangs up stops it with a request',
        () async {
          router.answer('POST /v1/agents/sessions/s1/stop', const Answer(204));
          final chat = await agents.chat();
          final socket = await router.socket();
          socket.onClose = () async => socket.drop();

          await chat.close();

          expect((chat.hasStopped, chat.failure.value), (true, null));
          expect(router.last('POST /v1/agents/sessions/s1/stop').method, 'POST');
        },
      );

      test('closing waits for a question asked again only so long', () async {
        router.answer('POST /v1/agents/sessions/s1/responses', Answer(202, responseJson('r1')));
        final chat = await agents.chat();
        chat.reconnection = const Reconnection(askingAgainLimit: Duration(milliseconds: 200));
        final first = await router.socket();
        await chat.responses.create('Where is order 1042?');
        final asked = router.last('POST /v1/agents/sessions/s1/responses').json as Map;
        router.hold('POST /v1/agents/sessions/s1/responses', Completer<void>().future);
        first.drop();
        (await router.socket(1)).send(
          '{"type":"resumed","cursor":"r1","complete":false,'
          '"command":{"request_id":"${asked['request_id']}","state":"interrupted"}}',
        );
        await until(() => router.happened.where((r) => r.endsWith('/responses')).length == 2);

        await chat.close().timeout(const Duration(seconds: 3));

        expect(chat.hasStopped, isTrue);
      });

      test('detaching while it is opened again tells the router nothing', () async {
        final chat = await agents.chat();
        final first = await router.socket();
        router.holdUpgrades = Completer<void>().future;
        first.drop();
        await until(() => !chat.isConnected.value);

        await chat.detach();

        expect(router.happened.where((route) => route.endsWith('/stop')), isEmpty);
        expect(chat.hasStopped, isTrue);
      });

      test('a call\'s socket that drops is opened again once the call is looked up', () async {
        router
          ..answer('POST /v1/agents/sessions', Answer(201, sessionJson(callId: 's1')))
          ..answer('GET /v1/agents/sessions/s1', Answer(200, sessionJson(callId: 's1')));
        final call = await agents.chat();
        final first = await router.socket();

        first.drop();

        await router.socket(1);
        expect(router.happened.sublist(router.happened.indexOf('GET /v1/agents/sessions/s1')), [
          'GET /v1/agents/sessions/s1',
          'upgraded',
        ]);
        await until(() => call.isConnected.value);
        await call.close();
      });

      test('a call that ended while its socket was away is followed no further', () async {
        router
          ..answer('POST /v1/agents/sessions', Answer(201, sessionJson(callId: 's1')))
          ..answer('GET /v1/agents/sessions/s1', Answer(200, sessionJson(state: 'ended')));
        final call = await agents.chat();
        final first = await router.socket();

        first.drop();

        await until(() => call.hasStopped);
        expect((call.failure.value, router.upgrades.length), (null, 1));
      });

      group('the device', () {
        late _Device device;

        setUp(() {
          device = _Device();
          deviceSignals = () => device;
        });

        tearDown(() => deviceSignals = AppAndNetwork.new);

        test('losing its network holds every attempt to open the socket again', () async {
          final chat = await agents.chat();
          final first = await router.socket();
          device.signal(const NetworkAvailable('wifi'));

          device.signal(const NetworkLost('wifi'));
          await first.done;
          // Long enough for an attempt, which is made at once after a drop.
          await Future<void>.delayed(const Duration(milliseconds: 200));

          expect((router.upgrades.length, chat.isConnected.value), (1, false));
          await chat.close();
        });

        test('getting its network back opens the socket again at once', () async {
          final chat = await agents.chat();
          await router.socket();
          device
            ..signal(const NetworkAvailable('wifi'))
            ..signal(const NetworkLost('wifi'));

          device.signal(const NetworkAvailable('wifi'));

          await router.socket(1);
          await until(() => chat.isConnected.value);
          await chat.close();
        });

        test('a start tried again hears the app afresh', () async {
          final held = AgentSession(
            Session(id: 's1', createdAt: DateTime.utc(2026), modality: SessionModality.text),
            backend: agents.backend,
            sessions: agents.sessions,
          );
          router.refuseSockets = true;
          final starting = held.start();
          // Heard while the first start was opening, and missed once the app came back.
          device
            ..signal(const Background())
            ..signal(const GraceOver());
          await expectLater(starting, throwsA(isA<TransportException>()));
          router.refuseSockets = false;

          await held.start();
          // Long enough for a socket let go to be, which would happen as it opens.
          await Future<void>.delayed(const Duration(milliseconds: 200));

          expect(held.isConnected.value, isTrue);
          await held.close();
        });

        test('a brief time in the background keeps the socket', () async {
          final chat = await agents.chat();
          await router.socket();

          device
            ..signal(const Background())
            ..signal(const Foreground());
          // Long enough for a socket let go to be opened again, which it would be at once.
          await Future<void>.delayed(const Duration(milliseconds: 200));

          expect((router.upgrades.length, chat.isConnected.value), (1, true));
          await chat.close();
        });

        test(
          'past its grace in the background the socket is let go and not opened again',
          () async {
            final chat = await agents.chat();
            final first = await router.socket();

            device
              ..signal(const Background())
              ..signal(const GraceOver());
            await first.done;
            // Long enough for an attempt, which is made at once after a drop.
            await Future<void>.delayed(const Duration(milliseconds: 200));

            expect((router.upgrades.length, chat.isConnected.value), (1, false));
            await chat.close();
          },
        );

        test('back in the foreground the socket is opened again at once', () async {
          final chat = await agents.chat();
          await router.socket();
          device
            ..signal(const Background())
            ..signal(const GraceOver());

          device.signal(const Foreground());

          await router.socket(1);
          await until(() => chat.isConnected.value);
          await chat.close();
        });

        test(
          'a socket dropped while the app is away is opened again only once it is back',
          () async {
            final chat = await agents.chat();
            final first = await router.socket();
            device.signal(const Background());

            await first.close(1011, 'the relay to the session ended');
            // Long enough for an attempt, which is made at once after a drop.
            await Future<void>.delayed(const Duration(milliseconds: 200));
            final whileAway = router.upgrades.length;
            device.signal(const Foreground());

            await router.socket(1);
            expect(whileAway, 1);
            await chat.close();
          },
        );

        test('a session on a call keeps its socket in the background', () async {
          router.answer('POST /v1/agents/sessions', Answer(201, sessionJson(callId: 's1')));
          final call = await agents.chat();
          await router.socket();

          device
            ..signal(const Background())
            ..signal(const GraceOver());
          // Long enough for the socket to be let go, which would happen at once.
          await Future<void>.delayed(const Duration(milliseconds: 200));

          expect((router.upgrades.length, call.isConnected.value), (1, true));
          await call.close();
        });

        test('cellular back after an outage waits for the network to settle', () async {
          final chat = await agents.chat();
          await router.socket();
          device
            ..signal(const NetworkAvailable('wifi'))
            ..signal(const NetworkLost('wifi'));
          // Past the moment a handover from one network to the next takes.
          await Future<void>.delayed(const Duration(milliseconds: 1100));

          device.signal(const NetworkAvailable('mobile', cellular: true));
          // Long enough for an attempt, which would be made at once without the wait.
          await Future<void>.delayed(const Duration(milliseconds: 200));
          final settling = router.upgrades.length;
          device.signal(const Settled());

          await router.socket(1);
          expect(settling, 1);
          await chat.close();
        });

        test('moving to another network opens the socket again on it', () async {
          final chat = await agents.chat();
          final first = await router.socket();
          device.signal(const NetworkAvailable('wifi'));

          device.signal(const NetworkAvailable('mobile', cellular: true));

          await first.done;
          await router.socket(1);
          await chat.close();
        });
      });
    });

    test('closing says so over the socket and is safe to repeat', () async {
      final chat = await agents.chat();
      final socket = await router.socket();

      await chat.close();
      await chat.close();

      expect(await socket.next(), {'type': 'close'});
      await socket.done;
      expect(socket.closeCode, 1000);
      expect((chat.hasStopped, chat.failure.value), (true, null));
      expect(router.happened.where((route) => route.endsWith('/stop')), isEmpty);
    });

    test('closing keeps reading until the router hangs up', () async {
      final chat = await agents.chat();
      final socket = await router.socket();
      socket.onClose = () async {
        await Future<void>.delayed(const Duration(milliseconds: 100));
        socket.send('{"type":"left","at":"2026-09-24T15:54:56Z"}');
        await socket.close(1000, 'the session ended');
      };
      final seen = chat.events().map((event) => event.type).toList();

      await chat.close();

      expect(await seen, ['left']);
      expect(chat.failure.value, isNull);
    });

    test('closing stops a session whose router never hangs up with a request', () async {
      // The close frame may have been lost behind a proxy, leaving the agent running.
      router.answer('POST /v1/agents/sessions/s1/stop', const Answer(204));
      final chat = await agents.chat();
      final socket = await router.socket();
      socket.onClose = () async {};
      final watch = Stopwatch()..start();

      await chat.close();

      expect(watch.elapsed, greaterThanOrEqualTo(const Duration(seconds: 5)));
      await socket.done;
      expect((chat.hasStopped, chat.failure.value), (true, null));
      expect(router.last('POST /v1/agents/sessions/s1/stop').method, 'POST');
    });

    test('closing a session whose socket dropped stops it with a request', () async {
      router.answer('POST /v1/agents/sessions/s1/stop', const Answer(204));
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

      expect(router.last('POST /v1/agents/sessions/s1/stop').method, 'POST');
    });

    test('closing a session the router no longer has is not a failure', () async {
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

      expect(router.last('POST /v1/agents/sessions/s1/stop').method, 'POST');
    });

    test('closing with the router out of reach does not throw, the second time either', () async {
      router.answer('POST /v1/agents/sessions/s1/stop', const Answer.hangUp());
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

    test('closing returns although the token provider never answers', () {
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
        chat.close().then((_) => closed = true);

        time.elapse(const Duration(seconds: 45));

        expect(closed, isTrue);
        hanging.close();
      });
    });

    test('closing passes on a mistake in the token provider', () async {
      final keyed = StreamAgents(url: router.url, apiKey: 'key')
        ..setUser(const StreamUser(id: 'ada'), token: () => throw TypeError());
      addTearDown(keyed.close);
      final chat = AgentSession(
        Session(id: 's1', createdAt: DateTime.utc(2026), modality: SessionModality.text),
        backend: keyed.backend,
        sessions: keyed.sessions,
      );

      await expectLater(chat.close(), throwsA(isA<TypeError>()));
      expect(chat.state, ConversationState.ended);
    });

    test('closing ends the conversation here before the router answers the stop', () async {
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

    test('a session whose socket could not get a token is stopped, not left running', () async {
      // The token server goes away for a moment: a request refused for the first token cannot
      // get a second, and nor can the socket, but the stop after it can.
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
      addTearDown(keyed.close);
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
      // The 401 drops the token held, and with the server down no other is held after it.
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
    });

    test('voice follows its conversation even when asked not to watch', () async {
      final call = await agents.voice(const SessionOptions(watch: false));

      expect(call.isConnected.value, isTrue);
      expect(router.upgrades, hasLength(1));
      await call.close();
    });

    test('voice declares its tools even when asked not to watch', () async {
      final call = await agents.voice(
        SessionOptions(
          watch: false,
          tools: [AgentTool(name: 'now', description: 'The time.', run: (_) async => 'noon')],
        ),
      );

      final created = jsonDecode(router.last('POST /v1/agents/sessions').body) as Map;
      expect((created['tools'] as List).map((tool) => (tool as Map)['name']), ['now']);
      await call.close();
    });

    test('closing a session whose socket closed with no code stops it with a request', () async {
      router.answer('POST /v1/agents/sessions/s1/stop', const Answer(204));
      final chat = await agents.chat();
      final socket = await router.socket();
      await socket.close();
      await until(() => chat.hasStopped);

      await chat.close();

      expect(router.last('POST /v1/agents/sessions/s1/stop').method, 'POST');
    });

    test(
      'closing while the socket opens stops the session only once the opening is over',
      () async {
        // Watching an ended conversation carries it on, so an upgrade landing after the stop
        // would start the agent again.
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
      },
    );

    group('an unstarted session', () {
      late AgentSession chat;

      setUp(() {
        chat = AgentSession(
          Session(id: 's1', createdAt: DateTime.utc(2026), modality: SessionModality.text),
          backend: agents.backend,
          sessions: agents.sessions,
        );
      });

      test('started twice at once opens one socket', () async {
        await Future.wait([chat.start(), chat.start()]);
        await router.socket();
        await pumpEventQueue();

        expect(router.upgrades, hasLength(1));
        expect(chat.isConnected.value, isTrue);
        await chat.close();
      });

      test('closed while starting opens no socket and stays closed', () async {
        router.answer('POST /v1/agents/sessions/s1/stop', const Answer(204));

        final started = chat.start();
        await chat.close();
        await started;
        await pumpEventQueue();

        expect(router.upgrades, isEmpty);
        expect((chat.hasStopped, chat.failure.value), (true, null));
        expect(router.last('POST /v1/agents/sessions/s1/stop').method, 'POST');
      });

      test('detached while asking for its token opens no socket once it has one', () async {
        final token = Completer<String>();
        final keyed = StreamAgents(url: router.url, apiKey: 'key')
          ..setUser(StreamUser(id: 'ada'), token: () => token.future);
        addTearDown(keyed.close);
        final held = AgentSession(
          Session(id: 's1', createdAt: DateTime.utc(2026), modality: SessionModality.text),
          backend: keyed.backend,
          sessions: keyed.sessions,
        );

        final started = held.start();
        await held.detach();
        token.complete('tok');
        await started;
        await pumpEventQueue();

        expect(router.upgrades, isEmpty);
        expect((held.hasStopped, held.failure.value), (true, null));
      });

      test('detached before it started opens no socket when started', () async {
        await chat.detach();
        await chat.start();
        await pumpEventQueue();

        expect(router.upgrades, isEmpty);
        expect((chat.hasStopped, chat.failure.value), (true, null));
      });

      test('opens when started again after its socket was refused', () async {
        router.refuseSockets = true;
        await expectLater(chat.start(), throwsA(isA<TransportException>()));

        router.refuseSockets = false;
        await chat.start();

        expect(chat.isConnected.value, isTrue);
        await chat.close();
      });

      test('a refused socket does not end the conversation', () async {
        router.refuseSockets = true;

        await expectLater(chat.start(), throwsA(isA<TransportException>()));

        expect(chat.state, isNot(ConversationState.ended));
      });

      test(
        'a listener from before a refused socket hears the conversation once it opens',
        () async {
          final heard = chat.events().map((event) => event.type).first;
          router.refuseSockets = true;
          await expectLater(chat.start(), throwsA(isA<TransportException>()));

          router.refuseSockets = false;
          await chat.start();
          (await router.socket()).send('{"type":"responding","turn_id":"t1"}');

          expect(await heard.timeout(const Duration(seconds: 5)), 'responding');
          await chat.close();
        },
      );

      test('a router it cannot reach is a TransportException', () async {
        final unreachable = StreamAgents(url: Uri.parse('http://127.0.0.1:9'), customerId: 'acme');
        addTearDown(unreachable.close);
        final held = AgentSession(
          Session(id: 's1', createdAt: DateTime.utc(2026), modality: SessionModality.text),
          backend: unreachable.backend,
          sessions: unreachable.sessions,
        );

        await expectLater(held.start(), throwsA(isA<TransportException>()));
      });

      test('a router it cannot reach keeps its token, started again too', () async {
        var minted = 0;
        final unreachable = StreamAgents(url: Uri.parse('http://127.0.0.1:9'), apiKey: 'key')
          ..setUser(const StreamUser(id: 'ada'), token: () async => 'token-${++minted}');
        addTearDown(unreachable.close);
        final held = AgentSession(
          Session(id: 's1', createdAt: DateTime.utc(2026), modality: SessionModality.text),
          backend: unreachable.backend,
          sessions: unreachable.sessions,
        );

        await expectLater(held.start(), throwsA(isA<TransportException>()));
        await expectLater(held.start(), throwsA(isA<TransportException>()));

        expect(minted, 1);
      });

      test('talking to it after its socket was refused is a StateError', () async {
        router.refuseSockets = true;
        await expectLater(chat.start(), throwsA(isA<TransportException>()));

        expect(() => chat.interrupt(), throwsStateError);
      });

      test('a refused socket with no token to renew is dialled once', () async {
        router.refuseSockets = true;

        await expectLater(chat.start(), throwsA(isA<TransportException>()));

        expect(router.upgrades, hasLength(1));
      });

      group('with a token', () {
        late AgentSession held;
        var minted = 0;

        setUp(() {
          minted = 0;
          final keyed = StreamAgents(url: router.url, apiKey: 'key')
            ..setUser(const StreamUser(id: 'ada'), token: () async => 'token-${++minted}');
          addTearDown(keyed.close);
          held = AgentSession(
            Session(id: 's1', createdAt: DateTime.utc(2026), modality: SessionModality.text),
            backend: keyed.backend,
            sessions: keyed.sessions,
          );
        });

        test('a socket refused for its token opens with a fresh one', () async {
          router.refuseSocketsWith = (upgrade) => upgrade.query['token'] == 'token-1';

          await held.start();

          expect(held.isConnected.value, isTrue);
          expect(router.upgrades.last.query['token'], 'token-2');
          await held.close();
        });

        test('a socket refused again is not dialled a third time', () async {
          router.refuseSockets = true;

          await expectLater(held.start(), throwsA(isA<TransportException>()));

          expect(router.upgrades.map((upgrade) => upgrade.query['token']), ['token-1', 'token-2']);
        });
      });

      group('signed out or replaced while its socket opens', () {
        late StreamAgents keyed;
        late AgentSession held;

        /// A session for ada whose token is handed over only once [change] ran, as a sign-out
        /// or another sign-in landing while the socket is on its way.
        void openAs(void Function() change) {
          keyed = StreamAgents(url: router.url, apiKey: 'key')
            ..setUser(
              const StreamUser(id: 'ada'),
              token: () async {
                change();
                return 'token-ada';
              },
            );
          addTearDown(keyed.close);
          held = AgentSession(
            Session(id: 's1', createdAt: DateTime.utc(2026), modality: SessionModality.text),
            backend: keyed.backend,
            sessions: keyed.sessions,
          );
          router.refuseSockets = true;
        }

        test('another user signing in lets the session go before its socket is dialled', () async {
          openAs(() => keyed.setUser(const StreamUser(id: 'bob'), token: () async => 'token-bob'));

          await held.start();

          await until(() => held.hasStopped);
          expect(router.upgrades, isEmpty);
        });

        test('the user signing out lets the session go before its socket is dialled', () async {
          openAs(() => keyed.clearUser());

          await held.start();

          await until(() => held.hasStopped);
          expect(router.upgrades, isEmpty);
        });
      });

      group('refused while a fresh token is asked for', () {
        late AgentSession held;
        late Completer<String> fresh;
        late Completer<void> asked;

        setUp(() {
          fresh = Completer<String>();
          asked = Completer<void>();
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
          addTearDown(keyed.close);
          held = AgentSession(
            Session(id: 's1', createdAt: DateTime.utc(2026), modality: SessionModality.text),
            backend: keyed.backend,
            sessions: keyed.sessions,
          );
          router.refuseSocketsWith = (upgrade) => upgrade.query['token'] == 'token-1';
        });

        test('talking to it meanwhile is a StateError', () async {
          final started = held.start();
          await asked.future;

          expect(held.interrupt, throwsStateError);
          fresh.complete('token-2');
          await started;
          await held.close();
        });

        test('closed meanwhile dials no more and stays closed', () async {
          router.answer('POST /v1/agents/sessions/s1/stop', const Answer(204));
          final started = held.start();
          await asked.future;

          // Its stop waits for the token too.
          final closing = held.close();
          fresh.complete('token-2');
          await closing;
          await started;
          await pumpEventQueue();

          expect(router.upgrades, hasLength(1));
          expect((held.hasStopped, held.failure.value), (true, null));
        });
      });
    });

    test(
      'a session whose socket cannot open is stopped rather than left holding the agent',
      () async {
        router
          ..answer('POST /v1/agents/sessions/s1/stop', const Answer(204))
          ..refuseSockets = true;

        await expectLater(agents.chat(), throwsA(isA<TransportException>()));
        expect(router.last('POST /v1/agents/sessions/s1/stop').method, 'POST');
        expect(router.arrived.where((request) => request.method == 'DELETE'), isEmpty);
      },
    );

    test('a socket that cannot open says why without the token', () async {
      router
        ..answer('POST /v1/agents/sessions/s1/stop', const Answer(204))
        ..refuseSockets = true;
      final keyed = StreamAgents(url: router.url, apiKey: 'key')
        ..setUser(StreamUser(id: 'ada'), token: () async => 'secret-tok');
      addTearDown(keyed.close);

      final error = await keyed.chat().then<Object>(
        (_) => fail('the socket opened'),
        onError: (Object error) => error,
      );

      expect(error, isA<TransportException>());
      expect('$error', allOf(contains('was not upgraded'), isNot(contains('secret-tok'))));
      expect('${(error as TransportException).cause}', isNot(contains('secret-tok')));
    });

    test('a frame over 16 MiB ends the conversation rather than being read', () async {
      final chat = await agents.chat();
      final socket = await router.socket();

      socket.send('{"type":"response_delta","turn_id":"t1","text":"${'a' * (17 * 1024 * 1024)}"}');

      await until(() => chat.hasStopped);
      expect(chat.failure.value, isA<UnreadableException>());
      expect(chat.turns, isEmpty);
    });

    test('deleting takes the conversation away and ends it here', () async {
      router.answer('DELETE /v1/agents/sessions/s1', const Answer(204));
      final chat = await agents.chat();
      final socket = await router.socket();

      await chat.delete();

      expect(router.last('DELETE /v1/agents/sessions/s1').method, 'DELETE');
      await socket.done;
      expect((chat.hasStopped, chat.failure.value), (true, null));
    });

    test('closing a deleted conversation has nothing left to stop', () async {
      router.answer('DELETE /v1/agents/sessions/s1', const Answer(204));
      final chat = await agents.chat();
      await chat.delete();

      await chat.close();

      expect(router.happened.where((route) => route.contains('/stop')), isEmpty);
    });

    test('renaming refreshes the session and keeps the conversation open', () async {
      router.answer(
        'PATCH /v1/agents/sessions/s1',
        Answer(200, {...sessionJson(), 'title': 'Billing', 'description': 'Refund'}),
      );
      final chat = await agents.chat();

      final renamed = await chat.update(title: 'Billing', description: 'Refund');

      expect(router.last('PATCH /v1/agents/sessions/s1').json, {
        'title': 'Billing',
        'description': 'Refund',
      });
      expect(renamed.title, 'Billing');
      expect(chat.session.title, 'Billing');
      expect(chat.session.description, 'Refund');
      expect(chat.isConnected.value, isTrue);
      await chat.close();
    });

    test('pinning and unpinning refresh the session and keep the conversation open', () async {
      router.answerInTurn('PATCH /v1/agents/sessions/s1', [
        Answer(200, {...sessionJson(), 'pinned_at': '2026-11-11T10:00:00Z'}),
        Answer(200, sessionJson()),
      ]);
      final chat = await agents.chat();

      final pinned = await chat.pin();
      final pin = router.last('PATCH /v1/agents/sessions/s1').json;
      final during = chat.session.pinnedAt;
      final unpinned = await chat.unpin();

      expect(pin, {'pinned': true});
      expect(pinned.pinnedAt, DateTime.utc(2026, 11, 11, 10));
      expect(during, DateTime.utc(2026, 11, 11, 10));
      expect(router.last('PATCH /v1/agents/sessions/s1').json, {'pinned': false});
      expect(unpinned.pinnedAt, isNull);
      expect(chat.session.pinnedAt, isNull);
      expect(chat.isConnected.value, isTrue);
      await chat.close();
    });

    test('voice puts a written conversation on its call and takes it off again', () async {
      router
        ..answer(
          'POST /v1/agents/sessions/s1/voice',
          Answer(200, {...sessionJson(), 'call_id': 's1', 'text': false}),
        )
        ..answer('DELETE /v1/agents/sessions/s1/voice', Answer(200, sessionJson()));
      final chat = await agents.chat();

      await chat.startVoice();
      expect(chat.session.callId, 's1');
      expect(chat.session.isText, isFalse);

      await chat.stopVoice();
      expect(chat.session.callId, isEmpty);
      expect(chat.session.isText, isTrue);
      expect(chat.isConnected.value, isTrue);
      await chat.close();
    });

    test('a fork branches this session at the response asked for', () async {
      router.answer('POST /v1/agents/sessions/s1/fork', Answer(201, sessionJson(id: 's2')));
      final chat = await agents.chat();

      final fork = await chat.fork(const ForkOptions(responseId: 'r1'));

      expect(fork.id, 's2');
      expect(router.arrived.last.path, '/v1/agents/sessions/s1/fork');
      expect(router.arrived.last.json, {'response_id': 'r1'});
      await chat.close();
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
