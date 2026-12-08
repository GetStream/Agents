import 'dart:async';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_voice/stream_agents_voice.dart';
import 'package:stream_video_flutter/stream_video_flutter.dart' as video;

import '../support/fake_router.dart';

Map<String, Object?> _voiceSessionJson({String callId = 'call-1'}) => {
  'id': 'voice-1',
  'call_id': callId,
  'call_type': 'default',
  'user_id': 'vision-agent',
  'agent_id': 'a1',
  'created_at': '2026-09-24T09:54:56.038055-06:00',
  'state': 'live',
  'mode': 'cascade',
  'modality': 'voice',
};

Future<void> _withEnv(
  Future<void> Function(VoiceTestRouter router, StreamAgents agents) body, {
  String apiKey = '',
  bool withUser = true,
  Future<String> Function()? token,
}) async {
  final router = await VoiceTestRouter.start()
    ..sessionOverride = _voiceSessionJson();
  final agents = StreamAgents(url: router.url, customerId: 'acme', apiKey: apiKey);
  if (withUser) {
    agents.setUser(const StreamUser(id: 'ada'), token: token ?? () async => 'token');
  }
  try {
    await body(router, agents);
  } finally {
    agents.close();
    await router.close();
  }
}

void main() {
  // The widget binding answers every HTTP request 400; these talk to a router on loopback.
  TestWidgetsFlutterBinding.ensureInitialized();
  HttpOverrides.global = null;

  group('VoiceSession', () {
    test('start, attach, and of create or wrap sessions and validate voice capability', () async {
      // Text-only session rejects VoiceSession.of.
      await _withEnv((router, agents) async {
        router.sessionOverride = _voiceSessionJson(callId: '');
        final chat = await agents.sessions.attach('voice-1');

        expect(
          () => VoiceSession.of(chat),
          throwsA(
            isA<ConfigurationException>().having(
              (e) => e.message,
              'message',
              contains('startVoice'),
            ),
          ),
        );
        await chat.detach();
      });

      // VoiceSession.of shares the existing session and socket.
      await _withEnv((router, agents) async {
        final chat = await agents.sessions.attach('voice-1');
        final voice = VoiceSession.of(chat);

        expect(voice.session, same(chat));
        expect(router.sockets, hasLength(1));
        await voice.end();
      });

      // VoiceSession.start creates a voice-only session and follows it.
      await _withEnv((router, agents) async {
        final voice = await VoiceSession.start(agents, agent: 'support');

        final created = router.createdBodies.single;
        expect(created['agent'], 'support');
        expect(created['start_voice'], isTrue);
        expect(created.containsKey('call_id'), isFalse);
        expect(created.containsKey('text'), isFalse);
        expect(voice.session.isConnected.value, isTrue);
        expect(voice.call.value, isNull);
        await voice.end();
      });

      // VoiceSession.attach reads an existing session rather than creating one.
      await _withEnv((router, agents) async {
        final voice = await VoiceSession.attach(agents, 'voice-1');

        expect(voice.session.id, 'voice-1');
        expect(router.arrived.first, 'GET /v1/agents/sessions/voice-1');
        expect(router.createdBodies, isEmpty);
        await voice.end();
      });
    });

    test('leave and end respect session ownership across start, attach, and of', () async {
      // Handed-over session: leave keeps it followed; end closes it.
      await _withEnv((router, agents) async {
        final chat = await agents.sessions.attach('voice-1');
        final voice = VoiceSession.of(chat);

        await voice.leave();
        await Future<void>.delayed(const Duration(milliseconds: 50));

        expect(chat.isConnected.value, isTrue);
        expect(router.commands, isEmpty);
        await chat.detach();
      });

      await _withEnv((router, agents) async {
        final chat = await agents.sessions.attach('voice-1');
        final voice = VoiceSession.of(chat);

        await voice.end();
        await waitUntil(() => router.commands.isNotEmpty);
        expect(router.commands.single['type'], 'close');
      });

      // Owned session (start): leave ends it.
      await _withEnv((router, agents) async {
        final voice = await VoiceSession.start(agents);

        await voice.leave();
        await waitUntil(() => router.commands.isNotEmpty);
        expect(router.commands.single['type'], 'close');
      });

      // Attached session: end closes it directly.
      await _withEnv((router, agents) async {
        final voice = await VoiceSession.attach(agents, 'voice-1');

        await voice.end();
        await waitUntil(() => router.commands.isNotEmpty);
        expect(router.commands.single['type'], 'close');
      });

      // Attached session: leave detaches local socket without stopping session; a later end stops it.
      await _withEnv((router, agents) async {
        final voice = await VoiceSession.attach(agents, 'voice-1');

        await voice.leave();
        await Future<void>.delayed(const Duration(milliseconds: 50));
        await waitUntil(() => router.sockets.single.closeCode != null);

        expect(router.commands, isEmpty);
        expect(router.arrived, isNot(contains('POST /v1/agents/sessions/voice-1/stop')));
        // ignore: invalid_use_of_internal_member
        expect((voice.session.hasStopped, voice.session.failure.value), (true, null));

        await voice.end();
        final askedToClose = router.commands.any((command) => command['type'] == 'close');
        final stopped = router.arrived.contains('POST /v1/agents/sessions/voice-1/stop');
        expect(askedToClose || stopped, isTrue);
      });
    });

    test('leave and dispose close all LiveValue streams cleanly and idempotently', () async {
      // Leaving closes all 8 LiveValue streams after emitting final ended state.
      await _withEnv((router, agents) async {
        final voice = await VoiceSession.attach(agents, 'voice-1');
        final done = <Completer<void>>[for (var i = 0; i < 8; i++) Completer<void>()];
        final agentStates = <AIVoiceAgentState>[];
        final presences = <VoicePresence>[];

        voice.call.stream.listen((_) {}, onDone: done[0].complete);
        voice.isMuted.stream.listen((_) {}, onDone: done[1].complete);
        voice.isCameraEnabled.stream.listen((_) {}, onDone: done[2].complete);
        voice.cameraFacing.stream.listen((_) {}, onDone: done[3].complete);
        voice.failure.stream.listen((_) {}, onDone: done[4].complete);
        voice.agentState.stream.listen(agentStates.add, onDone: done[5].complete);
        voice.presence.stream.listen(presences.add, onDone: done[6].complete);
        voice.caption.stream.listen((_) {}, onDone: done[7].complete);

        await voice.leave();
        await Future.wait(done.map((c) => c.future)).timeout(const Duration(seconds: 2));

        expect(agentStates.last, AIVoiceAgentState.idle);
        expect(
          presences.last,
          const VoicePresence(agentState: AIVoiceAgentState.idle, statusLabel: ''),
        );
        expect(voice.caption.value, isNull);
      });

      // dispose() is idempotent and closes all streams after a failed join while preserving failure.
      await _withEnv((router, agents) async {
        final voice = await VoiceSession.attach(agents, 'voice-1');
        final done = <Completer<void>>[for (var i = 0; i < 8; i++) Completer<void>()];

        voice.call.stream.listen((_) {}, onDone: done[0].complete);
        voice.isMuted.stream.listen((_) {}, onDone: done[1].complete);
        voice.isCameraEnabled.stream.listen((_) {}, onDone: done[2].complete);
        voice.cameraFacing.stream.listen((_) {}, onDone: done[3].complete);
        voice.failure.stream.listen((_) {}, onDone: done[4].complete);
        voice.agentState.stream.listen((_) {}, onDone: done[5].complete);
        voice.presence.stream.listen((_) {}, onDone: done[6].complete);
        voice.caption.stream.listen((_) {}, onDone: done[7].complete);

        await voice.join();
        expect(voice.failure.value, isA<ConfigurationException>());

        voice
          ..dispose()
          ..dispose();

        await Future.wait(done.map((c) => c.future)).timeout(const Duration(seconds: 2));
        expect(voice.agentState.value, AIVoiceAgentState.idle);
        expect(
          voice.presence.value,
          const VoicePresence(agentState: AIVoiceAgentState.idle, statusLabel: ''),
        );
        expect(voice.failure.value, isA<ConfigurationException>());
        await voice.session.detach();
      });

      // dispose() on handed-over session keeps underlying session open and closes lazy streams.
      await _withEnv((router, agents) async {
        final chat = await agents.sessions.attach('voice-1');
        final voice = VoiceSession.of(chat);
        final presenceDone = Completer<void>();

        voice.presence.stream.listen((_) {}, onDone: presenceDone.complete);

        voice.dispose();
        await presenceDone.future.timeout(const Duration(seconds: 2));
        expect(chat.isConnected.value, isTrue);

        final captionDone = Completer<void>();
        voice.caption.stream.listen((_) {}, onDone: captionDone.complete);
        await captionDone.future.timeout(const Duration(seconds: 2));

        await chat.detach();
      });
    });

    test(
      'pre-join mute persistence, camera/speaker no-ops, and lazy presence/caption states',
      () async {
        await _withEnv((router, agents) async {
          final voice = await VoiceSession.attach(agents, 'voice-1');

          // Lazy agentState, presence, and caption reflect pre-join state.
          final shown = voice.agentState;
          expect(shown.value, AIVoiceAgentState.connecting);
          expect(
            voice.presence.value,
            const VoicePresence(
              agentState: AIVoiceAgentState.connecting,
              statusLabel: 'Connecting',
            ),
          );
          expect(voice.caption.value, isNull);

          // Camera controls and speaker routing are safe no-ops before join.
          expect(voice.cameraFacing.value, CameraFacing.back);
          await voice.setCameraEnabled(true);
          expect(voice.isCameraEnabled.value, isFalse);
          // ignore: invalid_use_of_internal_member
          expect(voice.session.camera, isNull);
          await voice.switchCamera();
          await voice.setSpeakerEnabled(false);
          expect(voice.cameraFacing.value, CameraFacing.back);
          expect(voice.failure.value, isNull);

          // Mute state persists before join and across leave; ended state updates agentState.
          await voice.setMuted(true);
          expect(voice.isMuted.value, isTrue, reason: 'a mute before joining was dropped');
          await voice.leave();
          expect(voice.isMuted.value, isTrue);
          expect(shown.value, AIVoiceAgentState.idle);
        });

        final asked = Completer<void>();
        final token = Completer<String>();
        await _withEnv(
          (router, agents) async {
            final voice = await VoiceSession.attach(agents, 'voice-1');
            final joining = voice.join();
            await asked.future;

            await voice.setMuted(true);
            token.completeError(const HttpException('backend unavailable'));
            await joining;

            expect(voice.isMuted.value, isTrue);
            await voice.end();
          },
          apiKey: 'stream-key',
          token: () {
            asked.complete();
            return token.future;
          },
        );
      },
    );

    test(
      'join rejects missing apiKey, missing user, and mismatched or signed-out video clients',
      () async {
        // Missing API key (customerId alone is insufficient).
        await _withEnv((router, agents) async {
          final voice = await VoiceSession.attach(agents, 'voice-1');
          await voice.join();

          expect(voice.failure.value, isA<ConfigurationException>());
          expect(voice.call.value, isNull);
          await voice.end();
        });

        // Missing user.
        await _withEnv(
          (router, agents) async {
            final voice = await VoiceSession.attach(agents, 'voice-1');
            await voice.join();

            expect(
              voice.failure.value,
              isA<ConfigurationException>().having(
                (e) => e.message,
                'message',
                contains('setUser'),
              ),
            );
            expect(voice.call.value, isNull);
            await voice.end();
          },
          apiKey: 'stream-key',
          withUser: false,
        );

        // Video client connected as a different user.
        await _withEnv((router, agents) async {
          final bobs = video.StreamVideo.create(
            'stream-key',
            user: video.User.regular(userId: 'bob'),
            userToken: 'eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJ1c2VyX2lkIjoiYm9iIn0.c2ln',
            options: video.StreamVideoOptions(autoConnect: false),
          );
          agents.useVideo(bobs);
          final voice = await VoiceSession.attach(agents, 'voice-1');

          await voice.join();

          expect(voice.failure.value, isA<ConfigurationException>());
          expect(voice.call.value, isNull);
          await voice.end();
          await bobs.dispose();
        }, apiKey: 'stream-key');

        // Video client still connected after clearUser().
        await _withEnv((router, agents) async {
          final adas = video.StreamVideo.create(
            'stream-key',
            user: video.User.regular(userId: 'ada'),
            userToken: 'eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJ1c2VyX2lkIjoiYWRhIn0.c2ln',
            options: video.StreamVideoOptions(autoConnect: false),
          );
          agents
            ..useVideo(adas)
            ..clearUser();
          final voice = await VoiceSession.attach(agents, 'voice-1');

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
        }, apiKey: 'stream-key');
      },
    );

    test('join reports token fetch failures and allows retrying after failure', () async {
      var attempt = 0;
      await _withEnv(
        (router, agents) async {
          final voice = await VoiceSession.attach(agents, 'voice-1');

          await voice.join();
          expect(
            voice.failure.value,
            isA<TransportException>().having(
              (e) => e.cause,
              'cause',
              isA<HttpException>().having((e) => e.message, 'message', 'backend unavailable (1)'),
            ),
          );
          expect(voice.call.value, isNull);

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
        },
        apiKey: 'stream-key',
        token: () async => throw HttpException('backend unavailable (${++attempt})'),
      );
    });

    test(
      'join handles concurrency, leave-during-join races, and join after leave or end',
      () async {
        // Leaving while a join is under way wins: nothing is joined or failed.
        {
          final asked = Completer<void>();
          final token = Completer<String>();
          await _withEnv(
            (router, agents) async {
              final voice = await VoiceSession.attach(agents, 'voice-1');
              final joining = voice.join();
              await asked.future;
              await voice.leave();
              token.completeError(const HttpException('backend unavailable'));
              await joining;

              expect(voice.call.value, isNull);
              expect(voice.failure.value, isNull);
            },
            apiKey: 'stream-key',
            token: () {
              asked.complete();
              return token.future;
            },
          );
        }

        // Join after leave or end fails with ConfigurationException.
        for (final (how, over) in [
          ('leaving', (VoiceSession voice) => voice.leave()),
          ('hanging up', (VoiceSession voice) => voice.end()),
        ]) {
          await _withEnv(
            (router, agents) async {
              final voice = await VoiceSession.attach(agents, 'voice-1');
              await over(voice);

              await voice.join();

              expect(
                voice.failure.value,
                isA<ConfigurationException>(),
                reason: 'a join after $how said nothing',
              );
            },
            apiKey: 'stream-key',
            token: () async => throw const HttpException('backend unavailable'),
          );
        }

        // Join after leaving says why even while an earlier join is still under way.
        {
          final asked = Completer<void>();
          final token = Completer<String>();
          await _withEnv(
            (router, agents) async {
              final voice = await VoiceSession.attach(agents, 'voice-1');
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
            },
            apiKey: 'stream-key',
            token: () {
              asked.complete();
              return token.future;
            },
          );
        }

        // A second join while one is under way returns immediately without failing.
        {
          final asked = Completer<void>();
          final token = Completer<String>();
          await _withEnv(
            (router, agents) async {
              final voice = await VoiceSession.attach(agents, 'voice-1');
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
            },
            apiKey: 'stream-key',
            token: () {
              asked.complete();
              return token.future;
            },
          );
        }
      },
    );

    test(
      'join rejects ended sessions but still attempts join after permanent socket error',
      () async {
        // Closed session reports ConfigurationException.
        await _withEnv(
          (router, agents) async {
            final voice = await VoiceSession.attach(agents, 'voice-1');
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
          },
          apiKey: 'stream-key',
          token: () async => throw const HttpException('backend unavailable'),
        );

        // Permanent socket error (oversized frame) still allows attempting join.
        await _withEnv(
          (router, agents) async {
            final voice = await VoiceSession.attach(agents, 'voice-1');
            router.sockets.single.sendRaw('x' * (17 * 1024 * 1024));
            await waitUntil(() => voice.session.failure.value != null);

            await voice.join();

            expect(
              voice.failure.value,
              isA<TransportException>().having((e) => e.cause, 'cause', isA<HttpException>()),
            );
            await voice.end();
          },
          apiKey: 'stream-key',
          token: () async => throw const HttpException('backend unavailable'),
        );
      },
    );
  });
}
