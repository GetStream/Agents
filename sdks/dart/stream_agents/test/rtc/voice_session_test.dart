import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';
import 'package:stream_agents/stream_agents.dart';
import 'package:stream_video_flutter/stream_video_flutter.dart' as video;

/// A router on loopback that answers what a voice session does before joining a call:
/// creating and reading a session, and its events socket. Every request, body and command
/// sent over the socket is kept.
class _Router {
  _Router._(this._server) {
    _server.listen((request) async {
      arrived.add('${request.method} ${request.uri.path}');
      if (WebSocketTransformer.isUpgradeRequest(request)) {
        final socket = await WebSocketTransformer.upgrade(request);
        sockets.add(socket);
        socket.listen((frame) {
          final command = jsonDecode('$frame') as Map<String, Object?>;
          commands.add(command);
          // As the real router does once the session has ended.
          if (command['type'] == 'close') {
            socket.close(1000, 'the session ended');
          }
        });
        return;
      }
      final body = await utf8.decodeStream(request);
      if (body.isNotEmpty) {
        bodies.add(jsonDecode(body) as Map<String, Object?>);
      }
      request.response.headers.contentType = ContentType.json;
      request.response.write(jsonEncode(session));
      await request.response.close();
    });
  }

  static Future<_Router> start() async =>
      _Router._(await HttpServer.bind(InternetAddress.loopbackIPv4, 0));

  final HttpServer _server;
  final sockets = <WebSocket>[];
  final arrived = <String>[];
  final bodies = <Map<String, Object?>>[];
  final commands = <Map<String, Object?>>[];

  Uri get url => Uri.parse('http://127.0.0.1:${_server.port}');

  Future<void> close() async {
    for (final socket in sockets) {
      await socket.close();
    }
    await _server.close(force: true);
  }

  /// What every request about the session answers: a session the agent holds on a call,
  /// unless a test changes it.
  final Map<String, Object?> session = {
    'id': 'voice-1',
    'call_id': 'call-1',
    'call_type': 'default',
    'user_id': 'vision-agent',
    'agent_id': 'a1',
    'created_at': '2026-09-24T09:54:56.038055-06:00',
    'state': 'live',
    'mode': 'cascade',
    'modality': 'voice',
  };
}

Future<void> _until(bool Function() done) async {
  final deadline = DateTime.now().add(const Duration(seconds: 5));
  while (!done()) {
    if (DateTime.now().isAfter(deadline)) {
      fail('gave up waiting');
    }
    await Future<void>.delayed(const Duration(milliseconds: 10));
  }
}

