import 'dart:async';
import 'dart:io' show WebSocket;

import 'package:stream_agents_voice/stream_agents_voice.dart';

import 'fake_router.dart';

/// A loopback [StreamAgents] test fixture backed by [FakeRouter].
class FakeSessions {
  FakeSessions._(this._router)
    : agents = StreamAgents(url: _router.url, customerId: 'acme')
        ..setUser(const StreamUser(id: 'ada'), token: () async => 'token');

  static Future<FakeSessions> onRouter() async => FakeSessions._(await FakeRouter.start());

  final FakeRouter _router;

  /// The [StreamAgents] client pointing at this loopback router.
  final StreamAgents agents;

  /// The requests the router took, each as `METHOD /path`, oldest first.
  List<String> get routes => _router.arrived;

  /// What the sessions' sockets sent, oldest first.
  List<String> get said => _router.said;

  /// Session ids deleted on the router.
  List<String> get deleted => _router.deleted;

  /// JSON bodies posted to `/responses`, oldest first.
  List<Map<String, Object?>> get askedBodies => _router.askedBodies;

  /// Answers `METHOD /path` with [status] from now on.
  void answer(String route, int status, [Object? body]) => _router.answer(route, status, body);

  /// Holds the answer to `METHOD /path` back until [until] completes.
  void holdRoute(String route, Future<void> until) => _router.hold(route, until);

  /// How many questions the router was asked.
  int get asked => _router.arrived.where((route) => route.endsWith('/responses')).length;

  /// Holds each session's socket back until [until] completes.
  void holdSockets(Future<void> until) => _router.socketsHeld = until;

  /// The open session's socket, from the router's end.
  Future<WebSocket> socket([int index = 0]) => _router.socket(index);

  Future<void> dispose() async {
    agents.close();
    await _router.close();
  }
}
