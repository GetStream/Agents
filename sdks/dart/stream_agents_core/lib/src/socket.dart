import 'dart:async';
import 'dart:convert';

import 'package:meta/meta.dart';
import 'package:web_socket/web_socket.dart';

import 'agent_event.dart';
import 'command.dart';
import 'errors.dart';

/// One opening of the socket carrying a conversation.
///
/// Hand-written because OpenAPI stops at the upgrade. `package:web_socket` rather than
/// `dart:io` because it is the same code in a browser. The platform answers the router's pings
/// itself and says nothing of them, so a socket whose network went away without a close is
/// noticed by the router's healthchecks instead: once the first one has come, three of their
/// intervals with nothing read lets it go as dropped.
///
/// It is opened once. The session opens another, after the last frame it read, when one drops.
final class SessionSocket {
  /// Creates a session socket targeting [uri] with optional WebSocket [protocols].
  SessionSocket(this.uri, {this.protocols = const []});

  /// The WebSocket URI to connect to.
  final Uri uri;

  /// WebSocket subprotocols offered during the upgrade handshake.
  final List<String> protocols;
  WebSocket? _socket;
  bool _closing = false;
  StreamController<AgentEvent>? _events;

  /// When a frame was last read, by [_clock].
  Duration _heard = Duration.zero;

  /// The router's healthcheck interval, from its last healthcheck, or null before the first.
  Duration? _interval;
  Timer? _watchdog;
  final _clock = Stopwatch()..start();

  /// Opens the socket and returns its events.
  ///
  /// The stream is returned rather than kept as a property so it cannot be listened to twice:
  /// two readers of one socket take half the frames each. It ends when the router closes the
  /// socket normally, and ends with a [SocketClosedException] when the connection is lost, the
  /// router closes it with any other code, or it is [drop]ped here, with code 0. A frame larger
  /// than any the router sends ends it with an [UnreadableException].
  ///
  /// Throws a [TransportException] when it cannot open: the router refused the upgrade, it
  /// could not be reached, or it did not answer in time.
  Future<Stream<AgentEvent>> open() async {
    if (_socket != null) {
      throw StateError('the socket is already open');
    }
    final connecting = WebSocket.connect(uri, protocols: protocols);
    final WebSocket socket;
    try {
      socket = await connecting.timeout(_opening);
    } on TimeoutException {
      // One that opens after all is closed again, since nobody is waiting for it.
      connecting.then(_closeQuietly).ignore();
      throw TransportException(
        'the session socket did not open within ${_opening.inSeconds} seconds',
      );
    } on WebSocketException catch (error) {
      // Its message is the whole URL, the key included.
      throw TransportException(RefusedUpgrade(withoutCredentials('$error')));
    } on Exception catch (error) {
      // Off the web, a router that cannot be reached at all fails with the platform's own
      // exception, such as a refused connection or a failed TLS handshake.
      throw TransportException(withoutCredentials('$error'));
    }
    _socket = socket;
    // Closed while it was connecting.
    if (_closing) {
      await _closeQuietly(socket);
      return const Stream.empty();
    }
    _heard = _clock.elapsed;
    _events = StreamController<AgentEvent>(sync: true);
    final reading = socket.events.listen(
      (event) => _read(socket, event),
      onError: (Object error) =>
          _end(SocketClosedException(_connectionLost, withoutCredentials('$error'))),
      onDone: () => _end(null),
    );
    _events!
      ..onPause = reading.pause
      ..onResume = reading.resume
      ..onCancel = reading.cancel;
    return _events!.stream;
  }

  /// Sends one command. Throws a [SocketClosedException] when the socket is not open.
  void send(Command command) {
    final socket = _socket;
    if (socket == null || _closing) {
      throw const SocketClosedException(0, 'the socket is not open');
    }
    try {
      socket.sendText(jsonEncode(command.toJson()));
    } on WebSocketConnectionClosed {
      throw const SocketClosedException(0, 'the socket is closed');
    }
  }

  /// Closes the socket. Safe to call more than once, and a close asked for here is not a
  /// failure: the event stream finishes.
  Future<void> close() async {
    if (_closing) {
      return;
    }
    _closing = true;
    _end(null);
    if (_socket case final socket?) {
      await _closeQuietly(socket);
    }
  }

  /// Lets the socket go as lost, for [reason]: its events end with a [SocketClosedException]
  /// with code 0, rather than wait for a connection nothing will come over. The router reads a
  /// close from this side as a watcher leaving, never as the session ending. Does nothing once
  /// the socket has ended.
  void drop(String reason) {
    final socket = _socket;
    if (socket == null || _closing || _events == null) {
      return;
    }
    _closing = true;
    _end(SocketClosedException(0, reason));
    unawaited(_closeQuietly(socket));
  }

