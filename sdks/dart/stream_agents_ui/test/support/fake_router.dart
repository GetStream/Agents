import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:crypto/crypto.dart';
import 'package:flutter_test/flutter_test.dart';

/// Configurable loopback HTTP + WebSocket router shared by state and UI tests.
final class FakeTestRouter {
  FakeTestRouter._(this._server) {
    _server.listen(_handle);
  }

  static Future<FakeTestRouter> start() async =>
      FakeTestRouter._(await HttpServer.bind(InternetAddress.loopbackIPv4, 0));

  final HttpServer _server;

  final arrived = <String>[];
  final createdBodies = <Map<String, Object?>>[];
  final asked = <Map<String, Object?>>[];
  final queried = <Map<String, Object?>>[];
  final deletedIds = <String>[];
  final sockets = <FakeTestSocket>[];
  final commands = <Map<String, Object?>>[];
  final _firstSocket = Completer<FakeTestSocket>();

  int _nextSessionNumber = 1;
  bool failGet = false;
  List<String> page = const [];
  Completer<void>? socketGate;

  Uri get url => Uri.parse('http://127.0.0.1:${_server.port}');

  FakeTestSocket get latestSocket => sockets.last;

  Future<FakeTestSocket> get firstSocket => _firstSocket.future;

  Future<void> close() async {
    for (final socket in sockets) {
      await socket.close();
    }
    await _server.close(force: true);
  }

  Future<void> _handle(HttpRequest request) async {
    final method = request.method;
    final path = request.uri.path;
    arrived.add('$method $path');

    if (WebSocketTransformer.isUpgradeRequest(request)) {
      if (socketGate case final gate?) {
        await gate.future;
      }
      final testSocket = await _upgradeSocket(request, onCommand: commands.add);
      sockets.add(testSocket);
      if (!_firstSocket.isCompleted) _firstSocket.complete(testSocket);
      return;
    }

    final rawBody = await utf8.decodeStream(request);
    final body = rawBody.isEmpty ? null : jsonDecode(rawBody) as Map<String, Object?>;

    if (method == 'GET' && path == '/app') {
      await _writeJson(request, const {});
      return;
    }

    if (method == 'POST' && path == '/v1/agents/sessions') {
      if (body != null) createdBodies.add(body);
      final id = 's${_nextSessionNumber++}';
      await _writeJson(request, _sessionJson(id: id));
      return;
    }

    final segments = request.uri.pathSegments;
    if (path.endsWith('/query') && segments.length >= 3) {
      if (body != null) queried.add(body);
      final type = segments[segments.length - 3];
      final id = segments[segments.length - 2];
      await _writeJson(request, {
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
      });
      return;
    }

    if (segments.length >= 4 &&
        segments[0] == 'v1' &&
        segments[1] == 'agents' &&
        segments[2] == 'sessions') {
      final id = segments[3];

      if (segments.length == 4 && method == 'GET') {
        if (failGet) {
          await _writeError(request, 503, 'get unavailable');
          return;
        }
        await _writeJson(request, _sessionJson(id: id));
        return;
      }

      if (segments.length == 4 && method == 'DELETE') {
        deletedIds.add(id);
        request.response.statusCode = 204;
        await request.response.close();
        return;
      }

      if (segments.length == 5 && segments[4] == 'responses' && method == 'POST') {
        if (body != null) asked.add(body);
        await _writeJson(request, {
          'id': 'r-${asked.length}',
          'session_id': id,
          'said': body?['text'] ?? '',
          'status': 'running',
          'created_at': '2026-09-24T15:54:56Z',
        });
        return;
      }
    }

    await _writeError(request, 404, 'unhandled $method $path');
  }

  Map<String, Object?> _sessionJson({required String id}) => {
    'id': id,
    'agent': 'support',
    'agent_id': 'a1',
    'call_id': '',
    'call_type': 'default',
    'config_id': 'c1',
    'conversation_id': '',
    'created_at': '2026-09-24T09:54:56.038055-06:00',
    'modality': 'text',
    'mode': 'text',
    'state': 'live',
    'text': true,
    'user_id': 'ada',
  };

