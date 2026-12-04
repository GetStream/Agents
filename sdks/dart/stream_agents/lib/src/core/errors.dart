import 'package:meta/meta.dart';

/// What went wrong talking to the router, or reading what it sent.
///
/// Sealed so a caller can switch over every case. Six kinds, kept apart on purpose: a request
/// that never got an answer, an answer that said no, an answer this SDK cannot read, a socket
/// that ended, a guest whose token could not be renewed for them, and a reader of a session's
/// events that fell behind. Never classify one by parsing its message.
sealed class AgentsException implements Exception {
  const AgentsException();
}

/// The kind of failure the router named, which decides the status it answered with.
enum RouterErrorType {
  /// 400.
  invalidRequest,

  /// 401.
  authentication,

  /// 403.
  permission,

  /// 404.
  notFound,

  /// 405.
  methodNotAllowed,

  /// 406.
  notAcceptable,

  /// 409.
  conflict,

  /// 410.
  gone,

  /// 413.
  payloadTooLarge,

  /// 415.
  unsupportedMediaType,

  /// 429.
  rateLimited,

  /// 500, which says only "something went wrong": quote [RouterException.requestId].
  internal,

  /// 503.
  unavailable,

  /// A type this SDK has never heard of.
  unknown,
}

/// The router answered, and refused.
final class RouterException extends AgentsException {
  const RouterException(
    this.status,
    this.message, {
    this.operation = '',
    this.type,
    this.code,
    this.docUrl,
    this.requestId,
    this.retryAfterSeconds,
  });

  /// The HTTP status.
  final int status;

  /// What went wrong, for a person to read: the router's own words, the text of a body
  /// something in front of it answered with, or the status phrase when there was neither.
  /// Its wording may change; branch on [code].
  final String message;

  /// The operation id the request was for, empty when it was not one.
  final String operation;

  /// The kind of failure. Null when the body was not the router's.
  final RouterErrorType? type;

  /// What went wrong, for a program to branch on: `not_configured`, `validation_failed`,
  /// `session_not_found` and more as the router adds them, so expect one this SDK does not
  /// know. Null when the body was not the router's.
  final String? code;

  /// Where [code] is explained.
  final Uri? docUrl;

  /// The response's `X-Request-Id`, which is what to quote to support: a 500 says only
  /// "something went wrong", and this is how the rest of it is found.
  final String? requestId;

  /// How many seconds the response's `Retry-After` says to wait before asking again. Set on a
  /// 429, such as an address that has minted too many guests or a device that has used up its
  /// day, and on a 503 that will pass. Null when the response named no wait.
  final int? retryAfterSeconds;

  /// Whether this is a 403 with code `server_side_only`: a path or a field only a backend may use.
  ///
  /// Other 403s, such as a suspended account or an app that admits no guests, would turn a
  /// backend away too.
  bool get isServerSideOnly => status == 403 && code == 'server_side_only';

  @override
  String toString() =>
      'RouterException: the router answered $status'
      '${operation.isEmpty ? '' : ' to $operation'}: $message'
      '${code == null ? '' : ' ($code)'}'
      '${requestId == null ? '' : ' [request $requestId]'}';
}

/// The request never got an answer.
final class TransportException extends AgentsException {
  const TransportException(this.cause) : sent = true;

  /// A failure for a request that [sent] says did or did not start going out.
  @internal
  const TransportException.internal(this.cause, {required this.sent});

  final Object cause;

  /// Whether the HTTP wire's request may have reached the router.
  ///
  /// Only the HTTP wire sets it false, for one that never left: no connection, a failed TLS
  /// handshake, a request the HTTP client never read, or a token whose own request failed.
  /// Every other [TransportException], a socket's included, says true.
  @internal
  final bool sent;

  @override
  String toString() =>
      'TransportException: could not reach the router: ${withoutCredentials('$cause')}';
}

/// [text] with any credential in a URL's query blanked out, the key a socket URL carries
/// included, so a message a person or a log reads holds none. Not exported.
String withoutCredentials(String text) =>
    text.replaceAllMapped(_credentialInQuery, (match) => '${match[1]}=redacted');

final _credentialInQuery = RegExp(
  r'''\b(token|authorization|api_key)=[^&#\s'"]*''',
  caseSensitive: false,
);

/// The router answered with something this SDK cannot read.
final class UnreadableException extends AgentsException {
  const UnreadableException(this.what) : sent = true;

  /// An answer this SDK could not read, for a request that [sent] says did or did not go out.
  @internal
  const UnreadableException.internal(this.what, {required this.sent});

  final String what;

  /// Whether the request had gone out. False only when the answer that could not be read was
  /// for its token, so it never left.
  @internal
  final bool sent;

  @override
  String toString() => "UnreadableException: could not read the router's answer: $what";
}

/// The session socket ended before the session did.
///
/// A socket the router closed normally, because the session ended, is not one of these: the
/// event stream simply finishes.
final class SocketClosedException extends AgentsException {
  const SocketClosedException(this.code, this.reason);

  /// The WebSocket close code, or null when the connection dropped without one.
  final int? code;
  final String reason;

  @override
  String toString() =>
      'SocketClosedException: the session socket closed (${code ?? 'no code'})'
      '${reason.isEmpty ? '' : ': $reason'}';
}

/// A guest's token was not renewed for them: they were signed out, or replaced by a fresh guest,
/// while it was, or the router answered with somebody new.
///
/// Not a mistake in the app, but the request it was for fails. Act as whoever the store now
/// holds, or sign in again.
final class GuestRenewalException extends AgentsException {
  const GuestRenewalException(this.message);

  final String message;

  @override
  String toString() => 'GuestRenewalException: $message';
}

/// A listener of `AgentSession.events()` fell [events] events behind.
///
/// It read the ones it held, in order, and its stream ended here rather than go on with a hole
/// in it. The session goes on, its tool calls answered: `events()` again reads what comes next.
final class FellBehindException extends AgentsException {
  const FellBehindException(this.events);

  /// How many events it held, unread, when its stream ended.
  final int events;

  @override
  String toString() =>
      'FellBehindException: a reader of the session\'s events fell $events behind, so its '
      'stream ended; the session goes on';
}
