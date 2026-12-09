import 'dart:async';

import 'package:stream_agents_core/stream_agents_core.dart';
import 'package:test/test.dart';

/// Stands in for a Stream client: something with an identity of its own, connected as a user.
final class _Peer {
  _Peer(this.user);

  final String user;
  bool connected = true;
}

/// What a chat or video package opens and closes: every peer it built, and whether it is
/// still connected.
final class _Peers {
  final built = <_Peer>[];

  Future<_Peer> open(StreamCredentials credentials) async {
    await Future<void>.delayed(const Duration(milliseconds: 10));
    final peer = _Peer(credentials.user.id);
    built.add(peer);
    return peer;
  }

  Future<void> disconnect(_Peer peer) async => peer.connected = false;
}

Backend _signedIn(String user) =>
    Backend(url: Uri.parse('http://localhost'), apiKey: 'key')
      ..setUser(StreamUser(id: user), token: () async => 'token-for-$user');

/// Waits until [done], failing after a deadline rather than hanging.
Future<void> _until(bool Function() done) async {
  final deadline = DateTime.now().add(const Duration(seconds: 5));
  while (!done()) {
    if (DateTime.now().isAfter(deadline)) {
      fail('timed out');
    }
    await Future<void>.delayed(const Duration(milliseconds: 5));
  }
}