  Future<void> _writeJson(HttpRequest request, Map<String, Object?> payload) async {
    request.response
      ..statusCode = 200
      ..headers.contentType = ContentType.json
      ..write(jsonEncode(payload));
    await request.response.close();
  }

  Future<void> _writeError(HttpRequest request, int status, String message) async {
    request.response
      ..statusCode = status
      ..headers.contentType = ContentType.json
      ..write(
        jsonEncode({
          'error': {'message': message, 'type': 'api_error', 'code': 'unavailable', 'doc_url': ''},
        }),
      );
    await request.response.close();
  }
}

Future<FakeTestSocket> _upgradeSocket(
  HttpRequest request, {
  required void Function(Map<String, Object?>) onCommand,
}) async {
  final key = request.headers.value('sec-websocket-key')!;
  final accept = base64.encode(
    sha1.convert(utf8.encode('${key}258EAFA5-E914-47DA-95CA-C5AB0DC85B11')).bytes,
  );
  request.response
    ..statusCode = HttpStatus.switchingProtocols
    ..headers.set('connection', 'Upgrade')
    ..headers.set('upgrade', 'websocket')
    ..headers.set('sec-websocket-accept', accept);
  final protocols = (request.headers['sec-websocket-protocol'] ?? const <String>[])
      .expand((h) => h.split(','))
      .map((s) => s.trim());
  if (protocols.contains('stream-agents.v1')) {
    request.response.headers.set('sec-websocket-protocol', 'stream-agents.v1');
  }
  return FakeTestSocket.fromConnection(await request.response.detachSocket(), onCommand: onCommand);
}

/// Server-side WebSocket wrapper for driving agent events in tests.
final class FakeTestSocket {
  FakeTestSocket.fromConnection(
    Socket connection, {
    required void Function(Map<String, Object?>) onCommand,
  }) : this(
         WebSocket.fromUpgradedSocket(connection, serverSide: true),
         connection,
         onCommand: onCommand,
       );

  FakeTestSocket(
    this._socket,
    this._connection, {
    required void Function(Map<String, Object?>) onCommand,
  }) {
    _socket.listen((frame) {
      final decoded = jsonDecode('$frame') as Map<String, Object?>;
      _frames.add(decoded);
      onCommand(decoded);
      if (decoded['type'] == 'close') {
        unawaited(_socket.close(1000, 'the session ended'));
      }
    }, onError: (Object _) {});
  }

  final WebSocket _socket;
  final Socket _connection;
  final _frames = StreamController<Map<String, Object?>>();
  late final _next = StreamIterator(_frames.stream);

  void send(Map<String, Object?> event) => _socket.add(jsonEncode(event));

  void sendRaw(String frame) => _socket.add(frame);

  Future<Map<String, Object?>> nextCommand() async {
    await _next.moveNext().timeout(const Duration(seconds: 5));
    return _next.current;
  }

  Future<void> drop() async => _connection.destroy();

  Future<void> close() {
    unawaited(_frames.close());
    return _socket.close(1000, 'closed');
  }
}

/// Polls until [predicate] returns true or times out.
Future<void> waitUntil(
  bool Function() predicate, {
  Duration timeout = const Duration(seconds: 5),
}) async {
  final deadline = DateTime.now().add(timeout);
  while (!predicate()) {
    if (DateTime.now().isAfter(deadline)) {
      throw TimeoutException('waitUntil timed out after $timeout');
    }
    await Future<void>.delayed(const Duration(milliseconds: 10));
  }
}

/// Pumps both the real async event loop (for loopback HTTP/WS I/O) and the widget test
/// FakeAsync queue until [predicate] holds or [timeout] elapses.
Future<void> pumpUntil(
  WidgetTester tester,
  bool Function() predicate, {
  Duration timeout = const Duration(seconds: 5),
}) async {
  final deadline = DateTime.now().add(timeout);
  while (!predicate()) {
    if (DateTime.now().isAfter(deadline)) {
      throw TimeoutException('pumpUntil timed out after $timeout');
    }
    await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 10)));
    await tester.pump();
  }
}