  /// Ends the events, with [failure] or without, once.
  void _end(AgentsException? failure) {
    _watchdog?.cancel();
    final events = _events;
    _events = null;
    if (events == null) {
      return;
    }
    if (failure != null) {
      events.addError(failure);
    }
    unawaited(events.close());
  }

  void _read(WebSocket socket, WebSocketEvent event) {
    _heard = _clock.elapsed;
    switch (event) {
      case TextDataReceived(:final text):
        // A string is at least as many bytes as it has code units.
        if (text.length > _largestFrame) {
          return _tooLarge(socket);
        }
        _take(text);
      case BinaryDataReceived(:final data):
        if (data.length > _largestFrame) {
          return _tooLarge(socket);
        }
        _take(utf8.decode(data, allowMalformed: true));
      case CloseReceived(:final code, :final reason):
        // 1000 is the router saying the session ended. A close that names no code, which
        // arrives as 1005, is read the same way: nothing in it says anything went wrong.
        if (_closing || code == 1000 || code == 1005) {
          return _end(null);
        }
        _closing = true;
        _end(SocketClosedException(code ?? _connectionLost, reason));
    }
  }

  /// Hands on one frame. A frame this SDK cannot read is skipped rather than ending the
  /// conversation, which is what the router does with a command it cannot read. A healthcheck
  /// is this socket's alone, so it only sets the interval watched.
  void _take(String text) {
    final parsed = AgentEvent.tryParse(text);
    if (parsed == null) {
      return;
    }
    if (parsed.kind == AgentEventKind.healthcheck) {
      return _healthcheck(parsed['interval_ms']);
    }
    _events?.add(parsed);
  }

  /// Watches for silence from the first healthcheck on, at the router's interval: a router from
  /// before healthchecks sends none, and a socket on it is never taken for dead. An interval
  /// too short to keep up with, or too long to notice anything by, is held to [_shortest] and
  /// [_longest].
  void _healthcheck(Object? intervalMs) {
    // One with no interval says nothing to time by.
    if (intervalMs is! num || intervalMs.isNaN || intervalMs <= 0) {
      return;
    }
    final ms = intervalMs
        .clamp(shortestHealthcheckInterval.inMilliseconds, _longest.inMilliseconds)
        .toInt();
    _interval = Duration(milliseconds: ms);
    if (_watchdog == null) {
      _watch();
    }
  }

  /// Lets the socket go once nothing has been read for [_healthchecksMissed] intervals.
  void _watch() {
    final interval = _interval;
    if (interval == null || _events == null) {
      return;
    }
    final silence = interval * _healthchecksMissed;
    final left = _heard + silence - _clock.elapsed;
    if (left <= Duration.zero) {
      return drop('nothing came from the router for ${silence.inMilliseconds / 1000} seconds');
    }
    _watchdog = Timer(left, _watch);
  }

  /// Ends the conversation on a frame larger than any the router sends, rather than reading
  /// whatever a broken or hostile server sends next. Not a drop: opened again, the socket would
  /// be sent the same frame.
  void _tooLarge(WebSocket socket) {
    _closing = true;
    _end(const UnreadableException('the router sent a frame over 16 MiB'));
    unawaited(_closeQuietly(socket));
  }

  // Always 1000: a browser, and so package:web_socket everywhere, lets a page close with no
  // other code below 3000.
  Future<void> _closeQuietly(WebSocket socket) async {
    try {
      await socket.close(1000, 'closed by the client');
    } on WebSocketConnectionClosed {
      // Already gone, which is what closing wanted.
    }
  }
}

/// How long the socket has to open.
const _opening = Duration(seconds: 15);

/// The largest frame read, well past the router's own 5 MiB.
const _largestFrame = 16 * 1024 * 1024;

/// How many healthcheck intervals with nothing read make the connection lost.
const _healthchecksMissed = 3;

/// The shortest healthcheck interval taken from the router.
@visibleForTesting
Duration shortestHealthcheckInterval = const Duration(seconds: 1);

/// The longest healthcheck interval taken from the router.
const _longest = Duration(minutes: 5);

/// What a connection lost with no close frame reads as.
const _connectionLost = 1006;

/// Why a socket did not open, when the router answered its upgrade with something else: the
/// [TransportException.cause] that tells a refusal apart, which a token that expired is the
/// likeliest reason for. A browser says no more than that the socket failed, so there it is
/// also the cause of a router that could not be reached. Not exported.
@immutable
final class RefusedUpgrade {
  /// Creates a refused-upgrade error carrying the sanitized [message].
  const RefusedUpgrade(this.message);

  /// What the platform said, without the credentials in the URL.
  final String message;

  @override
  String toString() => message;
}
