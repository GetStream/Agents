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

      expect(local.streamCredentials, throwsArgumentError);
      expect(nobody.streamCredentials, throwsStateError);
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
        throwsStateError,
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

    test('another user gets a client of their own', () async {
      final peers = _Peers();
      final backend = _signedIn('john');

      final john = await backend.shared('chat', open: peers.open, disconnect: peers.disconnect);
      backend.setUser(const StreamUser(id: 'jane'), token: () async => 'token-for-jane');
      final jane = await backend.shared('chat', open: peers.open, disconnect: peers.disconnect);

      expect([john.user, jane.user], ['john', 'jane']);
    });

    test("the last user's client stays connected after setUser names another", () async {
      final peers = _Peers();
      final backend = _signedIn('john');
      final john = await backend.shared('chat', open: peers.open, disconnect: peers.disconnect);

      backend.setUser(const StreamUser(id: 'jane'), token: () async => 'token-for-jane');

      expect(john.connected, isTrue);
    });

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

    test('a client opened as the user changes is opened for the user it was asked for', () async {
      final opened = <StreamCredentials>[];
      final backend = _signedIn('john');

      final john = backend.shared(
        'chat',
        open: (credentials) async {
          opened.add(credentials);
          return _Peer(credentials.user.id);
        },
        disconnect: (_) async {},
      );
      backend.setUser(const StreamUser(id: 'jane'), token: () async => 'token-for-jane');

      expect((await john).user, 'john');
      expect([for (final c in opened) (c.user.id, c.token)], [('john', 'token-for-john')]);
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

      expect(backend.streamCredentials, throwsStateError);
      await expectLater(
        backend.shared('chat', open: peers.open, disconnect: peers.disconnect),
        throwsStateError,
      );
      expect(peers.built, isEmpty);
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