void main() {
  group('Stream clients', () {
    test(
      'lazy creation, sharing across concurrent sessions, separation, and retry on failure',
      () async {
        // Sessions asking concurrently share one client per kind; chat and video are distinct.
        final peers = _Peers();
        final backend = _signedIn('john');
        final chats = await Future.wait([
          for (var i = 0; i < 3; i++)
            backend.shared('chat', open: peers.open, disconnect: peers.disconnect),
        ]);
        final video = await backend.shared('video', open: peers.open, disconnect: peers.disconnect);

        expect(chats.every((client) => identical(client, chats.first)), isTrue);
        expect(identical(chats.first, video), isFalse);
        expect(peers.built, hasLength(2));

        // A client that failed to open is not cached and is opened again on the next request.
        var tries = 0;
        final retrying = _signedIn('john');
        Future<_Peer> flakyOpen(StreamCredentials credentials) async {
          if (++tries == 1) {
            throw StateError('offline');
          }
          return _Peer(credentials.user.id);
        }

        await expectLater(
          retrying.shared('chat', open: flakyOpen, disconnect: (_) async {}),
          throwsStateError,
        );
        final peer = await retrying.shared('chat', open: flakyOpen, disconnect: (_) async {});
        expect((peer.user, tries), ('john', 2));
      },
    );

    test(
      'credential resolution for apiKey, customerId, guests, and missing configuration',
      () async {
        // Refuses without a Stream key or without a user.
        final noKey = Backend(url: Uri.parse('http://localhost'), customerId: 'acme')
          ..setUser(const StreamUser(id: 'john'), token: () async => 'token');
        final noUser = Backend(apiKey: 'key');
        expect(noKey.streamCredentials, throwsA(isA<ConfigurationException>()));
        expect(noUser.streamCredentials, throwsA(isA<ConfigurationException>()));

        // Beside a customer id, apiKey supplies Stream credentials.
        final both = Backend(
          url: Uri.parse('http://localhost'),
          customerId: 'acme',
          apiKey: 'stream-key',
        )..setUser(const StreamUser(id: 'john'), token: () async => 'token-for-john');
        final bothCreds = await both.streamCredentials();
        expect([bothCreds.apiKey, bothCreds.token], ['stream-key', 'token-for-john']);

        // Carries user name and image through credentials.
        final profile = Backend(apiKey: 'key')
          ..setUser(
            const StreamUser(id: 'ada', name: 'Ada', image: 'https://example.com/ada.png'),
            token: () async => 'token',
          );
        expect(
          (await profile.streamCredentials()).user,
          const StreamUser(id: 'ada', name: 'Ada', image: 'https://example.com/ada.png'),
        );

        // Guests carry their name when set, and clear it when another guest has none.
        final guestBackend = Backend(apiKey: 'key')
          ..setGuest(const Guest(id: 'guest-1', token: 'guest-token', name: 'Ada'));
        final namedGuest = await guestBackend.streamCredentials();
        expect(
          (namedGuest.user, namedGuest.token),
          (const StreamUser(id: 'guest-1', name: 'Ada'), 'guest-token'),
        );
        guestBackend.setGuest(const Guest(id: 'guest-2', token: 'other-token'));
        final unnamedGuest = await guestBackend.streamCredentials();
        expect(
          (unnamedGuest.user, unnamedGuest.token),
          (const StreamUser(id: 'guest-2'), 'other-token'),
        );

        // After clearUser, credentials and shared clients are refused without building anything.
        final peers = _Peers();
        final cleared = _signedIn('john')..clearUser();
        expect(cleared.streamCredentials, throwsA(isA<ConfigurationException>()));
        await expectLater(
          cleared.shared('chat', open: peers.open, disconnect: peers.disconnect),
          throwsA(isA<ConfigurationException>()),
        );
        expect(peers.built, isEmpty);
      },
    );

    test(
      'setUser, clearUser, and forgetGuest client invalidation and stale token dropping',
      () async {
        // Same user with a new token keeps their existing client connected.
        final samePeers = _Peers();
        final sameAgents = StreamAgents.withBackend(_signedIn('john'));
        final kept = await sameAgents.backend.shared(
          'chat',
          open: samePeers.open,
          disconnect: samePeers.disconnect,
        );
        sameAgents.setUser(const StreamUser(id: 'john'), token: () async => 'another-token');
        final stillKept = await sameAgents.backend.shared(
          'chat',
          open: samePeers.open,
          disconnect: samePeers.disconnect,
        );
        expect(stillKept, same(kept));
        expect(kept.connected, isTrue);

        // Switching users updates credentials, and a late token for the previous user is never kept.
        final johns = Completer<String>();
        final switching = Backend(apiKey: 'key')
          ..setUser(const StreamUser(id: 'john'), token: () => johns.future);
        final forJohn = switching.streamCredentials();
        switching.setUser(const StreamUser(id: 'jane'), token: () async => 'token-for-jane');
        johns.complete('token-for-john');
        await forJohn;
        final forJane = await switching.streamCredentials();
        expect((forJane.user.id, forJane.token), ('jane', 'token-for-jane'));

        // Signing out disconnects all built clients; signing back in as the same user opens anew.
        final outPeers = _Peers();
        final outAgents = StreamAgents.withBackend(_signedIn('john'));
        final chat = await outAgents.backend.shared(
          'chat',
          open: outPeers.open,
          disconnect: outPeers.disconnect,
        );
        final video = await outAgents.backend.shared(
          'video',
          open: outPeers.open,
          disconnect: outPeers.disconnect,
        );
        outAgents.clearUser();
        await _until(() => !chat.connected && !video.connected);

        outAgents.setUser(const StreamUser(id: 'john'), token: () async => 'token-for-john');
        final reopened = await outAgents.backend.shared(
          'chat',
          open: outPeers.open,
          disconnect: outPeers.disconnect,
        );
        expect(reopened, isNot(same(chat)));
        expect([chat.connected, reopened.connected], [false, true]);

        // Forgetting the guest also disconnects built clients.
        final guestPeers = _Peers();
        final guestAgents = StreamAgents.withBackend(_signedIn('john'));
        final guestChat = await guestAgents.backend.shared(
          'chat',
          open: guestPeers.open,
          disconnect: guestPeers.disconnect,
        );
        await guestAgents.forgetGuest(MemoryGuestStore());
        await _until(() => !guestChat.connected);
      },
    );

    test(
      'token caching, concurrent refresh single-flight, and streamTokenRenewer coordination',
      () async {
        // Token is fetched once, cached, and re-fetched only on refresh.
        var asked = 0;
        final backend = Backend(apiKey: 'key')
          ..setUser(const StreamUser(id: 'john'), token: () async => 'token-${++asked}');
        final first = await backend.streamCredentials();
        final again = await backend.streamCredentials();
        final refreshed = await backend.streamCredentials(refresh: true);
        expect([first.apiKey, first.user.id, first.token], ['key', 'john', 'token-1']);
        expect(again.token, 'token-1');
        expect(refreshed.token, 'token-2');

        // Two clients renewing the same expired token share one renewal, and a second expiry on the
        // same renewer fetches a fresh token.
        final renewChat = backend.streamTokenRenewer(refreshed.token);
        final renewVideo = backend.streamTokenRenewer(refreshed.token);
        expect([await renewChat(), await renewVideo()], ['token-3', 'token-3']);
        expect(await renewChat(), 'token-4');

        // Two concurrent refreshes single-flight into one token fetch.
        var concurrentAsked = 0;
        final concurrent = Backend(apiKey: 'key')
          ..setUser(
            const StreamUser(id: 'john'),
            token: () async {
              final count = ++concurrentAsked;
              await Future<void>.delayed(const Duration(milliseconds: 20));
              return 'token-$count';
            },
          );
        await concurrent.streamCredentials();
        final [chat, video] = await Future.wait([
          concurrent.streamCredentials(refresh: true),
          concurrent.streamCredentials(refresh: true),
        ]);
        expect([chat.token, video.token], ['token-2', 'token-2']);
        expect(concurrentAsked, 2);
      },
    );

    test(
      'external clients given by the app need no apiKey and survive user changes and disconnects',
      () async {
        // Handed-over client works without an apiKey.
        final noKeyPeers = _Peers();
        final handed = _Peer('john');
        final local = Backend(url: Uri.parse('http://localhost'), customerId: 'acme')
          ..setUser(const StreamUser(id: 'john'), token: () async => 'token')
          ..give('chat', handed);
        expect(
          await local.shared('chat', open: noKeyPeers.open, disconnect: noKeyPeers.disconnect),
          same(handed),
        );

        // Handed-over client is reused across calls and user changes, and stays connected after
        // disconnect() and close().
        final peers = _Peers();
        final agents = StreamAgents.withBackend(_signedIn('john'));
        final mine = _Peer('john');
        agents.backend.give('chat', mine);

        final first = await agents.backend.shared(
          'chat',
          open: peers.open,
          disconnect: peers.disconnect,
        );
        agents.setUser(const StreamUser(id: 'jane'), token: () async => 'token-for-jane');
        final second = await agents.backend.shared(
          'chat',
          open: peers.open,
          disconnect: peers.disconnect,
        );
        await agents.disconnect();
        agents.close();

        expect(identical(first, mine) && identical(second, mine), isTrue);
        expect(peers.built, isEmpty);
        expect(mine.connected, isTrue);
      },
    );

    test(
      'user transitions serialize disconnects and cancel in-flight opens on change or sign-out',
      () async {
        // Another user's client opens only after the previous user's disconnect finishes.
        final connected = <String>{};
        var overlapped = false;
        Future<_Peer> trackedOpen(StreamCredentials credentials) async {
          if (connected.isNotEmpty) {
            overlapped = true;
          }
          connected.add(credentials.user.id);
          return _Peer(credentials.user.id);
        }

        Future<void> slowDisconnect(_Peer peer) async {
          await Future<void>.delayed(const Duration(milliseconds: 50));
          connected.remove(peer.user);
          peer.connected = false;
        }

        final serialized = _signedIn('john');
        final john = await serialized.shared(
          'video',
          open: trackedOpen,
          disconnect: slowDisconnect,
        );
        serialized.setUser(const StreamUser(id: 'jane'), token: () async => 'token-for-jane');
        final jane = await serialized.shared(
          'video',
          open: trackedOpen,
          disconnect: slowDisconnect,
        );
        expect((jane.user, john.connected, overlapped), ('jane', false, false));
        expect(connected, {'jane'});

        // Another user's client also waits for an in-flight agents.disconnect() before opening.
        connected.clear();
        overlapped = false;
        final discAgents = StreamAgents.withBackend(_signedIn('john'));
        await discAgents.backend.shared('video', open: trackedOpen, disconnect: slowDisconnect);
        final disconnecting = discAgents.disconnect();
        discAgents
          ..clearUser()
          ..setUser(const StreamUser(id: 'jane'), token: () async => 'token-for-jane');
        final janeAfterDisc = await discAgents.backend.shared(
          'video',
          open: trackedOpen,
          disconnect: slowDisconnect,
        );
        await disconnecting;
        expect((janeAfterDisc.user, overlapped), ('jane', false));

        // A client let go while waiting for the last user's disconnect is never opened.
        final opened = <String>[];
        final skipped = _signedIn('john');
        Future<_Peer> recordingOpen(StreamCredentials credentials) async {
          opened.add(credentials.user.id);
          return _Peer(credentials.user.id);
        }

        await skipped.shared('chat', open: recordingOpen, disconnect: slowDisconnect);
        skipped.setUser(const StreamUser(id: 'jane'), token: () async => 'token-for-jane');
        final janeWaiting = expectLater(
          skipped.shared('chat', open: recordingOpen, disconnect: slowDisconnect),
          throwsA(isA<ConfigurationException>()),
        );
        skipped.setUser(const StreamUser(id: 'bob'), token: () async => 'token-for-bob');
        final bob = await skipped.shared('chat', open: recordingOpen, disconnect: slowDisconnect);
        await janeWaiting;
        expect(bob.user, 'bob');
        expect(opened, ['john', 'bob']);

        // A session waiting while clients are disconnected is rejected and the built peer closed.
        final discPeers = _Peers();
        final discBackend = _signedIn('john');
        final refusedOnDisc = expectLater(
          discBackend.shared('chat', open: discPeers.open, disconnect: discPeers.disconnect),
          throwsA(isA<ConfigurationException>()),
        );
        await discBackend.disconnectStream();
        await refusedOnDisc;
        expect(discPeers.built.single.connected, isFalse);

        // A client opening as the user changes opens for the original user, rejects the waiter,
        // and disconnects once open.
        final changeCreds = <StreamCredentials>[];
        final changePeers = _Peers();
        final changing = _signedIn('john');
        final waitingChange = expectLater(
          changing.shared(
            'chat',
            open: (credentials) {
              changeCreds.add(credentials);
              return changePeers.open(credentials);
            },
            disconnect: changePeers.disconnect,
          ),
          throwsA(isA<ConfigurationException>()),
        );
        changing.setUser(const StreamUser(id: 'jane'), token: () async => 'token-for-jane');
        await waitingChange;
        await _until(() => changePeers.built.length == 1 && !changePeers.built.single.connected);
        expect([for (final c in changeCreds) (c.user.id, c.token)], [('john', 'token-for-john')]);

        // A client opening as the user signs out rejects the waiter and disconnects once open.
        final signOutPeers = _Peers();
        final signingOut = _signedIn('john');
        final waitingSignOut = expectLater(
          signingOut.shared('chat', open: signOutPeers.open, disconnect: signOutPeers.disconnect),
          throwsA(isA<ConfigurationException>()),
        );
        signingOut.clearUser();
        await waitingSignOut;
        await _until(() => signOutPeers.built.length == 1 && !signOutPeers.built.single.connected);
      },
    );

    test(
      'disconnect failures report uncaught errors without blocking other clients or next users',
      () async {
        // An Error or Exception thrown during disconnect is reported as uncaught in the zone,
        // still disconnects subsequent clients, and never stalls the next user's client.
        for (final failure in <Object>[
          StateError('bye failed'),
          const SocketClosedException(1006, 'gone'),
        ]) {
          final peers = _Peers();
          final reported = <Object>[];
          final backend = _signedIn('john');
          await backend.shared(
            'chat',
            open: peers.open,
            disconnect: (_) => Future<void>.error(failure),
          );
          final video = await backend.shared(
            'video',
            open: peers.open,
            disconnect: peers.disconnect,
          );

          // Only the user switch runs in the zone so expectations below still fail normally.
          runZonedGuarded(
            () =>
                backend.setUser(const StreamUser(id: 'jane'), token: () async => 'token-for-jane'),
            (error, _) => reported.add(error),
          );
          final jane = await backend.shared('chat', open: peers.open, disconnect: peers.disconnect);

          expect(jane.user, 'jane');
          expect(video.connected, isFalse);
          expect(reported, [same(failure)]);
        }
      },
      timeout: const Timeout(Duration(seconds: 5)),
    );

    test(
      'StreamUser, StreamCredentials, and Guest validate inputs, redact tokens, and clean up',
      () async {
        // Validation assertions for empty ids and tokens.
        expect(() => StreamUser(id: ''), throwsA(isA<AssertionError>()));
        expect(() => Guest(id: '', token: 't1'), throwsA(isA<AssertionError>()));
        expect(() => Guest(id: 'guest-1', token: ''), throwsA(isA<AssertionError>()));

        // Redacted toString and value equality / hashCode.
        final credsBackend = Backend(apiKey: 'key')
          ..setUser(
            const StreamUser(id: 'ada', name: 'Ada'),
            token: () async => 'secret-token',
          );
        final creds = await credsBackend.streamCredentials();
        const sameCreds = StreamCredentials(
          apiKey: 'key',
          user: StreamUser(id: 'ada', name: 'Ada'),
          token: 'secret-token',
        );
        expect(creds, sameCreds);
        expect(creds.hashCode, sameCreds.hashCode);
        expect(creds.user.hashCode, sameCreds.user.hashCode);
        expect('$creds', allOf(contains('ada'), contains('key'), isNot(contains('secret-token'))));
        expect(
          '${const Guest(id: 'guest-1', token: 'secret-token', name: 'Ada')}',
          allOf(contains('guest-1'), contains('[redacted]'), isNot(contains('secret-token'))),
        );

        // disconnect() awaits an in-flight clearUser() disconnect.
        final signOutAgents = StreamAgents.withBackend(_signedIn('john'));
        final john = await signOutAgents.backend.shared(
          'chat',
          open: (credentials) async => _Peer(credentials.user.id),
          disconnect: (peer) async {
            await Future<void>.delayed(const Duration(milliseconds: 50));
            peer.connected = false;
          },
        );
        signOutAgents.clearUser();
        await signOutAgents.disconnect();
        expect(john.connected, isFalse);

        // disconnect() closes built clients so the next session opens anew, and close() finishes up.
        final peers = _Peers();
        final agents = StreamAgents.withBackend(_signedIn('john'));
        final first = await agents.backend.shared(
          'chat',
          open: peers.open,
          disconnect: peers.disconnect,
        );
        await agents.disconnect();
        final second = await agents.backend.shared(
          'chat',
          open: peers.open,
          disconnect: peers.disconnect,
        );
        agents.close();

        expect(identical(first, second), isFalse);
        expect([for (final peer in peers.built) peer.connected], [false, true]);
      },
    );
  });
}
