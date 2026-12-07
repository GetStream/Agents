import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:crypto/crypto.dart';
import 'package:flutter_test/flutter_test.dart';

/// Configurable loopback HTTP + WebSocket router shared by state and UI voice tests.
final class VoiceTestRouter {
  VoiceTestRouter._(this._server) {
    _server.listen(_handle);
  }

  static Future<VoiceTestRouter> start() async =>
      VoiceTestRouter._(await HttpServer.bind(InternetAddress.loopbackIPv4, 0));

  final HttpServer _server;

  final arrived = <String>[];
  final createdBodies = <Map<String, Object?>>[];
  final asked = <Map<String, Object?>>[];
  final deletedIds = <String>[];
  final stoppedIds = <String>[];
  final voiceStartedIds = <String>[];
  final voiceStoppedIds = <String>[];
  final sockets = <VoiceTestSocket>[];
  final commands = <Map<String, Object?>>[];

  int _nextSessionNumber = 1;
  bool failCreate = false;
  bool failGet = false;
  bool failResponses = false;
  bool failStartVoice = false;
  bool failSocket = false;
  Completer<void>? createGate;
  Completer<void>? socketGate;
  Completer<void>? startVoiceGate;
  Completer<void>? stopVoiceGate;
  String? fixedSessionId;
  String defaultCallId = '';
  String defaultCallType = 'default';

  Uri get url => Uri.parse('http://127.0.0.1:${_server.port}');

  VoiceTestSocket get latestSocket => sockets.last;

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
      if (failSocket) {
        request.response.statusCode = 503;
        await request.response.close();
        return;
      }
      final testSocket = await _upgradeSocket(request, onCommand: commands.add);
      sockets.add(testSocket);
      return;
    }

    final rawBody = await utf8.decodeStream(request);
    final body = rawBody.isEmpty ? null : jsonDecode(rawBody) as Map<String, Object?>;

    if (method == 'POST' && path == '/v1/agents/sessions') {
      if (createGate case final gate?) {
        await gate.future;
      }
      if (failCreate) {
        await _writeError(request, 503, 'create unavailable');
        return;
      }
      if (body != null) createdBodies.add(body);
      final id = fixedSessionId ?? 's${_nextSessionNumber++}';
      final isVoice = body?['start_voice'] == true;
      await _writeJson(
        request,
        _sessionJson(
          id: id,
          callId: isVoice ? 'call-$id' : defaultCallId,
          callType: defaultCallType,
          modality: isVoice ? 'voice' : 'text',
        ),
      );
      return;
    }

    final segments = request.uri.pathSegments;
    // Expected prefix: ['v1', 'agents', 'sessions', '<id>', ...]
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
        await _writeJson(
          request,
          _sessionJson(id: id, callId: defaultCallId, callType: defaultCallType),
        );
        return;
      }

      if (segments.length == 4 && method == 'DELETE') {
        deletedIds.add(id);
        request.response.statusCode = 204;
        await request.response.close();
        return;
      }

      if (segments.length == 5 && segments[4] == 'stop' && method == 'POST') {
        stoppedIds.add(id);
        request.response.statusCode = 204;
        await request.response.close();
        return;
      }

      if (segments.length == 5 && segments[4] == 'voice' && method == 'POST') {
        if (startVoiceGate case final gate?) {
          await gate.future;
        }
        if (failStartVoice) {
          await _writeError(request, 503, 'voice unavailable');
          return;
        }
        voiceStartedIds.add(id);
        await _writeJson(
          request,
          _sessionJson(id: id, callId: 'call-$id', callType: defaultCallType, modality: 'voice'),
        );
        return;
      }

      if (segments.length == 5 && segments[4] == 'voice' && method == 'DELETE') {
        if (stopVoiceGate case final gate?) {
          await gate.future;
        }
        voiceStoppedIds.add(id);
        await _writeJson(request, _sessionJson(id: id, callId: ''));
        return;
      }

      if (segments.length == 5 && segments[4] == 'responses' && method == 'POST') {
        if (failResponses) {
          await _writeError(request, 503, 'responses unavailable');
          return;
        }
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

  Map<String, Object?> _sessionJson({
    required String id,
    String callId = '',
    String callType = 'default',
    String modality = 'text',
  }) => {
    'id': id,
    'agent': 'support',
    'agent_id': 'a1',
    'call_id': callId,
    'call_type': callType,
    'config_id': 'c1',
    'conversation_id': '',
    'created_at': '2026-09-24T09:54:56.038055-06:00',
    'modality': modality,
    'mode': modality == 'voice' ? 'cascade' : 'text',
    'state': 'live',
    'text': modality != 'voice',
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

Future<VoiceTestSocket> _upgradeSocket(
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
  final connection = await request.response.detachSocket();
  return VoiceTestSocket(
    WebSocket.fromUpgradedSocket(connection, serverSide: true),
    connection,
    onCommand: onCommand,
  );
}

/// Server-side WebSocket wrapper for driving agent events in tests.
final class VoiceTestSocket {
  VoiceTestSocket(
    this._socket,
    this._connection, {
    required void Function(Map<String, Object?>) onCommand,
  }) {
    _socket.listen((frame) {
      final decoded = jsonDecode('$frame') as Map<String, Object?>;
      onCommand(decoded);
      _commands.add(decoded);
      if (decoded['type'] == 'close') {
        unawaited(_socket.close(1000, 'the session ended'));
      }
    }, onError: (Object _) {});
  }

  final WebSocket _socket;
  final Socket _connection;
  final _commands = <Map<String, Object?>>[];

  List<Map<String, Object?>> get receivedCommands => _commands;

  void send(Map<String, Object?> event) => _socket.add(jsonEncode(event));

  Future<void> drop() async => _connection.destroy();

  Future<void> close() => _socket.close(1000, 'closed');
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
