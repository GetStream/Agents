import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:http/http.dart' as http;
import 'package:stream_agents_core/src/backend.dart'
    show expireBackendToken, sdkVersion, streamClient;
import 'package:stream_agents_core/src/generated/api.dart' as api;
import 'package:stream_agents_core/src/guests.dart';
import 'package:stream_agents_core/stream_agents_core.dart';
import 'package:test/test.dart';
import 'package:yaml/yaml.dart';

import 'support/fixtures.dart';
import 'support/router.dart';

/// Runs [body] with a freshly started [TestRouter] and keyed [StreamAgents], closing both
/// afterwards so concurrent or stateful scenarios never share router queues.
Future<void> _withKeyed(
  Future<void> Function(TestRouter router, StreamAgents keyed) body, {
  StreamUser? user,
  Future<String> Function()? token,
}) async {
  final router = await TestRouter.start();
  final keyed = StreamAgents(url: router.url, apiKey: 'key');
  if (user != null && token != null) {
    keyed.setUser(user, token: token);
  }
  try {
    await body(router, keyed);
  } finally {
    keyed.close();
    await router.close();
  }
}

void main() {
  late TestRouter router;
  late StreamAgents agents;

  setUp(() async {
    router = await TestRouter.start();
    agents = StreamAgents(url: router.url, customerId: 'acme');
  });

  tearDown(() async {
    agents.close();
    await router.close();
  });

  group('Backend', () {
    test(
      'configures URLs, regions, auth headers, socket URIs, version, and client ownership',
      () async {
        // Release version matches pubspec.yaml.
        final pubspec = loadYaml(File('pubspec.yaml').readAsStringSync()) as YamlMap;
        expect(sdkVersion, pubspec['version']);

        // Default hosted URL and valid/invalid region URLs.
        final defaultBackend = Backend(apiKey: 'key')
          ..setUser(const StreamUser(id: 'ada'), token: () async => 'token');
        expect(defaultBackend.url, Backend.defaultUrl);
        expect(defaultBackend.url.toString(), 'https://accelerate.gcp.stream-io-api.com');
        expect(
          Backend.regionUrl('us-east4').toString(),
          'https://accelerate-us-east4.gcp.stream-io-api.com',
        );
        expect(
          Backend.regionUrl('europe-west4').toString(),
          'https://accelerate-europe-west4.gcp.stream-io-api.com',
        );
        for (final name in [
          '',
          'US-EAST4',
          'us-east4.evil.com/x',
          'us-east4\n',
          'us_east4',
          'useast4',
          'us-east',
        ]) {
          expect(() => Backend.regionUrl(name), throwsArgumentError, reason: name);
        }

        // Missing auth configuration and apiKey without token.
        expect(() => Backend(url: Uri.parse('http://x')), throwsArgumentError);
        final noToken = StreamAgents(url: router.url, apiKey: 'key');
        await expectLater(noToken.sessions.get('s1'), throwsStateError);
        noToken.close();
        expect(router.arrived, isEmpty);

        // Customer-id mode headers and setUser updates.
        router.answer('GET /v1/agents/sessions/s1', Answer(200, sessionJson()));
        agents.setUser(const StreamUser(id: 'ada'), token: () async => 'token');
        await agents.sessions.get('s1');
        final firstReq = router.last('GET /v1/agents/sessions/s1');
        expect(firstReq.header('X-Customer-Id'), isNull);
        expect(firstReq.header('Stream-Auth-Type'), isNull);
        expect(firstReq.header('X-Stream-User-Id'), isNull);
        expect(firstReq.header('X-Stream-Client'), 'stream-agents-dart-v$sdkVersion');
        expect(firstReq.header('User-Agent'), 'stream-agents-dart/$sdkVersion');
        expect(
          firstReq.header('Authorization'),
          'Bearer ${Backend.unsignedToken(appId: 'acme', userId: 'ada')}',
        );

        agents.setUser(const StreamUser(id: 'bob'), token: () async => 'token');
        await agents.sessions.get('s1');
        final bobProtocols = await agents.backend.socketProtocols();
        expect(
          router.last('GET /v1/agents/sessions/s1').header('Authorization'),
          'Bearer ${Backend.unsignedToken(appId: 'acme', userId: 'bob')}',
        );
        expect(bobProtocols, [
          Backend.wsProtocol,
          '${Backend.wsAuthPrefix}${Backend.unsignedToken(appId: 'acme', userId: 'bob')}',
        ]);

        // Customer id beside apiKey routes by customer id and reserves apiKey/token for Stream.
        var streamAsked = 0;
        final local = StreamAgents(url: router.url, customerId: 'acme', apiKey: 'stream-key')
          ..setUser(const StreamUser(id: 'jlahey'), token: () async => 'token-${++streamAsked}');
        addTearDown(local.close);
        await local.sessions.get('s1');
        expect(streamAsked, 0);
        final localReq = router.last('GET /v1/agents/sessions/s1');
        expect(localReq.header('X-Customer-Id'), isNull);
        expect(localReq.header('X-Stream-User-Id'), isNull);
        expect(localReq.query['api_key'], isNull);
        expect(
          localReq.header('Authorization'),
          'Bearer ${Backend.unsignedToken(appId: 'acme', userId: 'jlahey')}',
        );
        expect((await local.backend.streamCredentials()).apiKey, 'stream-key');
        expect(streamAsked, 1);

        // Socket URI and subprotocol construction for customerId (with base path) and apiKey modes.
        final custBackend = Backend(
          url: Uri.parse('https://router.example/base'),
          customerId: 'acme',
        )..setUser(const StreamUser(id: 'ada'), token: () async => 'token');
        final custUrl = await custBackend.socketUri('/v1/agents/sessions/s1/events', {
          'decisions': 'false',
        });
        final custProtocols = await custBackend.socketProtocols();
        expect(custUrl.scheme, 'wss');
        expect(custUrl.path, '/base/v1/agents/sessions/s1/events');
        expect(custUrl.queryParameters, {'decisions': 'false', 'X-Stream-Client': streamClient});
        expect(custProtocols.first, 'stream-agents.v1');
        final [wsHeader, wsPayload, wsSignature] = custProtocols.last
            .substring('stream-auth.'.length)
            .split('.');
        Object? decodeJwtPart(String part) =>
            jsonDecode(utf8.decode(base64Url.decode(base64Url.normalize(part))));
        expect(decodeJwtPart(wsHeader), {'typ': 'JWT'});
        expect(decodeJwtPart(wsPayload), {
          'kind': 'authenticated',
          'app_id': 'acme',
          'user_id': 'ada',
        });
        expect(wsSignature, isEmpty);

        for (final url in [
          Uri.parse('http://localhost:8080'),
          Backend.defaultUrl,
          Backend.regionUrl('europe-west4'),
        ]) {
          final keyBackend = Backend(url: url, apiKey: 'key')
            ..setUser(const StreamUser(id: 'ada'), token: () async => 'token');
          final keySocket = await keyBackend.socketUri('/v1/agents/sessions/s1/events');
          expect(await keyBackend.socketProtocols(), ['stream-agents.v1', 'stream-auth.token']);
          expect(keySocket.queryParameters, {'api_key': 'key', 'X-Stream-Client': streamClient});
        }

        // Owned HTTP client is closed on close(); injected client stays open.
        final own = StreamAgents(url: router.url, customerId: 'acme');
        own.close();
        await expectLater(own.sessions.get('s1'), throwsA(isA<TransportException>()));

        final appsClient = http.Client();
        addTearDown(appsClient.close);
        final shared = StreamAgents(url: router.url, customerId: 'acme', httpClient: appsClient);
        shared.close();
        expect((await shared.sessions.get('s1')).id, 's1');
      },
    );

    test('validates path ids, refuses redirects, and caps responses at 16 MiB', () async {
      // Empty or dot-segment IDs fail before HTTP or WebSocket requests.
      for (final id in ['', '.', '..']) {
        await expectLater(
          agents.sessions.get(id),
          throwsA(isA<ConfigurationException>()),
          reason: '"$id"',
        );
        await expectLater(
          agents.scheduledTasks.get(id),
          throwsA(isA<ConfigurationException>()),
          reason: '"$id"',
        );
        final session = AgentSession(
          Session(id: id, createdAt: DateTime.utc(2026), modality: SessionModality.text),
          backend: agents.backend,
          sessions: agents.sessions,
        );
        await expectLater(session.start(), throwsA(isA<ConfigurationException>()), reason: '"$id"');
      }
      expect(router.arrived, isEmpty);
      expect(router.upgrades, isEmpty);

      // 302 redirect is surfaced as RouterException and never leaks tokens to another origin.
      final elsewhere = await TestRouter.start();
      addTearDown(elsewhere.close);
      router.answer(
        'GET /v1/agents/sessions/s1',
        Answer(302, null, {'Location': '${elsewhere.url}/v1/agents/sessions/s1'}),
      );
      final keyed = StreamAgents(url: router.url, apiKey: 'key')
        ..setUser(const StreamUser(id: 'ada'), token: () async => 'secret');
      addTearDown(keyed.close);

      await expectLater(
        keyed.sessions.get('s1'),
        throwsA(isA<RouterException>().having((e) => e.status, 'status', 302)),
      );
      expect(elsewhere.arrived, isEmpty);

      // Oversized (>16 MiB) response body throws UnreadableException.
      router.answer(
        'GET /v1/agents/sessions/s1',
        Answer(200, {...sessionJson(), 'title': 'a' * (17 * 1024 * 1024)}),
      );
      await expectLater(agents.sessions.get('s1'), throwsA(isA<UnreadableException>()));
    });

    test(
      'caches api-key tokens across requests, switches on setUser, and retries throwing providers',
      () async {
        router
          ..answer('POST /v1/agents/sessions', Answer(201, sessionJson()))
          ..answer('GET /v1/agents/sessions/s1', Answer(200, sessionJson()));

        // Concurrent requests and socket handshake share one token fetch.
        var asked = 0;
        final keyed = StreamAgents(url: router.url, apiKey: 'key')
          ..setUser(
            const StreamUser(id: 'ada'),
            token: () async {
              final count = ++asked;
              await Future<void>.delayed(const Duration(milliseconds: 20));
              return 'token-$count';
            },
          );
        addTearDown(keyed.close);

        await Future.wait([keyed.sessions.get('s1'), keyed.sessions.get('s1')]);
        final chat = await keyed.chat();
        addTearDown(chat.close);

        expect(asked, 1);
        final request = router.last('GET /v1/agents/sessions/s1');
        expect(request.query['api_key'], 'key');
        expect(request.header('X-Api-Key'), isNull);
        expect(request.header('Authorization'), 'Bearer token-1');
        expect(request.header('Stream-Auth-Type'), isNull);
        expect(request.header('X-Stream-Client'), 'stream-agents-dart-v$sdkVersion');
        expect(request.header('User-Agent'), 'stream-agents-dart/$sdkVersion');
        expect(request.header('X-Customer-Id'), isNull);
        expect(router.upgrades.single.wsToken, 'token-1');
        expect(router.upgrades.single.query.containsKey('token'), isFalse);

        // Switching users via setUser replaces the cached token immediately.
        keyed.setUser(const StreamUser(id: 'bob'), token: () async => 'token-for-bob');
        await keyed.sessions.get('s1');
        expect(
          router.last('GET /v1/agents/sessions/s1').header('Authorization'),
          'Bearer token-for-bob',
        );

        // A throwing token provider is not cached and is retried on the next call.
        var tries = 0;
        final flaky = StreamAgents(url: router.url, apiKey: 'key')
          ..setUser(
            const StreamUser(id: 'ada'),
            token: () async => ++tries == 1 ? throw StateError('offline') : 'token-2',
          );
        addTearDown(flaky.close);

        await expectLater(flaky.sessions.get('s1'), throwsStateError);
        await flaky.sessions.get('s1');
        expect(tries, 2);
        expect(router.last('GET /v1/agents/sessions/s1').header('Authorization'), 'Bearer token-2');
      },
    );

    test(
      'renews tokens once on 401 with single-flight dedupe and respects setUser races',
      () async {
        final expired = Answer(401, errorJson('authentication', 'token_expired', 'expired'));

        // 1. Retries once on 401 and stops on a second 401.
        await _withKeyed((r, keyed) async {
          var asked = 0;
          keyed.setUser(const StreamUser(id: 'ada'), token: () async => 'token-${++asked}');
          r.answerInTurn('GET /v1/agents/sessions/s1', [expired, Answer(200, sessionJson())]);
          await keyed.sessions.get('s1');
          expect(asked, 2);
          expect(r.last('GET /v1/agents/sessions/s1').header('Authorization'), 'Bearer token-2');

          r.answer(
            'GET /v1/agents/sessions/s1',
            Answer(401, errorJson('authentication', 'bad', 'bad')),
          );
          await expectLater(
            keyed.sessions.get('s1'),
            throwsA(isA<RouterException>().having((e) => e.status, 'status', 401)),
          );
          expect(asked, 3);
        });

        // 2. Late 401 for an older token reuses the newer token already fetched.
        await _withKeyed((r, keyed) async {
          var asked = 0;
          keyed.setUser(const StreamUser(id: 'ada'), token: () async => 'token-${++asked}');
          final late = Completer<void>();
          r
            ..hold('GET /v1/agents/sessions/s1', late.future)
            ..answerInTurn('GET /v1/agents/sessions/s1', [expired, Answer(200, sessionJson())])
            ..answerInTurn('GET /v1/agents/sessions/s2', [
              expired,
              Answer(200, sessionJson(id: 's2')),
            ]);

          final first = keyed.sessions.get('s1');
          await keyed.sessions.get('s2');
          expect(r.last('GET /v1/agents/sessions/s2').header('Authorization'), 'Bearer token-2');
          late.complete();
          await first;

          expect(asked, 2);
          expect(r.last('GET /v1/agents/sessions/s1').header('Authorization'), 'Bearer token-2');
        });

        // 3. 401 after setUser named a different user is not retried as the new user.
        await _withKeyed(user: const StreamUser(id: 'ada'), token: () async => 'token-for-ada', (
          r,
          keyed,
        ) async {
          final refused = Completer<void>();
          r
            ..hold('POST /v1/agents/sessions', refused.future)
            ..answerInTurn('POST /v1/agents/sessions', [expired, Answer(201, sessionJson())]);

          final opening = keyed.sessions.create(
            const SessionOptions(title: "Ada's notes", watch: false),
          );
          await until(() => r.arrived.isNotEmpty);
          keyed.setUser(const StreamUser(id: 'bob'), token: () async => 'token-for-bob');
          refused.complete();

          await expectLater(
            opening,
            throwsA(isA<RouterException>().having((e) => e.status, 'status', 401)),
          );
          expect(r.arrived.map((request) => request.header('Authorization')), [
            'Bearer token-for-ada',
          ]);
        });

        // 4. 401 after setUser named the same user retries with their new token.
        await _withKeyed(user: const StreamUser(id: 'ada'), token: () async => 'token-1', (
          r,
          keyed,
        ) async {
          final refused = Completer<void>();
          r
            ..hold('GET /v1/agents/sessions/s1', refused.future)
            ..answerInTurn('GET /v1/agents/sessions/s1', [expired, Answer(200, sessionJson())]);

          final reading = keyed.sessions.get('s1');
          await until(() => r.arrived.isNotEmpty);
          keyed.setUser(const StreamUser(id: 'ada'), token: () async => 'token-2');
          refused.complete();
          await reading;

          expect(r.last('GET /v1/agents/sessions/s1').header('Authorization'), 'Bearer token-2');
        });

        // 5. Concurrent expirations coalesce into a single new token fetch.
        var asked = 0;
        final fetching = Completer<void>();
        final backend = Backend(apiKey: 'key')
          ..setUser(
            const StreamUser(id: 'ada'),
            token: () async {
              final count = ++asked;
              if (count == 2) await fetching.future;
              return 'token-$count';
            },
          );
        final first = await backend.headers();
        expect(expireBackendToken(backend, first, sentFor: 'ada'), isTrue);
        final retried = backend.headers();
        await until(() => asked == 2);
        expect(expireBackendToken(backend, first, sentFor: 'ada'), isTrue);
        fetching.complete();
        final retry = await retried;
        final again = await backend.headers();
        expect(retry['Authorization'], 'Bearer token-2');
        expect(again['Authorization'], 'Bearer token-2');
        expect(asked, 2);
      },
    );

    test(
      'maps router error envelopes, non-envelope/empty/long refusals, unreadable JSON, and transport errors',
      () async {
        // Unreadable JSON field names the offending path.
        router.answer('GET /v1/agents/sessions/s1', Answer(200, {...sessionJson(), 'id': 7}));
        await expectLater(
          agents.sessions.get('s1'),
          throwsA(isA<UnreadableException>().having((e) => e.what, 'what', contains('Session.id'))),
        );

        // 404 with operation, message formatting with X-Request-Id.
        router.answer(
          'GET /v1/agents/sessions/s1',
          Answer(404, errorJson('not_found', 'not_found', 'no such session'), {
            'X-Request-Id': 'req-7f3a',
          }),
        );
        await expectLater(
          agents.sessions.get('s1'),
          throwsA(
            isA<RouterException>()
                .having((e) => e.status, 'status', 404)
                .having((e) => e.reason, 'reason', 'no such session')
                .having((e) => e.operation, 'operation', 'getSession')
                .having(
                  (e) => e.message,
                  'message',
                  'the router answered 404: no such session (request req-7f3a)',
                ),
          ),
        );

        // 500 full error envelope with docUrl and requestId.
        router.answer(
          'GET /v1/agents/sessions/s1',
          Answer(500, errorJson('internal', 'internal_error', 'something went wrong'), {
            'X-Request-Id': 'req-7f3a',
          }),
        );
        await expectLater(
          agents.sessions.get('s1'),
          throwsA(
            isA<RouterException>()
                .having((e) => e.status, 'status', 500)
                .having((e) => e.type, 'type', 'internal')
                .having((e) => e.code, 'code', 'internal_error')
                .having((e) => e.reason, 'reason', 'something went wrong')
                .having(
                  (e) => e.docUrl,
                  'docUrl',
                  'https://getstream.io/agents/docs/api/errors/#internal_error',
                )
                .having((e) => e.requestId, 'requestId', 'req-7f3a'),
          ),
        );

        // Unknown error type/code (418), 403 non-server-side vs server_side_only.
        router.answerInTurn('GET /v1/agents/sessions/s1', [
          Answer(418, errorJson('teapot', 'brewing', 'short and stout')),
          Answer(403, errorJson('permission', 'account_suspended', 'the account is suspended')),
          Answer(403, errorJson('permission', 'server_side_only', 'server side only')),
          const Answer(503, '<html>try later</html>', {
            'X-Request-Id': 'req-edge',
            'Retry-After': '5',
          }),
          const Answer(404, {'error': 'no such session'}),
          const Answer(503),
          Answer(502, 'x' * 5000),
        ]);

        await expectLater(
          agents.sessions.get('s1'),
          throwsA(
            isA<RouterException>()
                .having((e) => e.type, 'type', 'teapot')
                .having((e) => e.code, 'code', 'brewing')
                .having((e) => e.reason, 'reason', 'short and stout'),
          ),
        );
        await expectLater(
          agents.sessions.get('s1'),
          throwsA(
            isA<RouterException>()
                .having((e) => e.status, 'status', 403)
                .having((e) => e.isServerSideOnly, 'isServerSideOnly', false),
          ),
        );
        await expectLater(
          agents.sessions.get('s1'),
          throwsA(
            isA<RouterException>()
                .having((e) => e.isServerSideOnly, 'isServerSideOnly', true)
                .having((e) => e.type, 'type', 'permission')
                .having((e) => e.code, 'code', 'server_side_only'),
          ),
        );
        await expectLater(
          agents.sessions.get('s1'),
          throwsA(
            isA<RouterException>()
                .having((e) => e.status, 'status', 503)
                .having((e) => e.reason, 'reason', '<html>try later</html>')
                .having((e) => e.type, 'type', isNull)
                .having((e) => e.code, 'code', isNull)
                .having((e) => e.docUrl, 'docUrl', isNull)
                .having((e) => e.requestId, 'requestId', 'req-edge')
                .having((e) => e.retryAfterSeconds, 'retryAfterSeconds', 5),
          ),
        );
        await expectLater(
          agents.sessions.get('s1'),
          throwsA(
            isA<RouterException>()
                .having((e) => e.reason, 'reason', '{"error":"no such session"}')
                .having((e) => e.type, 'type', isNull)
                .having((e) => e.code, 'code', isNull)
                .having((e) => e.requestId, 'requestId', isNull)
                .having((e) => e.retryAfterSeconds, 'retryAfterSeconds', isNull),
          ),
        );
        await expectLater(
          agents.sessions.get('s1'),
          throwsA(isA<RouterException>().having((e) => e.reason, 'reason', 'Service Unavailable')),
        );
        await expectLater(
          agents.sessions.get('s1'),
          throwsA(isA<RouterException>().having((e) => e.reason.length, 'length', 1001)),
        );

        // Unreachable port & TLS handshake failure -> TransportException; invalid header -> FormatException.
        final nowhere = await ServerSocket.bind(InternetAddress.loopbackIPv4, 0);
        final port = nowhere.port;
        await nowhere.close();
        final unreachable = StreamAgents(
          url: Uri.parse('http://127.0.0.1:$port'),
          customerId: 'acme',
        );
        await expectLater(unreachable.sessions.get('s1'), throwsA(isA<TransportException>()));
        unreachable.close();

        final tls = StreamAgents(
          url: router.url.replace(scheme: 'https'),
          customerId: 'acme',
        );
        await expectLater(tls.sessions.get('s1'), throwsA(isA<TransportException>()));
        tls.close();

        final badHeader = StreamAgents(url: router.url, apiKey: 'key')
          ..setUser(const StreamUser(id: 'ada'), token: () async => 'tok\n');
        await expectLater(badHeader.sessions.get('s1'), throwsFormatException);
        badHeader.close();
      },
    );
  });

  group('Sessions', () {
    test(
      'serializes create options, memory, incognito, returnUrl, configId, and tool declarations',
      () async {
        router.answer('POST /v1/agents/sessions', Answer(201, sessionJson()));

        // Full text session options and parsed metadata.
        final session = await agents.sessions.create(
          const SessionOptions(
            id: 'order-1042',
            agent: 'docs',
            title: 'Billing',
            projectId: 'Health',
            returnUrl: 'com.example.app:/connected',
            ui: false,
          ),
        );
        expect(router.last('POST /v1/agents/sessions').json, {
          'id': 'order-1042',
          'agent': 'docs',
          'title': 'Billing',
          'project_id': 'Health',
          'return_url': 'com.example.app:/connected',
          'ui': false,
        });
        expect(session.id, 's1');
        expect(session.session.isText, isTrue);
        expect(session.session.mode, SessionMode.text);
        expect(session.session.modality, SessionModality.text);
        expect(session.session.createdAt, DateTime.utc(2026, 9, 24, 15, 54, 56, 38, 55));
        await session.close();

        // Empty returnUrl sends nothing; memory sends enabled: true without a user_id.
        await (await agents.sessions.create(const SessionOptions(returnUrl: ''))).close();
        expect(router.last('POST /v1/agents/sessions').json, <String, Object?>{});

        await (await agents.sessions.create(const SessionOptions(memory: SessionMemory()))).close();
        expect(router.last('POST /v1/agents/sessions').json, {
          'memory': {'enabled': true},
        });

        // Signed-in user memory, timezone, empty timezone omitted, and incognito.
        agents.setUser(const StreamUser(id: 'ada'), token: () async => 'token');
        await (await agents.sessions.create(
          const SessionOptions(
            memory: SessionMemory(filter: {'topic': 'billing'}, appId: 'web'),
            timezone: 'Europe/Amsterdam',
          ),
        )).close();
        expect(router.last('POST /v1/agents/sessions').json, {
          'memory': {
            'app_id': 'web',
            'enabled': true,
            'filter': {'topic': 'billing'},
          },
          'timezone': 'Europe/Amsterdam',
        });

        await (await agents
                .agent('docs')
                .sessions
                .create(const SessionOptions(memory: SessionMemory(), incognito: true)))
            .close();
        expect(router.last('POST /v1/agents/sessions').json, {
          'agent': 'docs',
          'incognito': true,
          'memory': {'enabled': true},
        });

        await (await agents.sessions.create(const SessionOptions(timezone: ''))).close();
        expect(router.last('POST /v1/agents/sessions').json, <String, Object?>{});

        // Tool and typed tool wire declarations. A timeout left unset is not sent, one under a
        // millisecond goes as 1, since 0 is the router's default, and a session's longer than
        // the router's 32-bit column goes as the longest it holds, as Kotlin and Swift send.
        await (await agents.sessions.create(
          SessionOptions(
            toolTimeout: const Duration(microseconds: 1),
            tools: [
              AgentTool(
                name: 'lookup_order',
                description: 'Look up an order.',
                parameters: AgentTool.strings({'order_id': 'the number'}, required: ['order_id']),
                displayTitle: 'Looking up your order',
                executor: ToolExecutor.client,
                run: (_) async => '',
              ),
            ],
          ),
        )).close();
        expect((router.last('POST /v1/agents/sessions').json as Map)['tool_timeout_ms'], 1);
        expect((router.last('POST /v1/agents/sessions').json as Map)['tools'], [
          {
            'name': 'lookup_order',
            'description': 'Look up an order.',
            'display_title': 'Looking up your order',
            'executor': 'client',
            'parameters': {
              'type': 'object',
              'properties': {
                'order_id': {'type': 'string', 'description': 'the number'},
              },
              'required': ['order_id'],
            },
          },
        ]);

        await (await agents.sessions.create(
          SessionOptions(
            toolTimeout: const Duration(days: 30),
            tools: [
              AgentTool.typed<String>(
                name: 'weather_lookup',
                description: 'Look up the weather.',
                parameters: AgentTool.strings({'location': 'a city'}, required: ['location']),
                fromJson: (json) => json['location']! as String,
                displayTitle: 'Checking the weather',
                executor: ToolExecutor.client,
                approval: const ToolApproval(title: 'Share your city?'),
                timeout: const Duration(microseconds: 1),
                run: (location) async => location,
              ),
              AgentTool.typedWithPictures<String>(
                name: 'photograph_room',
                description: 'Take a photo of the room.',
                fromJson: (json) => '',
                timeout: const Duration(minutes: 5),
                run: (_) async => const ToolOutput(text: 'the room'),
              ),
            ],
          ),
        )).close();
        expect(
          (router.last('POST /v1/agents/sessions').json as Map)['tool_timeout_ms'],
          0x7FFFFFFF,
        );
        final [tool as Map, pictures as Map] =
            (router.last('POST /v1/agents/sessions').json as Map)['tools'] as List;
        expect(tool['name'], 'weather_lookup');
        expect(tool['display_title'], 'Checking the weather');
        expect(tool['executor'], 'client');
        expect(tool['approval'], {'title': 'Share your city?'});
        expect(tool['timeout_ms'], 1);
        expect(pictures['timeout_ms'], 300000);
        expect(tool['parameters'], {
          'type': 'object',
          'properties': {
            'location': {'type': 'string', 'description': 'a city'},
          },
          'required': ['location'],
        });

        // Explicit configId suppresses the scoped agent name.
        await (await agents.agent('docs').sessions.create(const SessionOptions(configId: 'c2')))
            .close();
        expect(router.last('POST /v1/agents/sessions').json, {'config_id': 'c2'});
      },
    );

    test('handles watched tools, unwatched HTTP-only sessions, and voice start/stop', () async {
      // Watched session opens socket and executes declared client tools.
      router.answer('POST /v1/agents/sessions', Answer(201, sessionJson()));
      final watched = await agents
          .agent('support')
          .sessions
          .create(
            SessionOptions(
              tools: [
                AgentTool(
                  name: 'lookup_order',
                  description: 'Look up an order.',
                  run: (arguments) async => 'Order ${arguments['order_id']}: 2 wool throws.',
                ),
              ],
            ),
          );
      expect(watched.isConnected.value, isTrue);
      expect(router.upgrades.single.path, '/v1/agents/sessions/s1/events');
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
      expect(
        (((router.last('POST /v1/agents/sessions').json as Map<String, Object?>)['tools']
                    as List<Object?>)
                .single
            as Map<String, Object?>)['name'],
        'lookup_order',
      );
      await watched.close();

      // Unwatched session opens no socket, declares no tools, and guards socket operations.
      router.upgrades.clear();
      router.answer('POST /v1/agents/sessions/s1/responses', Answer(202, responseJson('r1')));
      final unwatched = await agents
          .agent('support')
          .sessions
          .create(
            SessionOptions(
              watch: false,
              tools: [AgentTool(name: 'now', description: 'The time.', run: (_) async => '')],
            ),
          );
      final response = await unwatched.responses.create('What are your hours?');
      expect(response.id, 'r1');
      expect(router.upgrades, isEmpty);
      expect(unwatched.isConnected.value, isFalse);
      expect(router.last('POST /v1/agents/sessions').json, {'agent': 'support'});
      final unwatchedErr = throwsA(
        isA<StateError>().having(
          (e) => e.message,
          'message',
          allOf(contains('watch: false'), contains('responses.create()')),
        ),
      );
      expect(unwatched.interrupt, unwatchedErr);
      expect(unwatched.events, unwatchedErr);
      expect(unwatched.start, unwatchedErr);
      await expectLater(
        unwatched.addTools([
          AgentTool(name: 'now', description: 'The time.', run: (_) async => ''),
        ]),
        unwatchedErr,
      );
      expect(router.upgrades, isEmpty);

      // Voice creation and startVoice/stopVoice transitions.
      router
        ..answer(
          'POST /v1/agents/sessions',
          Answer(201, {...sessionJson(), 'call_id': 's1', 'text': false}),
        )
        ..answer(
          'POST /v1/agents/sessions/s1/voice',
          Answer(200, {...sessionJson(), 'call_id': 's1', 'text': false}),
        )
        ..answer('DELETE /v1/agents/sessions/s1/voice', Answer(200, sessionJson()));

      final voice = await agents.sessions.create(
        const SessionOptions(configId: 'c1', startVoice: true),
      );
      expect(router.last('POST /v1/agents/sessions').json, {
        'config_id': 'c1',
        'start_voice': true,
      });
      expect(voice.session.callId, 's1');
      expect(voice.session.callType, 'agent');
      expect(voice.session.isText, isFalse);
      expect(voice.isConnected.value, isTrue);
      await voice.close();

      router.arrived.clear();
      final started = await agents.sessions.startVoice('s1');
      final stopped = await agents.sessions.stopVoice('s1');
      expect(router.arrived.map((request) => '${request.method} ${request.path}'), [
        'POST /v1/agents/sessions/s1/voice',
        'DELETE /v1/agents/sessions/s1/voice',
      ]);
      expect(started.callId, 's1');
      expect(stopped.callId, isEmpty);
      expect(stopped.isText, isTrue);
    });

    test(
      'supports pin, unpin, update, close, delete, path encoding, fork, and unknown enums',
      () async {
        // Pin, unpin, and update.
        router.answerInTurn('PATCH /v1/agents/sessions/s1', [
          Answer(200, {...sessionJson(), 'pinned_at': '2026-11-11T10:00:00.5Z'}),
          Answer(200, sessionJson()),
          Answer(200, {...sessionJson(), 'title': 'Billing', 'pinned_at': '2026-11-11T10:00:01Z'}),
          Answer(200, {...sessionJson(state: 'ended'), 'title': 'Billing'}),
        ]);

        final pinned = await agents.sessions.pin('s1');
        expect(router.last('PATCH /v1/agents/sessions/s1').json, {'pinned': true});
        expect(pinned.pinnedAt, DateTime.utc(2026, 11, 11, 10, 0, 0, 500));

        final unpinned = await agents.sessions.unpin('s1');
        expect(router.last('PATCH /v1/agents/sessions/s1').json, {'pinned': false});
        expect(unpinned.pinnedAt, isNull);

        final both = await agents.sessions.update('s1', title: 'Billing', pinned: true);
        expect(router.last('PATCH /v1/agents/sessions/s1').json, {
          'title': 'Billing',
          'pinned': true,
        });
        expect(both.pinnedAt, DateTime.utc(2026, 11, 11, 10, 0, 1));

        final renamed = await agents.sessions.update('s1', title: 'Billing', custom: {});
        expect(router.last('PATCH /v1/agents/sessions/s1').json, {
          'title': 'Billing',
          'custom': <String, Object?>{},
        });
        expect(renamed.title, 'Billing');
        expect(renamed.state, SessionState.ended);

        // Stop, delete, and path encoding.
        router.arrived.clear();
        router
          ..answer('POST /v1/agents/sessions/s1/stop', const Answer(204))
          ..answer('DELETE /v1/agents/sessions/s1', const Answer(204))
          ..answer('DELETE /v1/agents/sessions/a%2Fb', const Answer(204));
        await agents.sessions.close('s1');
        await agents.sessions.delete('s1');
        await agents.sessions.delete('a/b');
        expect(router.arrived.map((request) => '${request.method} ${request.path}'), [
          'POST /v1/agents/sessions/s1/stop',
          'DELETE /v1/agents/sessions/s1',
          'DELETE /v1/agents/sessions/a%2Fb',
        ]);

        // Fork with responseId vs withoutHistory.
        router.arrived.clear();
        router.answer('POST /v1/agents/sessions/s1/fork', Answer(201, sessionJson(id: 's2')));
        final fork = await agents.sessions.fork('s1', const ForkOptions(responseId: 'r1'));
        await agents.sessions.fork('s1', const ForkOptions(withoutHistory: true, title: 'Again'));
        expect(fork.id, 's2');
        expect(router.arrived[0].json, {'response_id': 'r1'});
        expect(router.arrived[1].json, {'title': 'Again', 'messages': false});

        // Unknown state and modality values are preserved verbatim.
        router.answerInTurn('GET /v1/agents/sessions/s1', [
          Answer(200, sessionJson(state: 'hibernating')),
          Answer(200, {...sessionJson(), 'modality': 'hologram'}),
        ]);
        expect((await agents.sessions.get('s1')).state, const SessionState('hibernating'));
        expect((await agents.sessions.get('s1')).modality, const SessionModality('hologram'));
      },
    );

    test(
      'attach defers socket with start false and throws without stopping when refused by default',
      () async {
        router.answer('GET /v1/agents/sessions/s1', Answer(200, sessionJson()));

        final deferred = await agents.sessions.attach('s1', start: false);
        expect(deferred.id, 's1');
        expect(deferred.isConnected.value, isFalse);
        expect(router.upgrades, isEmpty);

        await deferred.start();
        expect(deferred.isConnected.value, isTrue);
        expect(router.upgrades.single.path, '/v1/agents/sessions/s1/events');
        await deferred.close();

        router.upgrades.clear();
        router.refuseSockets = true;
        await expectLater(agents.sessions.attach('s1'), throwsA(isA<AgentsException>()));
        expect(router.upgrades.single.path, '/v1/agents/sessions/s1/events');
        expect(
          router.arrived.map((request) => request.path),
          isNot(contains('/v1/agents/sessions/s1/stop')),
        );
      },
    );

    group('querying sessions', () {
      const route = 'POST /v1/agents/sessions/query';

      setUp(() => router.answer(route, Answer(200, pageJson([]))));

      Object? sent() => router.last(route).json;

      test('encodes every SessionFilter, agent scope merge, and SessionSort payload', () async {
        // Scoped agent create + empty query.
        router.answer('POST /v1/agents/sessions', Answer(201, sessionJson()));
        final docs = agents.agent('docs');
        await (await docs.sessions.create()).close();
        await docs.sessions.query();
        expect(router.last('POST /v1/agents/sessions').json, {'agent': 'docs'});
        expect(sent(), {
          'filter': {'agent': 'docs'},
        });

        // Table-driven filter & scope cases.
        final filterCases = <(String, Future<void> Function(), Map<String, Object?>)>[
          (
            'projectId with agent scope',
            () => docs.sessions.query(filter: const SessionFilter.projectId('a')),
            {
              'filter': {
                'project_id': {r'$eq': 'a'},
                'agent': 'docs',
              },
            },
          ),
          (
            'or with agent scope, sort, and limit',
            () => docs.sessions.query(
              filter: const SessionFilter.or([
                SessionFilter.projectId('a'),
                SessionFilter.projectId('b'),
              ]),
              sort: const [SessionSort.pinned, SessionSort.lastMessageAt()],
              limit: 20,
            ),
            {
              'filter': {
                r'$or': [
                  {
                    'project_id': {r'$eq': 'a'},
                  },
                  {
                    'project_id': {r'$eq': 'b'},
                  },
                ],
                'agent': 'docs',
              },
              'sort': [
                {'direction': -1, 'field': 'pinned'},
                {'direction': -1, 'field': 'last_message_at'},
              ],
              'limit': 20,
            },
          ),
          (
            'nested and/or/in/agent',
            () => agents.sessions.query(
              filter: const SessionFilter.and([
                SessionFilter.projectIdIn(['a', 'b']),
                SessionFilter.or([
                  SessionFilter.projectId('a'),
                  SessionFilter.and([SessionFilter.projectId('b'), SessionFilter.agent('docs')]),
                ]),
              ]),
            ),
            {
              'filter': {
                r'$and': [
                  {
                    'project_id': {
                      r'$in': ['a', 'b'],
                    },
                  },
                  {
                    r'$or': [
                      {
                        'project_id': {r'$eq': 'a'},
                      },
                      {
                        r'$and': [
                          {
                            'project_id': {r'$eq': 'b'},
                          },
                          {'agent': 'docs'},
                        ],
                      },
                    ],
                  },
                ],
              },
            },
          ),
          (
            'projectIdIn',
            () => agents.sessions.query(filter: const SessionFilter.projectIdIn(['a', 'b', 'c'])),
            {
              'filter': {
                'project_id': {
                  r'$in': ['a', 'b', 'c'],
                },
              },
            },
          ),
          (
            'unscoped agent filter',
            () => agents.sessions.query(filter: const SessionFilter.agent('billing')),
            {
              'filter': {'agent': 'billing'},
            },
          ),
          (
            'agent scope overrides conflicting filter agent',
            () => docs.sessions.query(filter: const SessionFilter.agent('billing')),
            {
              'filter': {'agent': 'docs'},
            },
          ),
        ];

        for (final (label, run, expected) in filterCases) {
          await run();
          expect(sent(), expected, reason: label);
        }

        // All sort combinations.
        final sorts = <List<SessionSort>, List<Map<String, Object?>>>{
          const [SessionSort.lastMessageAt()]: [
            {'direction': -1, 'field': 'last_message_at'},
          ],
          const [SessionSort.lastMessageAt(ascending: true)]: [
            {'direction': 1, 'field': 'last_message_at'},
          ],
          const [SessionSort.pinned]: [
            {'direction': -1, 'field': 'pinned'},
          ],
          const [SessionSort.pinned, SessionSort.lastMessageAt(ascending: true)]: [
            {'direction': -1, 'field': 'pinned'},
            {'direction': 1, 'field': 'last_message_at'},
          ],
        };
        for (final MapEntry(key: sort, value: wire) in sorts.entries) {
          await agents.sessions.query(sort: sort);
          expect(sent(), {'sort': wire});
        }
      });

      test('pages through cursors and parses pinnedAt on returned sessions', () async {
        router.answerInTurn(route, [
          Answer(200, pageJson([sessionJson()], nextCursor: 'c2')),
          Answer(200, pageJson([sessionJson(id: 's2')])),
          Answer(
            200,
            pageJson([
              {...sessionJson(), 'pinned_at': '2026-11-11T10:00:00Z'},
              sessionJson(id: 's2'),
            ]),
          ),
        ]);
        const sort = [SessionSort.pinned];

        final first = await agents.sessions.query(sort: sort, limit: 1);
        final second = await agents.sessions.query(sort: sort, limit: 1, cursor: first.nextCursor);

        expect(first.items.single.id, 's1');
        expect(first.hasMore, isTrue);
        expect(first.nextCursor, 'c2');
        expect(sent(), {
          'sort': [
            {'direction': -1, 'field': 'pinned'},
          ],
          'limit': 1,
          'cursor': 'c2',
        });
        expect(second.items.single.id, 's2');
        expect(second.hasMore, isFalse);
        expect(second.nextCursor, isNull);

        final pinnedPage = await agents.sessions.query(sort: sort);
        expect(pinnedPage.items.first.pinnedAt, DateTime.utc(2026, 11, 11, 10));
        expect(pinnedPage.items.last.pinnedAt, isNull);
      });

      test(
        'search handles empty query, scoped text+project filter, and text beside \$or',
        () async {
          final empty = await agents.sessions.search('');
          expect(sent(), <String, Object?>{});
          expect(empty.items, isEmpty);
          expect(empty.nextCursor, isNull);

          router.answer(route, Answer(200, pageJson([sessionJson(id: 's2')])));
          final found = await agents
              .agent('docs')
              .sessions
              .search(
                "o'brien billing",
                filter: const SessionFilter.projectId('a'),
                limit: 5,
                cursor: 'c1',
              );
          expect(found.items.single.id, 's2');
          expect(sent(), {
            'filter': {
              'project_id': {r'$eq': 'a'},
              'agent': 'docs',
              'text': {r'$q': "o'brien billing"},
            },
            'limit': 5,
            'cursor': 'c1',
          });

          await agents.sessions.search(
            'refund',
            filter: const SessionFilter.or([
              SessionFilter.projectId('a'),
              SessionFilter.projectId('b'),
            ]),
          );
          expect(sent(), {
            'filter': {
              r'$or': [
                {
                  'project_id': {r'$eq': 'a'},
                },
                {
                  'project_id': {r'$eq': 'b'},
                },
              ],
              'text': {r'$q': 'refund'},
            },
          });
        },
      );
    });
  });

  group('Responses', () {
    test(
      'creates responses with generated request_id, images, reasoning options, and uiAction',
      () async {
        router.answer(
          'POST /v1/agents/sessions/s1/responses',
          Answer(202, responseJson('r1', status: 'running')),
        );
        final responses = agents.sessions.responses('s1');
        final requestId = matches(RegExp(r'^[0-9a-f]{32}$'));

        final withImage = await responses.create(
          'What is my name?',
          images: [const AgentImage('https://x/cat.png', detail: ImageDetail.low)],
        );
        expect(withImage.id, 'r1');
        expect(withImage.status, AgentResponseStatus.running);
        expect(router.last('POST /v1/agents/sessions/s1/responses').json, {
          'request_id': requestId,
          'text': 'What is my name?',
          'images': [
            {'url': 'https://x/cat.png', 'detail': 'low'},
          ],
        });

        await responses.create('Hello');
        expect(router.last('POST /v1/agents/sessions/s1/responses').json, {
          'request_id': requestId,
          'text': 'Hello',
        });

        await responses.create('Think hard', maxOutputTokens: 512, reasoningEffort: 'high');
        expect(router.last('POST /v1/agents/sessions/s1/responses').json, {
          'max_output_tokens': 512,
          'reasoning_effort': 'high',
          'request_id': requestId,
          'text': 'Think hard',
        });

        await responses.create(
          'Update the plan',
          uiAction: {
            'v': 1,
            'message_id': 'reply-1',
            'format': 'a2ui',
            'name': 'update_plan',
            'payload': {
              'pace': 'relaxed',
              'nights': 2,
              'interests': ['food', 'museums'],
              'flexible': true,
            },
          },
        );
        expect(router.last('POST /v1/agents/sessions/s1/responses').json, {
          'request_id': requestId,
          'text': 'Update the plan',
          'ui_action': {
            'v': 1,
            'message_id': 'reply-1',
            'format': 'a2ui',
            'name': 'update_plan',
            'payload': {
              'pace': 'relaxed',
              'nights': 2,
              'interests': ['food', 'museums'],
              'flexible': true,
            },
          },
        });

        await responses.create('Plain', uiAction: {});
        expect(router.last('POST /v1/agents/sessions/s1/responses').json, {
          'request_id': requestId,
          'text': 'Plain',
        }, reason: 'an empty action is not sent');
      },
    );

    test(
      'lists turns, unwinds paginated items, and preserves unknown statuses and item kinds',
      () async {
        router.answerInTurn('GET /v1/agents/sessions/s1/responses', [
          Answer(
            200,
            pageJson([
              responseJson('r1'),
              {
                ...responseJson('r2', status: 'failed'),
                'error': 'something went wrong',
                'error_code': 'model_failed',
              },
            ], nextCursor: 'n'),
          ),
          Answer(200, pageJson([responseJson('r1', status: 'paused')])),
        ]);

        final turns = await agents.sessions.responses('s1').list(limit: 5, cursor: 'c');
        expect(turns.items.map((turn) => turn.id), ['r1', 'r2']);
        expect(turns.items.first.errorCode, isEmpty);
        expect(turns.items.last.status, AgentResponseStatus.failed);
        expect(turns.items.last.error, 'something went wrong');
        expect(turns.items.last.errorCode, 'model_failed');
        expect(turns.items.first.finishedAt, DateTime.utc(2026, 9, 24, 15, 54, 57, 500));
        expect(turns.nextCursor, 'n');
        expect(router.last('GET /v1/agents/sessions/s1/responses').query, {
          'limit': '5',
          'cursor': 'c',
        });

        final unknownTurn = await agents.sessions.responses('s1').list();
        expect(unknownTurn.items.single.status, const AgentResponseStatus('paused'));

        // Unwind multi-page items and preserve unknown item kinds.
        Map<String, Object?> item(int ordinal) => {
          'response_id': 'r1',
          'ordinal': ordinal,
          'kind': ordinal == 0 ? 'said' : 'tool_call',
          'tool_name': 'lookup_order',
          'at': '2026-09-24T15:54:56Z',
        };
        router.arrived.clear();
        router.answerInTurn('GET /v1/agents/sessions/s1/responses/items', [
          Answer(200, pageJson([item(0), item(1)], nextCursor: 'c2')),
          Answer(200, pageJson([item(2)])),
          Answer(
            200,
            pageJson([
              {'response_id': 'r1', 'ordinal': 0, 'kind': 'image', 'at': '2026-09-24T15:54:56Z'},
            ]),
          ),
        ]);

        final unwound = await agents.sessions
            .responses('s1')
            .unwind(responseId: 'r1', pageSize: 2)
            .toList();
        expect(unwound.map((i) => i.kind), [
          ResponseItemKind.said,
          ResponseItemKind.toolCall,
          ResponseItemKind.toolCall,
        ]);
        expect(router.arrived.map((request) => request.query), [
          {'response_id': 'r1', 'limit': '2'},
          {'response_id': 'r1', 'limit': '2', 'cursor': 'c2'},
        ]);

        final unknownKind = await agents.sessions.responses('s1').unwind(responseId: 'r1').toList();
        expect(unknownKind.single.kind, const ResponseItemKind('image'));
      },
    );

    test(
      'validates empty response ids and handles rewind success and persistent-chat rejection',
      () async {
        final responses = agents.sessions.responses('s1');
        final noIdError = throwsA(
          isA<ConfigurationException>().having(
            (error) => error.message,
            'message',
            startsWith('the turn has no id'),
          ),
        );

        await expectLater(responses.items(responseId: ''), noIdError);
        await expectLater(responses.unwind(responseId: '').toList(), noIdError);
        expect(() => responses.rewind(''), throwsA(isA<ConfigurationException>()));
        expect(router.arrived, isEmpty);

        router.answerInTurn('POST /v1/agents/sessions/s1/rewind', [
          const Answer(204),
          Answer(
            400,
            errorJson(
              'invalid_request',
              'invalid_request',
              'a persistent conversation cannot be rewound; fork it at the response',
            ),
          ),
        ]);

        await responses.rewind('r1');
        expect(router.last('POST /v1/agents/sessions/s1/rewind').json, {'response_id': 'r1'});

        await expectLater(
          responses.rewind('r1'),
          throwsA(isA<RouterException>().having((e) => e.reason, 'reason', contains('fork'))),
        );
      },
    );

    test('encodes SessionFilter.text and SessionSort.relevance', () async {
      router.answer(
        'POST /v1/agents/sessions/query',
        const Answer(200, {'items': <Object>[], 'has_more': false}),
      );

      await agents.sessions.query(
        filter: const SessionFilter.text('refund'),
        sort: const [SessionSort.relevance],
      );

      expect(router.last('POST /v1/agents/sessions/query').json, {
        'filter': {
          'text': {r'$q': 'refund'},
        },
        'sort': [
          {'field': 'relevance', 'direction': -1},
        ],
      });
    });

    test('supports regenerate, edit, siblings, branch, and activate', () async {
      router
        ..answer(
          'POST /v1/agents/sessions/s1/responses',
          const Answer(201, {
            'id': 'r2',
            'session_id': 's1',
            'status': 'running',
            'created_at': '2026-04-01T12:00:00Z',
            'branch': {'of': 'reply', 'index': 2, 'count': 2},
            'rewound_to': {'message_id': 'm-q1', 'inclusive': false},
          }),
        )
        ..answer(
          'GET /v1/agents/sessions/s1/responses/r2/siblings',
          const Answer(200, {
            'items': [
              {
                'id': 'r1',
                'index': 1,
                'active': false,
                'said': 'Hi',
                'created_at': '2026-04-01T11:59:00Z',
              },
              {
                'id': 'r2',
                'index': 2,
                'active': true,
                'said': 'Hi',
                'created_at': '2026-04-01T12:00:00Z',
              },
            ],
            'has_more': true,
            'next_cursor': 'c2',
          }),
        )
        ..answer(
          'GET /v1/agents/sessions/s1/responses/r1/branch',
          const Answer(200, {
            'active': false,
            'has_more': false,
            'items': [
              {
                'id': 'm1',
                'user_id': 'agent-1',
                'role': 'assistant',
                'text': 'First answer',
                'attachments': <Object>[],
                'custom': {
                  'support_branch': {'index': 1, 'count': 2},
                },
                'created_at': '2026-04-01T11:59:05Z',
              },
            ],
          }),
        )
        ..answer(
          'POST /v1/agents/sessions/s1/responses/r1/activate',
          const Answer(200, {
            'leaf_response_id': 'r1',
            'resent': 2,
            'already_active': false,
            'rewound_to': {'message_id': 'm-q1', 'inclusive': true},
          }),
        );

      final responses = agents.sessions.responses('s1');
      final regenerated = await responses.regenerate(
        'r1',
        maxOutputTokens: 256,
        reasoningEffort: 'high',
      );
      expect(regenerated.id, 'r2');
      expect(
        regenerated.branch,
        const ResponseBranch(of: ResponseBranchOf.reply, index: 2, count: 2),
      );
      expect(regenerated.rewoundTo, const RewoundTo(messageId: 'm-q1', inclusive: false));

      final regenBody =
          router.last('POST /v1/agents/sessions/s1/responses').json! as Map<String, Object?>;
      expect(regenBody['text'], '');
      expect(regenBody['replaces'], 'r1');
      expect(regenBody['reasoning_effort'], 'high');
      expect(regenBody['request_id'], isNotEmpty);

      final edited = await responses.edit('r1', 'Better question', reasoningEffort: 'medium');
      expect(edited.id, 'r2');
      final editBody =
          router.last('POST /v1/agents/sessions/s1/responses').json! as Map<String, Object?>;
      expect(editBody['text'], 'Better question');
      expect(editBody['replaces'], 'r1');
      expect(editBody['reasoning_effort'], 'medium');

      final siblings = await responses.siblings(
        'r2',
        of: ResponseBranchOf.question,
        limit: 10,
        cursor: 'c1',
      );
      expect(siblings.items.length, 2);
      expect(siblings.items.first.id, 'r1');
      expect(siblings.items.last.active, isTrue);
      expect(siblings.nextCursor, 'c2');
      expect(router.last('GET /v1/agents/sessions/s1/responses/r2/siblings').uri.queryParameters, {
        'of': 'question',
        'limit': '10',
        'cursor': 'c1',
      });

      final branch = await responses.branch('r1', limit: 20);
      expect(branch.active, isFalse);
      expect(branch.items.single.text, 'First answer');
      expect(branch.items.single.role, 'assistant');
      expect(router.last('GET /v1/agents/sessions/s1/responses/r1/branch').uri.queryParameters, {
        'limit': '20',
      });

      final activated = await responses.activate('r1');
      expect(activated.leafResponseId, 'r1');
      expect(activated.resent, 2);
      expect(activated.alreadyActive, isFalse);
      expect(activated.rewoundTo, const RewoundTo(messageId: 'm-q1', inclusive: true));

      await expectLater(() => responses.regenerate(''), throwsA(isA<ConfigurationException>()));
      await expectLater(() => responses.edit('', 'hi'), throwsA(isA<ConfigurationException>()));
      await expectLater(() => responses.edit('r1', ''), throwsA(isA<ConfigurationException>()));
      await expectLater(() => responses.siblings(''), throwsA(isA<ConfigurationException>()));
      await expectLater(() => responses.branch(''), throwsA(isA<ConfigurationException>()));
      await expectLater(() => responses.activate(''), throwsA(isA<ConfigurationException>()));
    });
  });

  group('StreamAgents.guestUser', () {
    Map<String, Object?> guest(String id, {String token = 't1', DateTime? expires}) => {
      'id': id,
      'token': token,
      'name': 'Guest',
      'expires_at': (expires ?? DateTime.now().add(const Duration(days: 1)))
          .toUtc()
          .toIso8601String(),
    };

    test(
      'mints, persists, reuses, validates stored guests, and selects auth headers by caller state',
      () async {
        // Mints, remembers, and stores refresh_secret (and sends unsigned anonymous token).
        router.answer(
          'POST /v1/agents/guests',
          Answer(201, {...guest('guest-1'), 'refresh_secret': 's1'}),
        );
        final store = MemoryGuestStore();
        final first = await agents.guestUser(
          options: const GuestOptions(name: 'Guest'),
          store: store,
        );
        final again = await agents.guestUser(store: store);
        expect(first.id, 'guest-1');
        expect(again, first);
        expect(router.arrived, hasLength(1));
        expect(router.arrived.single.json, {'name': 'Guest'});
        final guestAuth = router.last('POST /v1/agents/guests').header('Authorization')!;
        final [gHeader, gPayload, gSignature] = guestAuth.substring('Bearer '.length).split('.');
        Object? decodePart(String part) =>
            jsonDecode(utf8.decode(base64Url.decode(base64Url.normalize(part))));
        expect(decodePart(gHeader), {'typ': 'JWT'});
        expect(decodePart(gPayload), {'kind': 'anonymous', 'app_id': 'acme'});
        expect(gSignature, isEmpty);
        expect((jsonDecode((await store.read())!) as Map)['refresh_secret'], 's1');

        // Reuses a guest whose token has seconds left without network call.
        router.arrived.clear();
        final soonStore = MemoryGuestStore();
        final soon = DateTime.now().add(const Duration(seconds: 30)).toUtc().toIso8601String();
        await soonStore.write(
          '{"id":"guest-1","token":"t1","refresh_secret":"s1","expires_at":"$soon"}',
        );
        expect((await agents.guestUser(store: soonStore)).token, 't1');
        expect(router.arrived, isEmpty);

        // Expired guest without secret mints fresh without sending id; fresh:true ignores stored;
        // corrupted JSON and empty-id records mint a new guest.
        router.answer('POST /v1/agents/guests', Answer(201, guest('guest-2')));
        final noSecretStore = MemoryGuestStore();
        final past = DateTime.now().subtract(const Duration(hours: 1)).toUtc().toIso8601String();
        await noSecretStore.write('{"id":"guest-1","token":"t1","expires_at":"$past"}');
        expect(
          (await agents.guestUser(
            options: const GuestOptions(name: 'Guest'),
            store: noSecretStore,
          )).id,
          'guest-2',
        );
        expect(router.arrived.single.json, {'name': 'Guest'});

        router.arrived.clear();
        final freshStore = MemoryGuestStore();
        await freshStore.write('{"id":"guest-1","token":"t1"}');
        expect(
          (await agents.guestUser(options: const GuestOptions(fresh: true), store: freshStore)).id,
          'guest-2',
        );
        expect(router.arrived.single.json, <String, Object?>{});

        router.answer('POST /v1/agents/guests', Answer(201, guest('guest-3')));
        final brokenStore = MemoryGuestStore();
        await brokenStore.write('{truncated');
        expect((await agents.guestUser(store: brokenStore)).id, 'guest-3');

        final emptyIdStore = MemoryGuestStore();
        final later = DateTime.utc(2999).toIso8601String();
        await emptyIdStore.write('{"id":"","token":"t0","expires_at":"$later"}');
        expect((await agents.guestUser(store: emptyIdStore)).id, 'guest-3');

        // Minted and remembered custom maps are unmodifiable.
        router.answer(
          'POST /v1/agents/guests',
          Answer(201, {
            ...guest('guest-1'),
            'custom': {'plan': 'free'},
          }),
        );
        final minted = await agents.guestUser();
        expect(() => minted.custom['plan'] = 'pro', throwsUnsupportedError);

        final customStore = MemoryGuestStore();
        await customStore.write(
          '{"id":"guest-1","token":"t1","custom":{"plan":"free"},"expires_at":"$later"}',
        );
        final remembered = await agents.guestUser(store: customStore);
        expect(() => remembered.custom['plan'] = 'pro', throwsUnsupportedError);

        // setGuest uses guest id on subsequent requests.
        router.answer('POST /v1/agents/sessions/query', Answer(200, pageJson([])));
        agents.setGuest(minted);
        await agents.sessions.query();
        expect(
          router.last('POST /v1/agents/sessions/query').header('Authorization'),
          'Bearer ${Backend.unsignedToken(appId: 'acme', userId: 'guest-1')}',
        );

        // Keyed client auth headers: anonymous, guest-from-no-store, signed-in user, and post-clearUser.
        await _withKeyed((r, keyed) async {
          r.answer('POST /v1/agents/guests', Answer(201, guest('guest-1')));
          final anon = await keyed.guestUser();
          expect(anon.id, 'guest-1');
          final anonReq = r.last('POST /v1/agents/guests');
          expect(anonReq.header('Stream-Auth-Type'), isNull);
          expect(anonReq.header('X-Stream-Client'), 'stream-agents-dart-v$sdkVersion');
          expect(anonReq.header('User-Agent'), 'stream-agents-dart/$sdkVersion');
          expect(anonReq.header('Authorization'), isNull);
          expect(anonReq.query['api_key'], 'key');

          r.arrived.clear();
          r.answer('POST /v1/agents/guests', Answer(201, guest('guest-2', token: 't2')));
          keyed.setGuest(const Guest(id: 'guest-1', token: 't1'));
          await keyed.guestUser(options: const GuestOptions(fresh: true));
          expect(r.arrived.single.header('Stream-Auth-Type'), isNull);
          expect(r.arrived.single.header('Authorization'), 'Bearer t1');

          r.arrived.clear();
          keyed.setUser(const StreamUser(id: 'ada'), token: () async => 'token-for-ada');
          await keyed.guestUser();
          expect(r.arrived.single.header('Stream-Auth-Type'), isNull);
          expect(r.arrived.single.header('Authorization'), 'Bearer token-for-ada');

          r.arrived.clear();
          keyed.clearUser();
          await keyed.guestUser();
          expect(r.arrived.single.header('Stream-Auth-Type'), isNull);
          expect(r.arrived.single.header('Authorization'), isNull);
        });
      },
    );

    test(
      'renews expired and 401-refused guests, deduplicates concurrency, and handles spent secrets',
      () async {
        final later = DateTime.utc(2999).toIso8601String();
        final past = DateTime.now().subtract(const Duration(hours: 1)).toUtc().toIso8601String();
        final expired401 = Answer(
          401,
          errorJson('authentication', 'unauthenticated', 'the token has expired'),
        );

        // 1. Expired guest renews using stored refresh_secret.
        router.answer(
          'POST /v1/agents/guests',
          Answer(201, {...guest('guest-1', token: 't2'), 'refresh_secret': 's2'}),
        );
        final expiredStore = MemoryGuestStore();
        await expiredStore.write(
          '{"id":"guest-1","token":"t1","refresh_secret":"s1","expires_at":"$past"}',
        );
        final renewed = await agents.guestUser(store: expiredStore);
        expect(renewed.token, 't2');
        expect(router.arrived.single.json, {'id': 'guest-1', 'refresh_secret': 's1'});
        expect((jsonDecode((await expiredStore.read())!) as Map)['refresh_secret'], 's2');

        // 2. 401 refusal renews anonymously through store and retries request.
        await _withKeyed((r, keyed) async {
          r
            ..answer(
              'POST /v1/agents/guests',
              Answer(201, {...guest('guest-1', token: 'new'), 'refresh_secret': 's2'}),
            )
            ..answerInTurn('GET /v1/agents/sessions/s1', [expired401])
            ..answer('GET /v1/agents/sessions/s1', Answer(200, sessionJson()));
          final store = MemoryGuestStore();
          await store.write(
            '{"id":"guest-1","token":"old","refresh_secret":"s1","expires_at":"$later"}',
          );
          keyed.setGuest(await keyed.guestUser(store: store));

          final session = await keyed.sessions.get('s1');
          expect(session.id, 's1');
          final [refused, renewal, retried] = r.arrived;
          expect(refused.header('Authorization'), 'Bearer old');
          expect(renewal.path, '/v1/agents/guests');
          expect(renewal.json, {'id': 'guest-1', 'refresh_secret': 's1'});
          expect(renewal.header('Stream-Auth-Type'), isNull);
          expect(renewal.header('Authorization'), isNull);
          expect(retried.header('Authorization'), 'Bearer new');
          expect((jsonDecode((await store.read())!) as Map)['refresh_secret'], 's2');
        });

        // 3. Guest minted into a store is also renewed through it on 401.
        await _withKeyed((r, keyed) async {
          r
            ..answerInTurn('POST /v1/agents/guests', [
              Answer(201, {...guest('guest-1', token: 'old'), 'refresh_secret': 's1'}),
              Answer(201, {...guest('guest-1', token: 'new'), 'refresh_secret': 's2'}),
            ])
            ..answerInTurn('GET /v1/agents/sessions/s1', [expired401])
            ..answer('GET /v1/agents/sessions/s1', Answer(200, sessionJson()));
          keyed.setGuest(await keyed.guestUser(store: MemoryGuestStore()));
          await keyed.sessions.get('s1');
          expect(r.last('POST /v1/agents/guests').json, {'id': 'guest-1', 'refresh_secret': 's1'});
          expect(r.last('GET /v1/agents/sessions/s1').header('Authorization'), 'Bearer new');
        });

        // 4. Token already renewed elsewhere in store is reused without calling /guests.
        await _withKeyed((r, keyed) async {
          r
            ..answerInTurn('GET /v1/agents/sessions/s1', [expired401])
            ..answer('GET /v1/agents/sessions/s1', Answer(200, sessionJson()));
          final store = MemoryGuestStore();
          await store.write(
            '{"id":"guest-1","token":"old","refresh_secret":"s1","expires_at":"$later"}',
          );
          keyed.setGuest(await keyed.guestUser(store: store));
          await store.write(
            '{"id":"guest-1","token":"newer","refresh_secret":"s2","expires_at":"$later"}',
          );
          await keyed.sessions.get('s1');
          expect(r.arrived.where((req) => req.path == '/v1/agents/guests'), isEmpty);
          expect(r.last('GET /v1/agents/sessions/s1').header('Authorization'), 'Bearer newer');
        });

        // 5. Failed renewal retries with the same secret; concurrent renewals spend secret once.
        await _withKeyed((r, keyed) async {
          r
            ..answerInTurn('POST /v1/agents/guests', [
              Answer(503, errorJson('api_error', 'unavailable', 'try again')),
            ])
            ..answer(
              'POST /v1/agents/guests',
              Answer(201, {...guest('guest-1', token: 'new'), 'refresh_secret': 's2'}),
            );
          final store = MemoryGuestStore();
          await store.write(
            '{"id":"guest-1","token":"old","refresh_secret":"s1","expires_at":"2020-01-01T00:00:00Z"}',
          );
          await expectLater(keyed.guestUser(store: store), throwsA(isA<RouterException>()));
          final retried = await keyed.guestUser(store: store);
          expect(retried.token, 'new');
          expect(r.last('POST /v1/agents/guests').json, {'id': 'guest-1', 'refresh_secret': 's1'});
        });

        await _withKeyed((r, keyed) async {
          final answered = Completer<void>();
          r
            ..answer(
              'POST /v1/agents/guests',
              Answer(201, {...guest('guest-1', token: 'new'), 'refresh_secret': 's2'}),
            )
            ..hold('POST /v1/agents/guests', answered.future);
          final store = MemoryGuestStore();
          await store.write(
            '{"id":"guest-1","token":"old","refresh_secret":"s1","expires_at":"2020-01-01T00:00:00Z"}',
          );
          final f1 = keyed.guestUser(store: store);
          final f2 = keyed.guestUser(store: store);
          await until(() => r.arrived.isNotEmpty);
          answered.complete();
          final both = await Future.wait([f1, f2]);
          expect([for (final g in both) g.token], ['new', 'new']);
          expect(r.arrived.where((req) => req.path == '/v1/agents/guests'), hasLength(1));
        });

        // 6. 401 renewal returning a different guest id throws GuestRenewalException; direct
        //    guestUser with a spent secret remembers the newly minted guest.
        await _withKeyed((r, keyed) async {
          r
            ..answer(
              'POST /v1/agents/guests',
              Answer(201, {...guest('guest-2', token: 'other'), 'refresh_secret': 's9'}),
            )
            ..answer('GET /v1/agents/sessions/s1', expired401);
          final store = MemoryGuestStore();
          await store.write(
            '{"id":"guest-1","token":"old","refresh_secret":"spent","expires_at":"$later"}',
          );
          keyed.setGuest(await keyed.guestUser(store: store));
          await expectLater(
            keyed.sessions.get('s1'),
            throwsA(
              isA<GuestRenewalException>().having(
                (e) => e.message,
                'message',
                allOf(contains('guest-2'), contains('setGuest')),
              ),
            ),
          );
          expect(keyed.backend.user?.id, 'guest-1');
        });

        await _withKeyed((r, keyed) async {
          r.answer(
            'POST /v1/agents/guests',
            Answer(201, {...guest('guest-2', token: 't2'), 'refresh_secret': 's9'}),
          );
          final store = MemoryGuestStore();
          await store.write(
            '{"id":"guest-1","token":"t1","refresh_secret":"spent","expires_at":"$past"}',
          );
          final other = await keyed.guestUser(store: store);
          final same = await keyed.guestUser(store: store);
          expect(other.id, 'guest-2');
          expect(same, other);
          expect(r.arrived, hasLength(1));
          final stored = jsonDecode((await store.read())!) as Map;
          expect(stored['id'], 'guest-2');
          expect(stored['refresh_secret'], 's9');
        });
      },
    );

    test('forgetGuest clears store and aborts concurrent renewals and slow-clear races', () async {
      final later = DateTime.utc(2999).toIso8601String();
      final expired401 = Answer(
        401,
        errorJson('authentication', 'unauthenticated', 'the token has expired'),
      );

      // 1. Basic forgetGuest clears store and removes guest user from subsequent requests.
      router
        ..answer('POST /v1/agents/guests', Answer(201, guest('guest-1')))
        ..answer('POST /v1/agents/sessions/query', Answer(200, pageJson([])));
      final basicStore = MemoryGuestStore();
      agents.setGuest(await agents.guestUser(store: basicStore));
      await agents.forgetGuest(basicStore);
      expect(await basicStore.read(), isNull);
      await agents.sessions.query();
      expect(
        router.last('POST /v1/agents/sessions/query').header('Authorization'),
        'Bearer ${Backend.unsignedToken(appId: 'acme')}',
      );

      // 2. Signing out while a 401-triggered renewal is in flight: store stays null, request fails.
      await _withKeyed((r, keyed) async {
        final renewal = Completer<void>();
        r
          ..answer(
            'POST /v1/agents/guests',
            Answer(201, {...guest('guest-1', token: 'new'), 'refresh_secret': 's2'}),
          )
          ..hold('POST /v1/agents/guests', renewal.future)
          ..answerInTurn('GET /v1/agents/sessions/s1', [expired401])
          ..answer('GET /v1/agents/sessions/s1', Answer(200, sessionJson()));
        final store = MemoryGuestStore();
        await store.write(
          '{"id":"guest-1","token":"old","refresh_secret":"s1","expires_at":"$later"}',
        );
        keyed.setGuest(await keyed.guestUser(store: store));

        final req = keyed.sessions.get('s1').then<Object?>((s) => s, onError: (Object e) => e);
        await until(() => r.arrived.any((req) => req.path == '/v1/agents/guests'));
        await keyed.forgetGuest(store);
        renewal.complete();

        expect(await req, isA<GuestRenewalException>());
        expect(await store.read(), isNull);
        expect(r.arrived.where((req) => req.header('Authorization') == 'Bearer new'), isEmpty);

        // A new guest asked for after sign-out is remembered normally.
        await keyed.guestUser(store: store);
        expect((jsonDecode((await store.read())!) as Map)['refresh_secret'], 's2');
      });

      // 3. Signing out while an app-initiated renewal is in flight: store stays null, throws.
      await _withKeyed((r, keyed) async {
        final renewal = Completer<void>();
        r
          ..answer(
            'POST /v1/agents/guests',
            Answer(201, {...guest('guest-1', token: 'new'), 'refresh_secret': 's2'}),
          )
          ..hold('POST /v1/agents/guests', renewal.future);
        final store = MemoryGuestStore();
        await store.write(
          '{"id":"guest-1","token":"old","refresh_secret":"s1","expires_at":"2020-01-01T00:00:00Z"}',
        );
        final renewed = keyed
            .guestUser(store: store)
            .then<Object?>((g) => g, onError: (Object e) => e);
        await until(() => r.arrived.isNotEmpty);
        await keyed.forgetGuest(store);
        renewal.complete();

        expect(await renewed, isA<GuestRenewalException>());
        expect(await store.read(), isNull);
      });

      // 4. Fresh guest minted while an app renewal is in flight wins the store; renewal throws.
      await _withKeyed((r, keyed) async {
        final renewal = Completer<void>();
        r
          ..answerInTurn('POST /v1/agents/guests', [
            Answer(201, {...guest('guest-2', token: 'other'), 'refresh_secret': 's9'}),
            Answer(201, {...guest('guest-1', token: 'new'), 'refresh_secret': 's2'}),
          ])
          ..hold('POST /v1/agents/guests', renewal.future);
        final store = MemoryGuestStore();
        await store.write(
          '{"id":"guest-1","token":"old","refresh_secret":"s1","expires_at":"2020-01-01T00:00:00Z"}',
        );
        final renewed = keyed
            .guestUser(store: store)
            .then<Object?>((g) => g, onError: (Object e) => e);
        await until(() => r.arrived.isNotEmpty);
        await keyed.guestUser(options: const GuestOptions(fresh: true), store: store);
        renewal.complete();

        expect(await renewed, isA<GuestRenewalException>());
        expect((jsonDecode((await store.read())!) as Map)['id'], 'guest-2');
      });

      // 5. Token refused while forgetGuest slowly clears store (both emptiesFirst false & true).
      for (final emptiesFirst in [false, true]) {
        await _withKeyed((r, keyed) async {
          final renewal = Completer<void>();
          r
            ..answer(
              'POST /v1/agents/guests',
              Answer(201, {...guest('guest-1', token: 'new'), 'refresh_secret': 's2'}),
            )
            ..answerInTurn('GET /v1/agents/sessions/s1', [expired401])
            ..answer('GET /v1/agents/sessions/s1', Answer(200, sessionJson()));
          final store = _SlowClearStore(emptiesFirst: emptiesFirst);
          await store.write(
            '{"id":"guest-1","token":"old","refresh_secret":"s1","expires_at":"$later"}',
          );
          keyed.setGuest(await keyed.guestUser(store: store));
          r.hold('POST /v1/agents/guests', renewal.future);

          final signedOut = keyed.forgetGuest(store);
          final req = keyed.sessions.get('s1').then<Object?>((s) => s, onError: (Object e) => e);
          await until(() => r.arrived.any((req) => req.path == '/v1/agents/guests'));
          store.cleared.complete();
          await signedOut;
          renewal.complete();

          expect(await req, isA<GuestRenewalException>(), reason: 'emptiesFirst=$emptiesFirst');
          expect(await store.read(), isNull, reason: 'emptiesFirst=$emptiesFirst');
        });
      }
    });

    test(
      'handles post-forgetGuest renewals, user switches during clear, and failing guest stores',
      () async {
        final later = DateTime.utc(2999).toIso8601String();
        final expired401 = Answer(
          401,
          errorJson('authentication', 'unauthenticated', 'the token has expired'),
        );

        // 1. Renewal starting after forgetGuest finishes throws GuestRenewalException and leaves store empty.
        await _withKeyed((r, keyed) async {
          r.answer(
            'POST /v1/agents/guests',
            Answer(201, {...guest('guest-1', token: 'new'), 'refresh_secret': 's2'}),
          );
          final store = MemoryGuestStore();
          await store.write(
            '{"id":"guest-1","token":"old","refresh_secret":"s1","expires_at":"$later"}',
          );
          keyed.setGuest(await keyed.guestUser(store: store));
          await keyed.backend.streamCredentials();

          final refreshed = keyed.backend
              .streamCredentials(refresh: true)
              .then<Object?>((c) => c, onError: (Object e) => e);
          await keyed.forgetGuest(store);

          expect(await refreshed, isA<GuestRenewalException>());
          expect(await store.read(), isNull);
        });

        // 2. Signed-out guest re-set via setGuest is not renewed into cleared store, and a regular
        //    user with the same id asks with their own JWT instead of anonymously.
        await _withKeyed((r, keyed) async {
          r
            ..answer(
              'POST /v1/agents/guests',
              Answer(201, {...guest('guest-1', token: 'new'), 'refresh_secret': 's2'}),
            )
            ..answer('GET /v1/agents/sessions/s1', expired401);
          final store = MemoryGuestStore();
          await store.write(
            '{"id":"guest-1","token":"old","refresh_secret":"s1","expires_at":"$later"}',
          );
          final signedOut = await keyed.guestUser(store: store);
          keyed.setGuest(signedOut);
          await keyed.forgetGuest(store);

          keyed.setGuest(signedOut);
          await expectLater(keyed.sessions.get('s1'), throwsA(isA<RouterException>()));
          expect(await store.read(), isNull);

          keyed.setUser(const StreamUser(id: 'guest-1'), token: () async => 'token-for-guest');
          await keyed.guestUser();
          expect(
            r.last('POST /v1/agents/guests').header('Authorization'),
            'Bearer token-for-guest',
          );
        });

        // 3. A user set while forgetGuest clears the store stays signed in.
        await _withKeyed((r, keyed) async {
          r.answer('POST /v1/agents/guests', Answer(201, guest('guest-1')));
          final store = _SlowClearStore(emptiesFirst: false);
          keyed.setGuest(await keyed.guestUser(store: store));

          final signedOut = keyed.forgetGuest(store);
          keyed.setUser(const StreamUser(id: 'bob'), token: () async => 'token-for-bob');
          store.cleared.complete();
          await signedOut;

          expect(keyed.backend.user?.id, 'bob');
        });

        // 4. Unclearable store leaves guest signed in and allows in-flight 401 renewal to succeed.
        router.answer('POST /v1/agents/sessions/query', Answer(200, pageJson([])));
        agents.setGuest(const Guest(id: 'guest-1', token: 't1'));
        await expectLater(agents.forgetGuest(_UnclearableStore()), throwsStateError);
        await agents.sessions.query();
        expect(
          router.last('POST /v1/agents/sessions/query').header('Authorization'),
          'Bearer ${Backend.unsignedToken(appId: 'acme', userId: 'guest-1')}',
        );

        await _withKeyed((r, keyed) async {
          final renewal = Completer<void>();
          r
            ..answer(
              'POST /v1/agents/guests',
              Answer(201, {...guest('guest-1', token: 'new'), 'refresh_secret': 's2'}),
            )
            ..answerInTurn('GET /v1/agents/sessions/s1', [expired401])
            ..answer('GET /v1/agents/sessions/s1', Answer(200, sessionJson()));
          final store = _UnclearableStore();
          await store.write(
            '{"id":"guest-1","token":"old","refresh_secret":"s1","expires_at":"$later"}',
          );
          keyed.setGuest(await keyed.guestUser(store: store));
          r.hold('POST /v1/agents/guests', renewal.future);

          final req = keyed.sessions.get('s1').then<Object?>((s) => s, onError: (Object e) => e);
          await until(() => r.arrived.any((req) => req.path == '/v1/agents/guests'));
          await expectLater(keyed.forgetGuest(store), throwsStateError);
          renewal.complete();

          expect(await req, isA<Session>());
          expect((jsonDecode((await store.read())!) as Map)['refresh_secret'], 's2');
        });

        // 5. App renewal during failing clear: written once clear fails, unless a retried clear succeeds.
        for (final retryClear in [false, true]) {
          await _withKeyed((r, keyed) async {
            final renewal = Completer<void>();
            r
              ..answer(
                'POST /v1/agents/guests',
                Answer(201, {...guest('guest-1', token: 'new'), 'refresh_secret': 's2'}),
              )
              ..hold('POST /v1/agents/guests', renewal.future);
            final store = _ScriptedClearStore(fails: [true, false]);
            await store.write(
              '{"id":"guest-1","token":"old","refresh_secret":"s1",'
              '"expires_at":"2020-01-01T00:00:00Z"}',
            );

            final failed = keyed
                .forgetGuest(store)
                .then<Object?>((_) => null, onError: (Object e) => e);
            final renewed = keyed
                .guestUser(store: store)
                .then<Object?>((g) => g, onError: (Object e) => e);
            await until(() => r.arrived.any((req) => req.path == '/v1/agents/guests'));
            store.gates[0].complete();
            await failed;

            if (!retryClear) {
              renewal.complete();
              await renewed;
              expect((jsonDecode((await store.read())!) as Map)['refresh_secret'], 's2');
            } else {
              final retried = keyed.forgetGuest(store);
              renewal.complete();
              await renewed;
              store.gates[1].complete();
              await retried;
              expect(await store.read(), isNull);
            }
          });
        }
      },
    );

    test(
      'surfaces anonymous-disallowed 401 as ConfigurationException and parses 429 Retry-After',
      () async {
        await _withKeyed((r, keyed) async {
          r.answer(
            'POST /v1/agents/guests',
            const Answer(401, {
              'code': 2,
              'message': 'anonymous access is not available on the acceleration api',
              'StatusCode': 401,
            }),
          );
          await expectLater(
            keyed.guestUser(),
            throwsA(
              isA<ConfigurationException>().having(
                (e) => e.message,
                'message',
                contains('setGuest'),
              ),
            ),
          );
        });

        router.answerInTurn('POST /v1/agents/guests', [
          Answer(429, errorJson('rate_limited', 'rate_limited', 'try again in 1800s'), {
            'Retry-After': '1800',
          }),
          Answer(429, errorJson('rate_limited', 'rate_limited', 'slow down'), {
            'Retry-After': 'Wed, 21 Oct 2026 07:28:00 GMT',
          }),
        ]);

        await expectLater(
          agents.guestUser(store: MemoryGuestStore()),
          throwsA(
            isA<RouterException>()
                .having((e) => e.code, 'code', 'rate_limited')
                .having((e) => e.retryAfterSeconds, 'retryAfterSeconds', 1800),
          ),
        );
        await expectLater(
          agents.guestUser(store: MemoryGuestStore()),
          throwsA(
            isA<RouterException>().having((e) => e.retryAfterSeconds, 'retryAfterSeconds', isNull),
          ),
        );
      },
    );
  });

  group('SearchRouter', () {
    test('searches with optional config and parses answer and scored results', () async {
      router.answerInTurn('POST /v1/search', [
        const Answer(200, {
          'provider': 'exa',
          'model': 'exa-fast',
          'answer': 'Cefazolin.',
          'results': [
            {'url': 'https://x', 'title': 'Guide', 'score': 0.5},
          ],
        }),
        const Answer(200, {'provider': 'exa', 'model': 'm', 'results': <Object?>[]}),
      ]);

      final found = await agents.router(config: 'healthcare').search('antibiotic guidance');
      expect(found.answer, 'Cefazolin.');
      expect(found.results.single.score, 0.5);
      expect(router.last('POST /v1/search').json, {
        'config_id': 'healthcare',
        'query': 'antibiotic guidance',
      });

      await agents.router().search('anything');
      expect(router.last('POST /v1/search').json, {'query': 'anything'});
    });
  });

  group('ScheduledTasks', () {
    const tasks = '/v1/agents/scheduled-tasks';

    test(
      'gets tasks with full, nullable, unknown, and invalid fields and lists with query filters',
      () async {
        router.answerInTurn('GET $tasks/t1', [
          Answer(200, scheduledTaskJson(createdBy: 'api')),
          Answer(200, {
            ...scheduledTaskJson(state: 'completed', lastRunAt: null),
            'next_run_at': null,
            'upcoming': <String>[],
            'quiet_hours': null,
          }),
          Answer(200, scheduledTaskJson(state: 'snoozed')),
          Answer(200, scheduledTaskJson(createdBy: 'workflow')),
          Answer(200, {...scheduledTaskJson(), 'next_run_at': 'tomorrow'}),
        ]);

        final full = await agents.scheduledTasks.get('t1');
        expect(full.id, 't1');
        expect(full.title, 'Water the plants');
        expect(full.instructions, 'Remind Ada to water the plants.');
        expect(
          full.schedule,
          const ScheduledTaskSchedule(
            at: '2026-11-19T09:00:00',
            repeat: 'FREQ=DAILY',
            timezone: 'Europe/Amsterdam',
            description: 'Every day at 09:00',
          ),
        );
        expect(full.deliverTo, ['conversation', 'sms']);
        expect(full.quietHours, const ScheduledTaskQuietHours(start: '22:00', end: '07:00'));
        expect(full.state, ScheduledTaskState.active);
        expect(full.nextRunAt, DateTime.utc(2026, 11, 19, 8));
        expect(full.upcoming, [DateTime.utc(2026, 11, 19, 8), DateTime.utc(2026, 11, 20, 8)]);
        expect(full.lastRunAt, DateTime.utc(2026, 11, 18, 8, 0, 4));
        expect(full.consecutiveFailures, 2);
        expect(full.createdBy, ScheduledTaskCreatedBy.api);
        expect(full.sessionId, 's1');
        expect(full.configId, 'c1');
        expect(full.custom, {'plant': 'fern'});
        expect(full.createdAt, DateTime.utc(2026, 11, 18, 10, 15, 30, 123, 456));
        expect(full.updatedAt, DateTime.utc(2026, 11, 18, 11));

        final done = await agents.scheduledTasks.get('t1');
        expect(done.state, ScheduledTaskState.completed);
        expect(done.lastRunAt, isNull);
        expect(done.nextRunAt, isNull);
        expect(done.upcoming, isEmpty);
        expect(done.quietHours, isNull);
        expect(done.createdBy, ScheduledTaskCreatedBy.agent);

        expect((await agents.scheduledTasks.get('t1')).state, const ScheduledTaskState('snoozed'));
        expect(
          (await agents.scheduledTasks.get('t1')).createdBy,
          const ScheduledTaskCreatedBy('workflow'),
        );
        await expectLater(
          agents.scheduledTasks.get('t1'),
          throwsA(
            isA<UnreadableException>().having(
              (error) => error.what,
              'what',
              contains('next_run_at'),
            ),
          ),
        );

        // Listing with all filters, unknown state, empty state, and no filters.
        router.answerInTurn('GET $tasks', [
          Answer(200, pageJson([scheduledTaskJson()], nextCursor: 'next-1')),
          Answer(200, pageJson([])),
          Answer(200, pageJson([])),
          Answer(200, pageJson([])),
        ]);

        final page = await agents.scheduledTasks.list(
          const ScheduledTaskQuery(
            state: ScheduledTaskState.paused,
            configId: 'c1',
            sessionId: 's1',
            limit: 10,
            cursor: 'start',
          ),
        );
        expect(router.last('GET $tasks').query, {
          'state': 'paused',
          'config_id': 'c1',
          'session_id': 's1',
          'limit': '10',
          'cursor': 'start',
        });
        expect(page.items.single.id, 't1');
        expect(page.hasMore, isTrue);
        expect(page.nextCursor, 'next-1');

        await agents.scheduledTasks.list(
          const ScheduledTaskQuery(state: ScheduledTaskState('snoozed')),
        );
        expect(router.last('GET $tasks').query, {'state': 'snoozed'});

        await agents.scheduledTasks.list(const ScheduledTaskQuery(state: ScheduledTaskState('')));
        expect(router.last('GET $tasks').query, isEmpty);

        final empty = await agents.scheduledTasks.list();
        expect(router.last('GET $tasks').query, isEmpty);
        expect(empty.items, isEmpty);
        expect(empty.hasMore, isFalse);
        expect(empty.nextCursor, isNull);
      },
    );

    test('updates, pauses, resumes, deletes tasks and paginates task runs', () async {
      router
        ..answer('PATCH $tasks/t1', Answer(200, scheduledTaskJson()))
        ..answer('POST $tasks/t1/pause', Answer(200, scheduledTaskJson(state: 'paused')))
        ..answer('POST $tasks/t1/resume', Answer(200, scheduledTaskJson()))
        ..answer('DELETE $tasks/t1', const Answer(204));

      // Partial update, reset update, and ScheduledTaskNext.at.
      await agents.scheduledTasks.update(
        't1',
        title: 'Water the ferns',
        schedule: const ScheduledTaskSchedule(
          after: 'P1D',
          repeat: 'FREQ=WEEKLY;BYDAY=MO',
          description: 'not sent',
        ),
        next: const ScheduledTaskNext.after('PT15M'),
        deliverTo: const ['sms'],
        quietHours: const ScheduledTaskQuietHours(start: '23:00', end: '06:30'),
      );
      expect(router.last('PATCH $tasks/t1').json, {
        'title': 'Water the ferns',
        'schedule': {'in': 'P1D', 'repeat': 'FREQ=WEEKLY;BYDAY=MO'},
        'next': {'in': 'PT15M'},
        'deliver_to': ['sms'],
        'quiet_hours': {'start': '23:00', 'end': '06:30'},
      });

      await agents.scheduledTasks.update(
        't1',
        deliverTo: const [],
        quietHours: const ScheduledTaskQuietHours(start: '', end: ''),
      );
      expect(router.last('PATCH $tasks/t1').json, {
        'deliver_to': <String>[],
        'quiet_hours': {'start': '', 'end': ''},
      });

      final moved = await agents.scheduledTasks.update(
        't1',
        next: const ScheduledTaskNext.at('2026-11-19T18:00:00'),
      );
      expect(router.last('PATCH $tasks/t1').json, {
        'next': {'at': '2026-11-19T18:00:00'},
      });
      expect(moved.id, 't1');

      // Pause, resume, delete.
      router.arrived.clear();
      expect((await agents.scheduledTasks.pause('t1')).state, ScheduledTaskState.paused);
      expect((await agents.scheduledTasks.resume('t1')).state, ScheduledTaskState.active);
      await agents.scheduledTasks.delete('t1');
      expect(
        [for (final request in router.arrived) '${request.method} ${request.path}'],
        ['POST $tasks/t1/pause', 'POST $tasks/t1/resume', 'DELETE $tasks/t1'],
      );

      // Task runs pagination, unknown trigger/state, and final page.
      router.answerInTurn('GET $tasks/t1/runs', [
        Answer(
          200,
          pageJson([
            scheduledTaskRunJson('run-1'),
            {
              ...scheduledTaskRunJson('run-2'),
              'trigger': 'replay',
              'state': 'missed',
              'error': 'task_paused',
              'delivered_to': '',
              'started_at': null,
              'finished_at': null,
            },
          ], nextCursor: 'runs-2'),
        ),
        Answer(200, pageJson([scheduledTaskRunJson('run-3')])),
        Answer(
          200,
          pageJson([
            {...scheduledTaskRunJson('run-1'), 'state': 'queued'},
          ]),
        ),
      ]);

      final firstPage = await agents.scheduledTasks.runs('t1', limit: 2, cursor: 'runs-1');
      expect(router.last('GET $tasks/t1/runs').query, {'limit': '2', 'cursor': 'runs-1'});
      expect(firstPage.hasMore, isTrue);
      expect(
        firstPage.items.first,
        ScheduledTaskRun(
          id: 'run-1',
          taskId: 't1',
          scheduledFor: DateTime.utc(2026, 11, 18, 8),
          trigger: ScheduledTaskRunTrigger.schedule,
          state: ScheduledTaskRunState.delivered,
          deliveredTo: 'conversation',
          sessionId: 's1',
          attempts: 1,
          startedAt: DateTime.utc(2026, 11, 18, 8, 0, 1),
          finishedAt: DateTime.utc(2026, 11, 18, 8, 0, 4),
        ),
      );
      final missed = firstPage.items.last;
      expect(missed.trigger, const ScheduledTaskRunTrigger('replay'));
      expect(missed.state, ScheduledTaskRunState.missed);
      expect(missed.error, 'task_paused');
      expect(missed.startedAt, isNull);
      expect(missed.finishedAt, isNull);
      expect(firstPage.nextCursor, 'runs-2');

      final lastPage = await agents.scheduledTasks.runs('t1', cursor: 'runs-2');
      expect(lastPage.items.single.id, 'run-3');
      expect(lastPage.hasMore, isFalse);
      expect(lastPage.nextCursor, isNull);

      final unknownRun = await agents.scheduledTasks.runs('t1');
      expect(unknownRun.items.single.state, const ScheduledTaskRunState('queued'));
    });

    test('AudioNotes encoding, MIME inference, Responses.create audio payloads, SessionFilter '
        'equality, Guests renewal dedupe/eviction, and StreamAgents client ownership', () async {
      // SessionFilter deep equality & combinator distinction.
      SessionFilter buildFilter(String project, String agent) => SessionFilter.and([
        SessionFilter.projectIdIn([project, 'b']),
        SessionFilter.or([SessionFilter.projectId(project), SessionFilter.agent(agent)]),
      ]);
      expect(buildFilter('a', 'docs'), buildFilter('a', 'docs'));
      expect(buildFilter('a', 'docs').hashCode, buildFilter('a', 'docs').hashCode);
      expect(buildFilter('a', 'docs'), isNot(buildFilter('a', 'billing')));
      const conditions = [SessionFilter.projectId('a'), SessionFilter.projectId('b')];
      expect(const SessionFilter.and(conditions), isNot(const SessionFilter.or(conditions)));

      // AudioNotes encoding, bounds validation, MIME inference, and AgentAudio equality.
      expect(AudioNotes.maxBytes, 8 * 1024 * 1024);
      final sample = Uint8List.fromList([0, 1, 2, 3, 255]);
      final defaultAudio = AudioNotes.fromBytes(sample);
      expect(defaultAudio.url, 'data:audio/mp4;base64,${base64Encode(sample)}');
      expect(
        AudioNotes.fromBytes(sample, mimeType: '  AUDIO/WEBM; codecs=opus ').url,
        'data:audio/webm;base64,${base64Encode(sample)}',
      );
      expect(AudioNotes.fromBytes(sample, mimeType: '   '), defaultAudio);
      expect(() => AudioNotes.fromBytes(Uint8List(0)), throwsA(isA<ConfigurationException>()));
      expect(
        () => AudioNotes.fromBytes(Uint8List(AudioNotes.maxBytes + 1)),
        throwsA(isA<ConfigurationException>()),
      );
      expect(
        () => AudioNotes.fromBytes(sample, mimeType: 'not a mime'),
        throwsA(isA<ConfigurationException>()),
      );
      expect(
        AudioNotes.fromBytes(Uint8List(AudioNotes.maxBytes)).url,
        startsWith('data:audio/mp4;base64,'),
      );
      const expectedMimes = {
        'voice.m4a': 'audio/mp4',
        '/tmp/clip.MP4': 'audio/mp4',
        r'C:\audio\note.mp3': 'audio/mpeg',
        'recording.WAV': 'audio/wav',
        'memo.ogg': 'audio/ogg',
        'https://cdn.example.com/notes/voice.opus?sig=1#t=2': 'audio/ogg',
        'browser.webm': 'audio/webm',
        'stream.aac': 'audio/aac',
      };
      for (final MapEntry(key: path, value: mime) in expectedMimes.entries) {
        expect(AudioNotes.inferMimeType(path), mime, reason: path);
        expect(AudioNotes.isAudioPath(path), isTrue, reason: path);
      }
      for (final path in ['', 'photo.jpg', '/dir.m4a/readme', '.mp3', 'note.', 'notes.pdf']) {
        expect(AudioNotes.inferMimeType(path), isNull, reason: path);
        expect(AudioNotes.isAudioPath(path), isFalse, reason: path);
      }
      expect(AgentAudio(defaultAudio.url).hashCode, defaultAudio.hashCode);
      expect(
        const AgentAudio('https://cdn.example.com/a.m4a').toString(),
        'AgentAudio(https://cdn.example.com/a.m4a)',
      );

      // Responses.create sends audio payload with or without text.
      router
        ..answer('GET /v1/agents/sessions/s1', Answer(200, sessionJson()))
        ..answer(
          'POST /v1/agents/sessions/s1/responses',
          Answer(202, responseJson('r1', status: 'running')),
        );
      final responses = agents.sessions.responses('s1');
      final requestId = matches(RegExp(r'^[0-9a-f]{32}$'));
      final note = AudioNotes.fromBytes(Uint8List.fromList([10, 20, 30]), mimeType: 'audio/ogg');

      await responses.create('Summarize this', audio: note);
      expect(router.last('POST /v1/agents/sessions/s1/responses').json, {
        'audio': {'url': note.url},
        'request_id': requestId,
        'text': 'Summarize this',
      });

      const remote = AgentAudio('https://cdn.example.com/voice.m4a');
      await responses.create('', audio: remote);
      expect(router.last('POST /v1/agents/sessions/s1/responses').json, {
        'audio': {'url': remote.url},
        'request_id': requestId,
        'text': '',
      });

      final audioSession = await agents.sessions.attach('s1');
      try {
        await audioSession.responses.create('', audio: note);
        expect(router.last('POST /v1/agents/sessions/s1/responses').json, {
          'audio': {'url': note.url},
          'request_id': requestId,
          'text': '',
        });
        expect(audioSession.turns, isEmpty);
      } finally {
        await audioSession.close();
      }

      // Guests renewal dedupe, eviction cap, failure cleanup, and in-flight retention.
      api.GuestUser fakeGuest(String id, String token) => api.GuestUser(id: id, token: token);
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

      final guests = Guests();
      for (var i = 1; i <= 25; i++) {
        await guests.renewing('secret-$i', () async => fakeGuest('g', 'tok-$i'));
      }
      expect(guests.retainedRenewalCount, lessThanOrEqualTo(16));

      await expectLater(
        guests.renewing('flaky', () async => throw StateError('boom')),
        throwsStateError,
      );
      final retried = await guests.renewing('flaky', () async => fakeGuest('g', 'ok'));
      expect(retried.token, 'ok');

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

      // StreamAgents constructor validation & injected httpClient ownership on dispose.
      final signed = StreamAgents(
        apiKey: 'key',
        user: const StreamUser(id: 'ada', name: 'Ada'),
        token: () async => 'jwt',
      );
      addTearDown(signed.close);
      expect(signed.backend.user, const StreamUser(id: 'ada', name: 'Ada'));
      expect(
        () => StreamAgents(
          apiKey: 'key',
          user: const StreamUser(id: 'ada'),
        ),
        throwsArgumentError,
      );
      expect(() => StreamAgents(apiKey: 'key', token: () async => 'jwt'), throwsArgumentError);

      final injected = _ClosingClient();
      final withInjected = StreamAgents(apiKey: 'key', httpClient: injected);
      await withInjected.dispose();
      expect(injected.closed, isFalse);
      injected.close();

      // Structural equality, hashing, and toString contract across core value DTOs.
      final t1 = DateTime.utc(2026, 12, 4, 12);
      final t2 = DateTime.utc(2026, 12, 4, 13);
      String rt(String value) => String.fromCharCodes(value.codeUnits);
      const schedule = ScheduledTaskSchedule(at: '2026-12-05T09:00:00');
      final dtoTriples = <(Object, Object, Object)>[
        (
          Session(
            id: rt('s1'),
            createdAt: t1,
            modality: SessionModality.text,
            custom: const {
              'k': [1],
            },
          ),
          Session(
            id: rt('s1'),
            createdAt: t1,
            modality: SessionModality.text,
            custom: const {
              'k': [1],
            },
          ),
          Session(id: 's2', createdAt: t1, modality: SessionModality.text),
        ),
        (
          AgentResponse(
            id: rt('r1'),
            sessionId: 's1',
            createdAt: t1,
            status: AgentResponseStatus.running,
          ),
          AgentResponse(
            id: rt('r1'),
            sessionId: 's1',
            createdAt: t1,
            status: AgentResponseStatus.running,
          ),
          AgentResponse(
            id: 'r1',
            sessionId: 's1',
            createdAt: t1,
            status: AgentResponseStatus.failed,
          ),
        ),
        (
          ResponseItem(
            responseId: rt('r1'),
            ordinal: 1,
            at: t1,
            kind: ResponseItemKind.answer,
            payload: const {'a': 1},
          ),
          ResponseItem(
            responseId: rt('r1'),
            ordinal: 1,
            at: t1,
            kind: ResponseItemKind.answer,
            payload: const {'a': 1},
          ),
          ResponseItem(responseId: 'r1', ordinal: 2, at: t1, kind: ResponseItemKind.answer),
        ),
        (
          GuestOptions(name: rt('Ada'), custom: const {'role': 'vip'}, fresh: true),
          GuestOptions(name: rt('Ada'), custom: const {'role': 'vip'}, fresh: true),
          const GuestOptions(name: 'Bob'),
        ),
        (
          AgentImage(rt('https://example.com/a.jpg'), detail: ImageDetail.high),
          AgentImage(rt('https://example.com/a.jpg'), detail: ImageDetail.high),
          const AgentImage('https://example.com/b.jpg'),
        ),
        (
          SessionOptions(
            agent: rt('docs'),
            custom: const {'env': 'prod'},
            memory: const SessionMemory(filter: {'k': 'v'}),
          ),
          SessionOptions(
            agent: rt('docs'),
            custom: const {'env': 'prod'},
            memory: const SessionMemory(filter: {'k': 'v'}),
          ),
          const SessionOptions(agent: 'billing'),
        ),
        (
          SessionMemory(filter: {'k': rt('v')}, appId: 'app1'),
          SessionMemory(filter: {'k': rt('v')}, appId: 'app1'),
          const SessionMemory(appId: 'app2'),
        ),
        (
          ForkOptions(title: rt('Branch'), custom: const {'n': 1}),
          ForkOptions(title: rt('Branch'), custom: const {'n': 1}),
          const ForkOptions(title: 'Other'),
        ),
        (
          ScheduledTaskQuery(state: ScheduledTaskState.active, sessionId: rt('s1'), limit: 10),
          ScheduledTaskQuery(state: ScheduledTaskState.active, sessionId: rt('s1'), limit: 10),
          const ScheduledTaskQuery(state: ScheduledTaskState.paused),
        ),
        (
          ScheduledTask(
            id: rt('t1'),
            createdAt: t1,
            updatedAt: t2,
            state: ScheduledTaskState.active,
            createdBy: ScheduledTaskCreatedBy.api,
            schedule: schedule,
            deliverTo: const ['conversation'],
            custom: const {'x': 1},
          ),
          ScheduledTask(
            id: rt('t1'),
            createdAt: t1,
            updatedAt: t2,
            state: ScheduledTaskState.active,
            createdBy: ScheduledTaskCreatedBy.api,
            schedule: schedule,
            deliverTo: const ['conversation'],
            custom: const {'x': 1},
          ),
          ScheduledTask(
            id: 't2',
            createdAt: t1,
            updatedAt: t2,
            state: ScheduledTaskState.paused,
            createdBy: ScheduledTaskCreatedBy.api,
          ),
        ),
        (
          ScheduledTaskSchedule(at: rt('2026-12-05T09:00:00'), timezone: 'UTC'),
          ScheduledTaskSchedule(at: rt('2026-12-05T09:00:00'), timezone: 'UTC'),
          const ScheduledTaskSchedule(after: 'PT5M'),
        ),
        (
          ScheduledTaskRun(
            id: rt('run1'),
            scheduledFor: t1,
            trigger: ScheduledTaskRunTrigger.schedule,
            state: ScheduledTaskRunState.delivered,
          ),
          ScheduledTaskRun(
            id: rt('run1'),
            scheduledFor: t1,
            trigger: ScheduledTaskRunTrigger.schedule,
            state: ScheduledTaskRunState.delivered,
          ),
          ScheduledTaskRun(
            id: 'run2',
            scheduledFor: t1,
            trigger: ScheduledTaskRunTrigger.manual,
            state: ScheduledTaskRunState.failed,
          ),
        ),
        (
          AgentError(
            code: rt('rate_limited'),
            context: AgentErrorContext.llm,
            message: 'slow',
            docUrl: 'https://docs.example.com',
          ),
          AgentError(
            code: rt('rate_limited'),
            context: AgentErrorContext.llm,
            message: 'slow',
            docUrl: 'https://docs.example.com',
          ),
          const AgentError(code: 'other'),
        ),
        (
          ConnectorScopeRequired(
            name: rt('gh'),
            connectorId: 'c1',
            connectionId: 'cn1',
            scopes: const ['repo'],
            authorizationId: 'a1',
            launchUrl: 'https://a.example',
            handoffToken: 'tok',
            expiresAt: t1,
          ),
          ConnectorScopeRequired(
            name: rt('gh'),
            connectorId: 'c1',
            connectionId: 'cn1',
            scopes: const ['repo'],
            authorizationId: 'a1',
            launchUrl: 'https://a.example',
            handoffToken: 'tok',
            expiresAt: t1,
          ),
          const ConnectorScopeRequired(
            name: 'slack',
            connectorId: 'c2',
            connectionId: 'cn2',
            scopes: [],
            authorizationId: 'a2',
            launchUrl: '',
            handoffToken: 'tok',
          ),
        ),
        (
          ToolCall(id: rt('c1'), name: 'lookup', arguments: '{}'),
          ToolCall(id: rt('c1'), name: 'lookup', arguments: '{}'),
          const ToolCall(id: 'c2', name: 'lookup', arguments: '{}'),
        ),
        (
          ToolOutput(text: rt('ok'), images: const [AgentImage('https://example.com/a.jpg')]),
          ToolOutput(text: rt('ok'), images: const [AgentImage('https://example.com/a.jpg')]),
          const ToolOutput(text: 'no'),
        ),
        (
          ToolApproval(title: rt('Allow?'), message: 'Details'),
          ToolApproval(title: rt('Allow?'), message: 'Details'),
          const ToolApproval(title: 'Other?'),
        ),
        (
          SearchHit(url: rt('https://a.example'), title: 'A', score: 0.9),
          SearchHit(url: rt('https://a.example'), title: 'A', score: 0.9),
          const SearchHit(url: 'https://b.example'),
        ),
        (
          SearchAnswer(
            provider: rt('p'),
            model: 'm',
            answer: 'Yes',
            results: const [SearchHit(url: 'https://a.example')],
          ),
          SearchAnswer(
            provider: rt('p'),
            model: 'm',
            answer: 'Yes',
            results: const [SearchHit(url: 'https://a.example')],
          ),
          const SearchAnswer(provider: 'p', model: 'm', answer: 'No'),
        ),
        (
          ShownToolCall(id: rt('c1'), name: 'refund', arguments: '{}', writtenBy: 'a1'),
          ShownToolCall(id: rt('c1'), name: 'refund', arguments: '{}', writtenBy: 'a1'),
          const ShownToolCall(id: 'c2', name: 'refund', arguments: '{}', writtenBy: 'a1'),
        ),
      ];
      for (final (a, equalCopy, distinct) in dtoTriples) {
        expect(a, equals(equalCopy));
        expect(a.hashCode, equals(equalCopy.hashCode));
        expect(a, isNot(equals(distinct)));
        expect(a.toString(), isNotEmpty);
      }
    });
  });
}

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

