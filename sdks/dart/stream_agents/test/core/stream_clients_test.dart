import 'dart:async';

import 'package:test/test.dart';
import 'package:stream_agents/src/core/core.dart';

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
    test('the token is asked for once, and again only on a refresh', () async {
      var asked = 0;
      final backend = Backend(apiKey: 'key')
        ..setUser(StreamUser(id: 'john'), token: () async => 'token-${++asked}');

      final first = await backend.streamCredentials();
      final again = await backend.streamCredentials();
      final refreshed = await backend.streamCredentials(refresh: true);

      expect([first.apiKey, first.user.id, first.token], ['key', 'john', 'token-1']);
      expect(again.token, 'token-1');
      expect(refreshed.token, 'token-2');
    });

    test('a client renewing a token another client already renewed is handed that one', () async {
      var asked = 0;
      final backend = Backend(apiKey: 'key')
        ..setUser(StreamUser(id: 'john'), token: () async => 'token-${++asked}');
      final first = (await backend.streamCredentials()).token;
      final renewChat = backend.streamTokenRenewer(first);
      final renewVideo = backend.streamTokenRenewer(first);

      final chat = await renewChat();
      final video = await renewVideo();

      expect([chat, video], ['token-2', 'token-2']);
    });

    test('a client whose renewed token expired too is handed a fresh one', () async {
      var asked = 0;
      final backend = Backend(apiKey: 'key')
        ..setUser(StreamUser(id: 'john'), token: () async => 'token-${++asked}');
      final renew = backend.streamTokenRenewer((await backend.streamCredentials()).token);

      await renew();

      expect(await renew(), 'token-3');
    });

    test('two clients refreshing at once fetch one token', () async {
      var asked = 0;
      final backend = Backend(apiKey: 'key')
        ..setUser(
          StreamUser(id: 'john'),
          token: () async {
            final count = ++asked;
            await Future<void>.delayed(const Duration(milliseconds: 20));
            return 'token-$count';
          },
        );
      await backend.streamCredentials();

      final [chat, video] = await Future.wait([
        backend.streamCredentials(refresh: true),
        backend.streamCredentials(refresh: true),
      ]);

      expect([chat.token, video.token], ['token-2', 'token-2']);
      expect(asked, 2);
    });

    test('refuses without a Stream key or a user, before asking for anything', () {
      final local = Backend(url: Uri.parse('http://localhost'), customerId: 'acme')
        ..setUser(StreamUser(id: 'john'), token: () async => 'token');
      final nobody = Backend(apiKey: 'key');

      expect(local.streamCredentials, throwsA(isA<ConfigurationException>()));
      expect(nobody.streamCredentials, throwsA(isA<ConfigurationException>()));
    });

    test('a client handed over needs no Stream key', () async {
      final peers = _Peers();
      final handed = _Peer('john');
      final backend = Backend(url: Uri.parse('http://localhost'), customerId: 'acme')
        ..setUser(StreamUser(id: 'john'), token: () async => 'token')
        ..give('chat', handed);

      final client = await backend.shared('chat', open: peers.open, disconnect: peers.disconnect);

      expect(client, same(handed));
    });

    test("beside a customer id the key is Stream's", () async {
      final local = Backend(
        url: Uri.parse('http://localhost'),
        customerId: 'acme',
        apiKey: 'stream-key',
      )..setUser(StreamUser(id: 'john'), token: () async => 'token-for-john');

      final credentials = await local.streamCredentials();

      expect([credentials.apiKey, credentials.token], ['stream-key', 'token-for-john']);
    });

    test('sessions asking at once share one client', () async {
      final peers = _Peers();
      final backend = _signedIn('john');

      final clients = await Future.wait([
        for (var i = 0; i < 3; i++)
          backend.shared('chat', open: peers.open, disconnect: peers.disconnect),
      ]);

      expect(peers.built, hasLength(1));
      expect(clients.every((client) => identical(client, clients.first)), isTrue);
    });

    test('a session waiting while the clients are disconnected is not handed one', () async {
      final peers = _Peers();
      final backend = _signedIn('john');

      final refused = expectLater(
        backend.shared('chat', open: peers.open, disconnect: peers.disconnect),
        throwsA(isA<ConfigurationException>()),
      );
      await backend.disconnectStream();

      await refused;
      expect(peers.built.single.connected, isFalse);
    });

    test('chat and video are a client each', () async {
      final peers = _Peers();
      final backend = _signedIn('john');

      final chat = await backend.shared('chat', open: peers.open, disconnect: peers.disconnect);
      final video = await backend.shared('video', open: peers.open, disconnect: peers.disconnect);

      expect(identical(chat, video), isFalse);
      expect(peers.built, hasLength(2));
    });

    test('a client that failed to open is opened again', () async {
      var tries = 0;
      final backend = _signedIn('john');
      Future<_Peer> open(StreamCredentials credentials) async {
        if (++tries == 1) {
          throw StateError('offline');
        }
        return _Peer(credentials.user.id);
      }

      await expectLater(
        backend.shared('chat', open: open, disconnect: (_) async {}),
        throwsStateError,
      );
      final peer = await backend.shared('chat', open: open, disconnect: (_) async {});

      expect(peer.user, 'john');
      expect(tries, 2);
    });

    test("another user's client opens once the last user's is disconnected", () async {
      final connected = <String>{};
      var overlapped = false;
      Future<_Peer> open(StreamCredentials credentials) async {
        if (connected.isNotEmpty) {
          overlapped = true;
        }
        connected.add(credentials.user.id);
        return _Peer(credentials.user.id);
      }

      Future<void> disconnect(_Peer peer) async {
        // A Stream client says goodbye over the network before it is disconnected.
        await Future<void>.delayed(const Duration(milliseconds: 50));
        connected.remove(peer.user);
        peer.connected = false;
      }

      final backend = _signedIn('john');

      final john = await backend.shared('video', open: open, disconnect: disconnect);
      backend.setUser(const StreamUser(id: 'jane'), token: () async => 'token-for-jane');
      final jane = await backend.shared('video', open: open, disconnect: disconnect);

      expect(jane.user, 'jane');
      expect(john.connected, isFalse);
      expect(overlapped, isFalse, reason: "jane's client opened while john's was connected");
      expect(connected, {'jane'});
    });

    test("another user's client opens once a disconnect under way has finished", () async {
      final connected = <String>{};
      var overlapped = false;
      Future<_Peer> open(StreamCredentials credentials) async {
        if (connected.isNotEmpty) {
          overlapped = true;
        }
        connected.add(credentials.user.id);
        return _Peer(credentials.user.id);
      }

      Future<void> disconnect(_Peer peer) async {
        await Future<void>.delayed(const Duration(milliseconds: 50));
        connected.remove(peer.user);
        peer.connected = false;
      }

      final agents = StreamAgents.withBackend(_signedIn('john'));
      await agents.backend.shared('video', open: open, disconnect: disconnect);

      final disconnecting = agents.disconnect();
      agents
        ..clearUser()
        ..setUser(const StreamUser(id: 'jane'), token: () async => 'token-for-jane');
      final jane = await agents.backend.shared('video', open: open, disconnect: disconnect);
      await disconnecting;

      expect(jane.user, 'jane');
      expect(overlapped, isFalse, reason: "jane's client opened while john's was connected");
    });

    test('a new token for the same user keeps their clients', () async {
      final peers = _Peers();
      final agents = StreamAgents.withBackend(_signedIn('john'));

      final first = await agents.backend.shared(
        'chat',
        open: peers.open,
        disconnect: peers.disconnect,
      );
      agents.setUser(const StreamUser(id: 'john'), token: () async => 'another-token');
      final second = await agents.backend.shared(
        'chat',
        open: peers.open,
        disconnect: peers.disconnect,
      );

      expect(second, same(first));
      expect(first.connected, isTrue);
    });

    test("a client let go while it waits for the last user's disconnect is never opened", () async {
      final opened = <String>[];
      Future<_Peer> open(StreamCredentials credentials) async {
        opened.add(credentials.user.id);
        return _Peer(credentials.user.id);
      }

      Future<void> disconnect(_Peer peer) async {
        await Future<void>.delayed(const Duration(milliseconds: 50));
        peer.connected = false;
      }

      final backend = _signedIn('john');
      await backend.shared('chat', open: open, disconnect: disconnect);
      backend.setUser(const StreamUser(id: 'jane'), token: () async => 'token-for-jane');

      final jane = expectLater(
        backend.shared('chat', open: open, disconnect: disconnect),
        throwsA(isA<ConfigurationException>()),
      );
      backend.setUser(const StreamUser(id: 'bob'), token: () async => 'token-for-bob');
      final bob = await backend.shared('chat', open: open, disconnect: disconnect);

      await jane;
      expect(bob.user, 'bob');
      expect(opened, ['john', 'bob']);
    });

    test('a goodbye that throws an Error is reported as uncaught', () async {
      final peers = _Peers();
      final reported = <Object>[];
      final backend = _signedIn('john');
      await backend.shared(
        'chat',
        open: peers.open,
        disconnect: (_) async => throw StateError('bye failed'),
      );
      // Only the sign-in runs in the zone, so the disconnect it starts reports there, and a
      // failed expectation below still fails the test rather than vanishing into it.
      runZonedGuarded(
        () => backend.setUser(const StreamUser(id: 'jane'), token: () async => 'token-for-jane'),
        (error, _) => reported.add(error),
      );
      await backend.disconnectStream();

      expect(reported, [isA<StateError>()]);
    });

    test('a goodbye that throws an Exception is reported as uncaught', () async {
      final peers = _Peers();
      final reported = <Object>[];
      final backend = _signedIn('john');
      await backend.shared(
        'chat',
        open: peers.open,
        disconnect: (_) async => throw const SocketClosedException(1006, 'gone'),
      );
      runZonedGuarded(
        () => backend.setUser(const StreamUser(id: 'jane'), token: () async => 'token-for-jane'),
        (error, _) => reported.add(error),
      );
      await backend.disconnectStream();

      expect(reported, [isA<SocketClosedException>()]);
    });

    test('a goodbye that throws leaves the next client to be disconnected all the same', () async {
      final peers = _Peers();
      final backend = _signedIn('john');
      await backend.shared(
        'chat',
        open: peers.open,
        disconnect: (_) async => throw const SocketClosedException(1006, 'gone'),
      );
      final video = await backend.shared('video', open: peers.open, disconnect: peers.disconnect);
      runZonedGuarded(backend.clearUser, (_, _) {});
      await backend.disconnectStream();

      expect(video.connected, isFalse);
    });

    test(
      "the next user's client opens even when the last user's goodbye throws an Error",
      () async {
        final peers = _Peers();
        final backend = _signedIn('john');
        await backend.shared(
          'chat',
          open: peers.open,
          disconnect: (_) async => throw StateError('bye failed'),
        );
        runZonedGuarded(
          () => backend.setUser(const StreamUser(id: 'jane'), token: () async => 'token-for-jane'),
          (_, _) {},
        );
        final jane = await backend.shared('chat', open: peers.open, disconnect: peers.disconnect);

        expect(jane.user, 'jane');
      },
      // An Error that stalled the disconnect would stall the next opening for good.
      timeout: const Timeout(Duration(seconds: 5)),
    );

    test(
      "the next user's client opens even when the last user's goodbye throws an Exception",
      () async {
        final peers = _Peers();
        final backend = _signedIn('john');

        await backend.shared(
          'chat',
          open: peers.open,
          disconnect: (_) async => throw const SocketClosedException(1006, 'gone'),
        );
        runZonedGuarded(
          () => backend.setUser(const StreamUser(id: 'jane'), token: () async => 'token-for-jane'),
          (_, _) {},
        );
        final jane = await backend.shared('chat', open: peers.open, disconnect: peers.disconnect);

        expect(jane.user, 'jane');
      },
    );

    test("the app's own client is used, kept, and left connected", () async {
      final peers = _Peers();
      final agents = StreamAgents.withBackend(_signedIn('john'));
      final mine = _Peer('john');
      agents.backend.give('chat', mine);

      final first = await agents.backend.shared(
        'chat',
        open: peers.open,
        disconnect: peers.disconnect,
      );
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
    });

    test("the app's own client is kept when the user changes", () async {
      final peers = _Peers();
      final backend = _signedIn('john');
      final mine = _Peer('jane');
      backend.give('chat', mine);

      backend.setUser(const StreamUser(id: 'jane'), token: () async => 'token-for-jane');
      final used = await backend.shared('chat', open: peers.open, disconnect: peers.disconnect);

      expect(used, same(mine));
      expect(peers.built, isEmpty);
    });

    test('a client opening as the user changes opens for the user it was asked for', () async {
      final opened = <StreamCredentials>[];
      final backend = _signedIn('john');

      backend
          .shared(
            'chat',
            open: (credentials) async {
              opened.add(credentials);
              return _Peer(credentials.user.id);
            },
            disconnect: (_) async {},
          )
          .ignore();
      backend.setUser(const StreamUser(id: 'jane'), token: () async => 'token-for-jane');

      await _until(() => opened.isNotEmpty);
      expect([for (final c in opened) (c.user.id, c.token)], [('john', 'token-for-john')]);
    });

    test('a session waiting while the user changes is not handed the client', () async {
      final peers = _Peers();
      final backend = _signedIn('john');

      final waiting = backend.shared('chat', open: peers.open, disconnect: peers.disconnect);
      backend.setUser(const StreamUser(id: 'jane'), token: () async => 'token-for-jane');

      await expectLater(waiting, throwsA(isA<ConfigurationException>()));
    });

    test('a client opening as the user changes is disconnected once it opens', () async {
      final peers = _Peers();
      final backend = _signedIn('john');

      backend.shared('chat', open: peers.open, disconnect: peers.disconnect).ignore();
      backend.setUser(const StreamUser(id: 'jane'), token: () async => 'token-for-jane');

      await _until(() => peers.built.length == 1 && !peers.built.single.connected);
    });

    test('a session waiting while the user signs out is not handed the client', () async {
      final peers = _Peers();
      final backend = _signedIn('john');

      final waiting = backend.shared('chat', open: peers.open, disconnect: peers.disconnect);
      backend.clearUser();

      await expectLater(waiting, throwsA(isA<ConfigurationException>()));
    });

    test('a client opening as the user signs out is disconnected once it opens', () async {
      final peers = _Peers();
      final backend = _signedIn('john');

      backend.shared('chat', open: peers.open, disconnect: peers.disconnect).ignore();
      backend.clearUser();

      await _until(() => peers.built.length == 1 && !peers.built.single.connected);
    });
  });

  group('the user', () {
    test("after setUser the credentials are the new user's, with their own token", () async {
      final backend = _signedIn('john');
      await backend.streamCredentials();

      backend.setUser(const StreamUser(id: 'jane'), token: () async => 'token-for-jane');
      final credentials = await backend.streamCredentials();

      expect((credentials.user.id, credentials.token), ('jane', 'token-for-jane'));
    });

    test(
      'a token asked for one user that arrives after setUser is never kept for the next',
      () async {
        final johns = Completer<String>();
        final backend = Backend(apiKey: 'key')
          ..setUser(const StreamUser(id: 'john'), token: () => johns.future);
        final forJohn = backend.streamCredentials();

        backend.setUser(const StreamUser(id: 'jane'), token: () async => 'token-for-jane');
        johns.complete('token-for-john');
        await forJohn;
        final forJane = await backend.streamCredentials();

        expect((forJane.user.id, forJane.token), ('jane', 'token-for-jane'));
      },
    );

    test('carries the name and image Stream shows', () async {
      final backend = Backend(apiKey: 'key')
        ..setUser(
          const StreamUser(id: 'ada', name: 'Ada', image: 'https://example.com/ada.png'),
          token: () async => 'token',
        );

      final credentials = await backend.streamCredentials();

      expect(
        credentials.user,
        const StreamUser(id: 'ada', name: 'Ada', image: 'https://example.com/ada.png'),
      );
    });

    test('credentials, printed, never show the token', () async {
      final backend = Backend(apiKey: 'key')
        ..setUser(const StreamUser(id: 'ada'), token: () async => 'secret-token');

      final printed = '${await backend.streamCredentials()}';

      expect(printed, allOf(contains('ada'), contains('key'), isNot(contains('secret-token'))));
    });

    test('a guest, printed, never shows the token', () {
      final guest = '${const Guest(id: 'guest-1', token: 'secret-token', name: 'Ada')}';

      expect(
        guest,
        allOf(contains('guest-1'), contains('[redacted]'), isNot(contains('secret-token'))),
      );
    });

    test('a user with no id is refused where it is made', () {
      expect(() => StreamUser(id: ''), throwsA(isA<AssertionError>()));
    });

    test('a guest with no id is refused where it is made', () {
      expect(() => Guest(id: '', token: 't1'), throwsA(isA<AssertionError>()));
    });

    test('a guest with no token is refused where it is made', () {
      expect(() => Guest(id: 'guest-1', token: ''), throwsA(isA<AssertionError>()));
    });

    test('a guest is acted as under its name', () async {
      final backend = Backend(apiKey: 'key')
        ..setGuest(const Guest(id: 'guest-1', token: 'guest-token', name: 'Ada'));

      final credentials = await backend.streamCredentials();

      expect(
        (credentials.user, credentials.token),
        (const StreamUser(id: 'guest-1', name: 'Ada'), 'guest-token'),
      );
    });

    test('a guest with no name is acted as under none, not the last guest\'s', () async {
      final backend = Backend(apiKey: 'key')
        ..setGuest(const Guest(id: 'guest-1', token: 'guest-token', name: 'Ada'))
        ..setGuest(const Guest(id: 'guest-2', token: 'other-token'));

      final credentials = await backend.streamCredentials();

      expect(
        (credentials.user, credentials.token),
        (const StreamUser(id: 'guest-2'), 'other-token'),
      );
    });

    test('after clearUser Stream clients are refused for want of a user', () async {
      final peers = _Peers();
      final backend = _signedIn('john');

      backend.clearUser();

      expect(backend.streamCredentials, throwsA(isA<ConfigurationException>()));
      await expectLater(
        backend.shared('chat', open: peers.open, disconnect: peers.disconnect),
        throwsA(isA<ConfigurationException>()),
      );
      expect(peers.built, isEmpty);
    });

    test('signing out disconnects what was built', () async {
      final peers = _Peers();
      final agents = StreamAgents.withBackend(_signedIn('john'));

      final chat = await agents.backend.shared(
        'chat',
        open: peers.open,
        disconnect: peers.disconnect,
      );
      final video = await agents.backend.shared(
        'video',
        open: peers.open,
        disconnect: peers.disconnect,
      );
      agents.clearUser();

      await _until(() => !chat.connected && !video.connected);
    });

    test('signing back in as the same user opens a new client', () async {
      final peers = _Peers();
      final backend = _signedIn('john');
      final before = await backend.shared('chat', open: peers.open, disconnect: peers.disconnect);

      backend
        ..clearUser()
        ..setUser(const StreamUser(id: 'john'), token: () async => 'token-for-john');
      final after = await backend.shared('chat', open: peers.open, disconnect: peers.disconnect);

      expect(after, isNot(same(before)));
      expect([before.connected, after.connected], [false, true]);
    });

    test('forgetting the guest disconnects what was built', () async {
      final peers = _Peers();
      final agents = StreamAgents.withBackend(_signedIn('john'));

      final chat = await agents.backend.shared(
        'chat',
        open: peers.open,
        disconnect: peers.disconnect,
      );
      await agents.forgetGuest(MemoryGuestStore());

      await _until(() => !chat.connected);
    });

    test("disconnecting returns once a sign-out's disconnect has finished", () async {
      final agents = StreamAgents.withBackend(_signedIn('john'));
      final john = await agents.backend.shared(
        'chat',
        open: (credentials) async => _Peer(credentials.user.id),
        disconnect: (peer) async {
          await Future<void>.delayed(const Duration(milliseconds: 50));
          peer.connected = false;
        },
      );

      agents.clearUser();
      await agents.disconnect();

      expect(john.connected, isFalse);
    });

    test('disconnecting closes what was built, and the next session opens anew', () async {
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
    });
  });
}