void main() {
  // The widget binding answers every HTTP request 400; these talk to a router on loopback.
  TestWidgetsFlutterBinding.ensureInitialized();
  HttpOverrides.global = null;

  late _Router router;
  late StreamAgents agents;

  setUp(() async {
    router = await _Router.start();
    agents = StreamAgents(url: router.url, customerId: 'acme')
      ..setUser(StreamUser(id: 'ada'), token: () async => 'token');
  });

  tearDown(() async {
    agents.close();
    await router.close();
  });

  group('VoiceSession', () {
    test('a voice session on a session held in writing is a ConfigurationException', () async {
      router.session['call_id'] = '';
      final chat = await agents.sessions.attach('voice-1');

      expect(
        () => VoiceSession.of(chat),
        throwsA(
          isA<ConfigurationException>().having((e) => e.message, 'message', contains('startVoice')),
        ),
      );
      await chat.detach();
    });

    test('a voice session on a session with a call follows it on the same socket', () async {
      final chat = await agents.sessions.attach('voice-1');

      final voice = VoiceSession.of(chat);

      expect(voice.session, same(chat));
      expect(router.sockets, hasLength(1));
      await voice.end();
    });

    test('leaving a call on a session handed over keeps the session followed', () async {
      final chat = await agents.sessions.attach('voice-1');
      final voice = VoiceSession.of(chat);

      await voice.leave();
      // Nothing to wait for: leaving must send nothing and close nothing, so give a close or
      // a detach time to arrive.
      await Future<void>.delayed(const Duration(milliseconds: 50));

      expect(chat.isConnected.value, isTrue);
      expect(router.commands, isEmpty);
    });

    test('hanging up a call on a session handed over ends the session', () async {
      final chat = await agents.sessions.attach('voice-1');
      final voice = VoiceSession.of(chat);

      await voice.end();

      await _until(() => router.commands.isNotEmpty);
      expect(router.commands.single['type'], 'close');
    });

    test('starting puts the agent on a call of its own and follows it', () async {
      final voice = await VoiceSession.start(agents, agent: 'support');

      final created = router.bodies.single;
      expect(created['agent'], 'support');
      expect(created['start_voice'], isTrue);
      expect(created.containsKey('call_id'), isFalse);
      expect(created.containsKey('text'), isFalse);
      expect(voice.session.isConnected.value, isTrue);
      expect(voice.call.value, isNull);
      await voice.end();
    });

    test('attaching reads the session rather than creating one', () async {
      final voice = await VoiceSession.attach(agents, 'voice-1');

      expect(voice.session.id, 'voice-1');
      expect(router.arrived.first, 'GET /v1/agents/sessions/voice-1');
      expect(router.bodies, isEmpty);
      await voice.end();
    });

    test('keeps why joining failed when the token could not be had', () async {
      final keyed = StreamAgents(url: router.url, customerId: 'acme', apiKey: 'stream-key')
        ..setUser(
          StreamUser(id: 'ada'),
          token: () async => throw const HttpException('backend unavailable'),
        );
      final voice = await VoiceSession.attach(keyed, 'voice-1');

      await voice.join();

      expect(
        voice.failure.value,
        isA<TransportException>().having((e) => e.cause, 'cause', isA<HttpException>()),
      );
      expect(voice.call.value, isNull);
      await voice.end();
      keyed.close();
    });

    test('joining needs the Stream app\'s key, which a customer id alone is not', () async {
      final voice = await VoiceSession.attach(agents, 'voice-1');

      await voice.join();

      expect(voice.failure.value, isA<ConfigurationException>());

      expect(voice.call.value, isNull);
      await voice.end();
    });

    test('a join with no user set joins nothing, and says to set one', () async {
      final keyed = StreamAgents(url: router.url, customerId: 'acme', apiKey: 'stream-key');
      final voice = await VoiceSession.attach(keyed, 'voice-1');

      await voice.join();

      expect(
        voice.failure.value,
        isA<ConfigurationException>().having((e) => e.message, 'message', contains('setUser')),
      );
      expect(voice.call.value, isNull);
      await voice.end();
      keyed.close();
    });

    test('a video client connected as somebody else joins no call of theirs', () async {
      final keyed = StreamAgents(url: router.url, customerId: 'acme', apiKey: 'stream-key')
        ..setUser(const StreamUser(id: 'ada'), token: () async => 'token');
      final bobs = video.StreamVideo.create(
        'stream-key',
        user: video.User.regular(userId: 'bob'),
        // A token shaped as one, unsigned: nothing here reaches Stream.
        userToken: 'eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJ1c2VyX2lkIjoiYm9iIn0.c2ln',
        options: video.StreamVideoOptions(autoConnect: false),
      );
      keyed.useVideo(bobs);
      final voice = await VoiceSession.attach(keyed, 'voice-1');

      await voice.join();

      expect(voice.failure.value, isA<ConfigurationException>());
      expect(voice.call.value, isNull);
      await voice.end();
      await bobs.dispose();
      keyed.close();
    });

    test('a video client still connected once the user signed out joins no call', () async {
      final keyed = StreamAgents(url: router.url, customerId: 'acme', apiKey: 'stream-key')
        ..setUser(const StreamUser(id: 'ada'), token: () async => 'token');
      final adas = video.StreamVideo.create(
        'stream-key',
        user: video.User.regular(userId: 'ada'),
        // A token shaped as one, unsigned: nothing here reaches Stream.
        userToken: 'eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJ1c2VyX2lkIjoiYWRhIn0.c2ln',
        options: video.StreamVideoOptions(autoConnect: false),
      );
      keyed
        ..useVideo(adas)
        ..clearUser();
      final voice = await VoiceSession.attach(keyed, 'voice-1');

      await voice.join();

      expect(
        voice.failure.value,
        isA<ConfigurationException>().having(
          (e) => e.message,
          'message',
          contains('connected as ada but no user is set'),
        ),
      );

      expect(voice.call.value, isNull);
      await voice.end();
      await adas.dispose();
      keyed.close();
    });

    test('the agent shows connecting before this device has joined', () async {
      final voice = await VoiceSession.attach(agents, 'voice-1');

      expect(voice.agentState.value, AIVoiceAgentState.connecting);
      await voice.end();
    });

    test('the agent shows idle once this device has left, not connecting', () async {
      final voice = await VoiceSession.attach(agents, 'voice-1');
      final shown = voice.agentState;

      await voice.leave();

      expect(shown.value, AIVoiceAgentState.idle);
    });

    test('leaves the camera alone before joining', () async {
      final voice = await VoiceSession.attach(agents, 'voice-1');

      await voice.setCameraEnabled(true);

      expect(voice.isCameraEnabled.value, isFalse);
      await voice.end();
    });

    test('turning the camera on before joining has no call to look through', () async {
      final voice = await VoiceSession.attach(agents, 'voice-1');

      await voice.setCameraEnabled(true);

      // ignore: invalid_use_of_internal_member
      expect(voice.session.camera, isNull);
      await voice.end();
    });

    test('leaving a session something else started leaves it running', () async {
      final voice = await VoiceSession.attach(agents, 'voice-1');

      await voice.leave();
      await Future<void>.delayed(const Duration(milliseconds: 50));

      expect(router.commands, isEmpty);
      expect(router.arrived, isNot(contains('POST /v1/agents/sessions/voice-1/stop')));
    });

    test('leaving a session something else started closes this device\'s socket', () async {
      final voice = await VoiceSession.attach(agents, 'voice-1');

      await voice.leave();

      await _until(() => router.sockets.single.closeCode != null);
      expect((voice.session.hasStopped, voice.session.failure.value), (true, null));
    });

    test('hanging up after leaving a session something else started still ends it', () async {
      final voice = await VoiceSession.attach(agents, 'voice-1');

      await voice.leave();
      await voice.end();

      final askedToClose = router.commands.any((command) => command['type'] == 'close');
      final stopped = router.arrived.contains('POST /v1/agents/sessions/voice-1/stop');
      expect(askedToClose || stopped, isTrue);
    });

    test('leaving while a join is under way wins: nothing is joined or failed', () async {
      final asked = Completer<void>();
      final token = Completer<String>();
      final keyed = StreamAgents(url: router.url, customerId: 'acme', apiKey: 'stream-key')
        ..setUser(
          StreamUser(id: 'ada'),
          token: () {
            asked.complete();
            return token.future;
          },
        );
      final voice = await VoiceSession.attach(keyed, 'voice-1');

      final joining = voice.join();
      await asked.future;
      await voice.leave();
      token.completeError(const HttpException('backend unavailable'));
      await joining;

      expect(voice.call.value, isNull);
      expect(voice.failure.value, isNull);
      keyed.close();
    });

    test('a join that failed can be tried again', () async {
      var attempt = 0;
      final keyed = StreamAgents(url: router.url, customerId: 'acme', apiKey: 'stream-key')
        ..setUser(
          StreamUser(id: 'ada'),
          token: () async => throw HttpException('backend unavailable (${++attempt})'),
        );
      final voice = await VoiceSession.attach(keyed, 'voice-1');
      await voice.join();

      await voice.join();

      expect(
        voice.failure.value,
        isA<TransportException>().having(
          (e) => e.cause,
          'cause',
          isA<HttpException>().having((e) => e.message, 'message', 'backend unavailable (2)'),
        ),
      );
      await voice.end();
      keyed.close();
    });

    for (final (how, over) in [
      ('leaving', (VoiceSession voice) => voice.leave()),
      ('hanging up', (VoiceSession voice) => voice.end()),
    ]) {
      test('a join after $how joins nothing, and says why', () async {
        final keyed = StreamAgents(url: router.url, customerId: 'acme', apiKey: 'stream-key')
          ..setUser(
            StreamUser(id: 'ada'),
            token: () async => throw const HttpException('backend unavailable'),
          );
        final voice = await VoiceSession.attach(keyed, 'voice-1');
        await over(voice);

        await voice.join();

        expect(
          voice.failure.value,
          isA<ConfigurationException>(),
          reason: 'a join after $how said nothing',
        );
        keyed.close();
      });
    }

    test('a join after leaving says why, even while an earlier join is still under way', () async {
      final asked = Completer<void>();
      final token = Completer<String>();
      final keyed = StreamAgents(url: router.url, customerId: 'acme', apiKey: 'stream-key')
        ..setUser(
          StreamUser(id: 'ada'),
          token: () {
            asked.complete();
            return token.future;
          },
        );
      final voice = await VoiceSession.attach(keyed, 'voice-1');
      final joining = voice.join();
      await asked.future;
      await voice.leave();

      await voice.join();

      expect(voice.failure.value, isA<ConfigurationException>());
      token.completeError(const HttpException('backend unavailable'));
      await joining;
      expect(
        voice.failure.value,
        isA<ConfigurationException>(),
        reason: 'the earlier join cleared it',
      );
      keyed.close();
    });

    test('a second join while one is under way says nothing', () async {
      final asked = Completer<void>();
      final token = Completer<String>();
      final keyed = StreamAgents(url: router.url, customerId: 'acme', apiKey: 'stream-key')
        ..setUser(
          StreamUser(id: 'ada'),
          token: () {
            asked.complete();
            return token.future;
          },
        );
      final voice = await VoiceSession.attach(keyed, 'voice-1');
      final joining = voice.join();
      await asked.future;

      await voice.join().timeout(
        const Duration(seconds: 1),
        onTimeout: () => fail('a second join waited on the first'),
      );

      expect(voice.failure.value, isNull);
      await voice.end();
      token.completeError(const HttpException('backend unavailable'));
      await joining;
      keyed.close();
    });

    test('a mute set before joining is kept', () async {
      final voice = await VoiceSession.attach(agents, 'voice-1');

      await voice.setMuted(true);

      expect(voice.isMuted.value, isTrue, reason: 'a mute before joining was dropped');
      await voice.end();
    });

    test('a mute outlasts leaving', () async {
      final voice = await VoiceSession.attach(agents, 'voice-1');
      await voice.setMuted(true);

      await voice.leave();

      expect(voice.isMuted.value, isTrue);
    });

    test('a mute set while the token is being fetched outlasts the join failing', () async {
      final asked = Completer<void>();
      final token = Completer<String>();
      final keyed = StreamAgents(url: router.url, customerId: 'acme', apiKey: 'stream-key')
        ..setUser(
          StreamUser(id: 'ada'),
          token: () {
            asked.complete();
            return token.future;
          },
        );
      final voice = await VoiceSession.attach(keyed, 'voice-1');
      final joining = voice.join();
      await asked.future;

      await voice.setMuted(true);
      token.completeError(const HttpException('backend unavailable'));
      await joining;

      expect(voice.isMuted.value, isTrue);
      await voice.end();
      keyed.close();
    });

    test('a join once its session has ended says why', () async {
      final keyed = StreamAgents(url: router.url, customerId: 'acme', apiKey: 'stream-key')
        ..setUser(
          StreamUser(id: 'ada'),
          token: () async => throw const HttpException('backend unavailable'),
        );
      final voice = await VoiceSession.attach(keyed, 'voice-1');
      await voice.session.close();

      await voice.join();

      expect(
        voice.failure.value,
        isA<ConfigurationException>().having(
          (e) => e.message,
          'message',
          contains('session has ended'),
        ),
      );
      keyed.close();
    });

    test('a join once its session socket stopped for good still tries to join', () async {
      final keyed = StreamAgents(url: router.url, customerId: 'acme', apiKey: 'stream-key')
        ..setUser(
          StreamUser(id: 'ada'),
          token: () async => throw const HttpException('backend unavailable'),
        );
      final voice = await VoiceSession.attach(keyed, 'voice-1');
      // A frame larger than any the router sends, which is not read and not opened again for.
      router.sockets.single.add('x' * (17 * 1024 * 1024));
      await _until(() => voice.session.failure.value != null);

      await voice.join();

      expect(
        voice.failure.value,
        isA<TransportException>().having((e) => e.cause, 'cause', isA<HttpException>()),
      );
      await voice.end();
      keyed.close();
    });

    test('leaving a session this device started ends it', () async {
      final voice = await VoiceSession.start(agents);

      await voice.leave();

      await _until(() => router.commands.isNotEmpty);
      expect(router.commands.single['type'], 'close');
    });

    test('hanging up ends the session, whoever started it', () async {
      final voice = await VoiceSession.attach(agents, 'voice-1');

      await voice.end();

      await _until(() => router.commands.isNotEmpty);
      expect(router.commands.single['type'], 'close');
    });
  });
}