/// A store whose disk is full: what it holds cannot be cleared.
final class _UnclearableStore implements GuestStore {
  String? _value;

  @override
  Future<String?> read() async => _value;

  @override
  Future<void> write(String value) async => _value = value;

  @override
  Future<void> clear() async => throw StateError('the disk is full');
}

/// A store whose [clear] finishes only once [cleared] completes, emptying it first or last.
final class _SlowClearStore implements GuestStore {
  _SlowClearStore({required this.emptiesFirst});

  final bool emptiesFirst;
  final cleared = Completer<void>();
  String? _value;

  @override
  Future<String?> read() async => _value;

  @override
  Future<void> write(String value) async => _value = value;

  @override
  Future<void> clear() async {
    if (emptiesFirst) {
      _value = null;
    }
    await cleared.future;
    _value = null;
  }
}

/// A store whose clears each wait for the next of [gates] to complete, then fail or not as
/// [fails] says. One that succeeds empties the store before it waits.
final class _ScriptedClearStore implements GuestStore {
  _ScriptedClearStore({required this.fails});

  final List<bool> fails;
  final gates = <Completer<void>>[];
  String? _value;

  @override
  Future<String?> read() async => _value;

  @override
  Future<void> write(String value) async => _value = value;

  @override
  Future<void> clear() async {
    final failing = fails[gates.length];
    final gate = Completer<void>();
    gates.add(gate);
    if (!failing) {
      _value = null;
    }
    await gate.future;
    if (failing) {
      throw StateError('the disk is full');
    }
  }
}
