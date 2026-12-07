import 'dart:async';
import 'dart:convert';
import 'dart:io';

/// A router on loopback that answers what a session does: reading the session, its events
/// socket, and asking, which it records in [asked].
class TestRouter {
  TestRouter._(this._server) {
    _server.listen((request) async {
      if (WebSocketTransformer.isUpgradeRequest(request)) {
        _socket.complete(
          TestSocket(
            await WebSocketTransformer.upgrade(
              request,
              protocolSelector: (protocols) =>
                  protocols.contains('stream-agents.v1') ? 'stream-agents.v1' : null,
            ),
          ),
        );
        return;
      }
      final body = await utf8.decodeStream(request);
      final asking = request.uri.path.endsWith('/responses');
      final querying = request.uri.path.endsWith('/query');
      if (asking) asked.add(jsonDecode(body) as Map<String, Object?>);
      if (querying) queried.add(jsonDecode(body) as Map<String, Object?>);
      final refusing = asking && refuseAsking;
      request.response
        ..statusCode = refusing ? 503 : 200
        ..headers.contentType = ContentType.json
        ..write(
          jsonEncode(
            querying
                ? _page(request.uri.pathSegments)
                : refusing
                ? _refusal
                : asking
                ? _answer
                : _session,
          ),
        );
      await request.response.close();
    });
  }

  static Future<TestRouter> start() async =>
      TestRouter._(await HttpServer.bind(InternetAddress.loopbackIPv4, 0));

  final HttpServer _server;
  final _socket = Completer<TestSocket>();

  /// The events socket, once the session has opened it.
  Future<TestSocket> get socket => _socket.future;

  /// The body of each question asked, in order.
  final asked = <Map<String, Object?>>[];

  /// Whether asking is refused, as a router that is down refuses it.
  bool refuseAsking = false;

  /// The body of each query of a Stream Chat channel, in order.
  final queried = <Map<String, Object?>>[];

  /// The ids of the messages a channel query answers with, oldest first.
  List<String> page = const [];

  Map<String, Object?> _page(List<String> path) {
    final type = path[path.length - 3];
    final id = path[path.length - 2];
    return {
      'channel': {'id': id, 'type': type, 'cid': '$type:$id'},
      'messages': [
        for (final message in page)
          {
            'id': message,
            'text': message,
            'type': 'regular',
            'user': {'id': 'a1'},
            'created_at': '2026-09-24T15:54:56Z',
          },
      ],
      'members': <Object?>[],
      'duration': '1ms',
    };
  }

  Uri get url => Uri.parse('http://127.0.0.1:${_server.port}');

  Future<void> close() async {
    if (_socket.isCompleted) await (await _socket.future).close();
    await _server.close(force: true);
  }

  static const _refusal = {
    'error': {
      'message': 'the router is down',
      'type': 'api_error',
      'code': 'unavailable',
      'doc_url': '',
    },
  };

  static const _answer = {
    'id': 'r1',
    'session_id': 's1',
    'said': '',
    'status': 'in_progress',
    'created_at': '2026-09-24T15:54:56Z',
  };

  // An incognito session's: it keeps no conversation in Stream Chat.
  static const _session = {
    'agent': 'support',
    'agent_id': 'a1',
    'call_id': '',
    'call_type': 'agent',
    'config_id': 'c1',
    'conversation_id': '',
    'created_at': '2026-09-24T09:54:56.038055-06:00',
    'id': 's1',
    'modality': 'text',
    'mode': 'text',
    'state': 'live',
    'text': true,
    'user_id': 'ada',
  };
}

/// The session's events socket, from the router's end.
class TestSocket {
  TestSocket(this._socket) {
    _socket.listen((frame) {
      final decoded = jsonDecode('$frame') as Map<String, Object?>;
      _frames.add(decoded);
      // As the router does once a session is told to close, which the app waits for.
      if (decoded['type'] == 'close') {
        unawaited(_socket.close(1000, 'the session ended'));
      }
    });
  }

  final WebSocket _socket;
  final _frames = StreamController<Map<String, Object?>>();
  late final _next = StreamIterator(_frames.stream);

  void send(String frame) => _socket.add(frame);

  /// The next frame the session sent.
  Future<Map<String, Object?>> next() async {
    await _next.moveNext().timeout(const Duration(seconds: 5));
    return _next.current;
  }

  Future<void> close() => _socket.close();
}

/// Waits until [done], for at most five seconds.
Future<void> until(bool Function() done) async {
  final deadline = DateTime.now().add(const Duration(seconds: 5));
  while (!done()) {
    if (DateTime.now().isAfter(deadline)) throw TimeoutException('gave up waiting');
    await Future<void>.delayed(const Duration(milliseconds: 10));
  }
}
