import 'package:http/http.dart' as http;
import 'package:meta/meta.dart';

/// What went wrong talking to the router, or, for a voice session, to Stream Video or the
/// device's microphone and camera.
///
/// Sealed so a caller can switch over every case: an answer that said no, a request that never
/// got through, an answer this SDK cannot read, a socket that ended, a guest whose token could
/// not be renewed for them, a reader of a session's events that fell behind, something the agent
/// reported going wrong, a call Stream Video would not join or change, and something asked for
/// that cannot be done as things stand. Never classify one by parsing its message.
///
/// Every `failure` this SDK publishes is one of these. A value the caller wrote that is never
/// valid is an [ArgumentError] instead, and a call made in an order that is always wrong a
/// [StateError], both thrown before anything is sent.
@immutable
sealed class AgentsException implements Exception {
  const AgentsException();

  /// What went wrong, for a person to read. Its wording may change: branch on the case, and on
  /// a field such as [RouterException.code] or [ReportedException.code].
  String get message;

  /// What to publish [error] as: itself when it is one of these, and otherwise a failure to get
  /// through, which keeps it.
  @internal
  static AgentsException reporting(Object error) =>
      error is AgentsException ? error : TransportException(error);
}

/// The router answered, and refused.
final class RouterException extends AgentsException {
  /// Creates a router refusal exception for HTTP [status] and [reason].
  const RouterException(
    this.status,
    this.reason, {
    this.operation = '',
    this.type,
    this.code,
    this.docUrl,
    this.requestId,
    this.retryAfterSeconds,
  });

  /// The HTTP status.
  final int status;

  /// What the router said went wrong: its own words, the text of a body something in front of
  /// it answered with, or the status phrase when there was neither. Its wording may change;
  /// branch on [code].
  final String reason;

  /// What went wrong, for a person to read: the status, [reason] and [requestId], such as
  /// "the router answered 404: no such session (request 9f2c)".
  @override
  String get message =>
      'the router answered $status: $reason${requestId == null ? '' : ' (request $requestId)'}';

  /// The operation id the request was for, empty when it was not one.
  final String operation;

  /// The kind of failure, which decides the status: `invalid_request`, `authentication`,
  /// `permission`, `not_found`, `conflict`, `rate_limited`, `internal`, `unavailable` and a few
  /// more. A string, so a kind the router adds later still reads. Null when the body was not the
  /// router's.
  final String? type;

  /// What went wrong. A program branches on it: `not_configured`, `validation_failed`,
  /// `not_found` and others. The router adds more codes, so expect a code that this SDK does
  /// not know. Null when the body was not the router's.
  final String? code;

  /// Where [code] is explained, as the router wrote it. Null when the body was not the
  /// router's.
  final String? docUrl;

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
      '${operation.isEmpty ? '' : ' to $operation'}: $reason'
      '${code == null ? '' : ' ($code)'}'
      '${requestId == null ? '' : ' (request $requestId)'}';
}

/// The request never got an answer.
///
/// On a voice session it is also whatever Stream Video, the microphone or the camera threw,
/// which [cause] says.
final class TransportException extends AgentsException {
  /// Creates a transport exception wrapping [cause].
  const TransportException(this.cause) : sent = true;

  /// A failure for a request that [sent] says did or did not start going out.
  @internal
  const TransportException.internal(this.cause, {required this.sent});

  /// What failed: the HTTP client's or socket's error, or what Stream Video or the device threw.
  final Object cause;

  /// Whether the HTTP wire's request may have reached the router.
  ///
  /// Only the HTTP wire sets it false, for one that never left: no connection, a failed TLS
  /// handshake, a request the HTTP client never read, or a token whose own request failed.
  /// Every other [TransportException], a socket's included, says true.
  @internal
  final bool sent;

  @override
  String get message => 'could not get through: ${withoutCredentials(_words(cause))}';

  @override
  String toString() => 'TransportException: $message';
}

/// What [cause] says: an HTTP client failure's own message, without the URL it adds, or else
/// its text without the type name its `toString` opens with by convention, such as
/// `HttpException: `.
String _words(Object cause) => switch (cause) {
  http.ClientException(:final message) => message,
  _ => '$cause'.replaceFirst(_typeName, ''),
};

final _typeName = RegExp(r'^\w*(Exception|Error): ');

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
  /// Creates an unreadable-payload exception describing [what] could not be parsed.
  const UnreadableException(this.what) : sent = true;

  /// An answer this SDK could not read, for a request that [sent] says did or did not go out.
  @internal
  const UnreadableException.internal(this.what, {required this.sent});

  /// Description of the field or payload that could not be decoded.
  final String what;

  /// Whether the request had gone out. False only when the answer that could not be read was
  /// for its token, so it never left.
  @internal
  final bool sent;

  @override
  String get message => "could not read the router's answer: $what";

  @override
  String toString() => 'UnreadableException: $message';
}

/// The session socket ended before the session did.
///
/// A socket the router closed normally, because the session ended, is not one of these: the
/// event stream simply finishes.
final class SocketClosedException extends AgentsException {
  /// Creates a socket-closed exception with WebSocket close [code] and [reason].
  const SocketClosedException(this.code, this.reason);

  /// The WebSocket close code, or a stand-in when the router sent none.
  ///
  /// 1006 when the connection ended with no close frame, and 0 when the SDK raised this itself,
  /// with no close code from the router: no open socket to send on, or a frame over the size
  /// limit.
  final int code;

  /// The close reason text sent by the server or generated locally.
  final String reason;

  @override
  String get message => 'the session socket closed ($code)${reason.isEmpty ? '' : ': $reason'}';

  @override
  String toString() => 'SocketClosedException: $message';
}

/// A guest's token was not renewed for them: they were signed out, or replaced by a fresh guest,
/// while it was, or the router answered with somebody new.
///
/// Not a mistake in the app, but the request it was for fails. Act as whoever the store now
/// holds, or sign in again.
final class GuestRenewalException extends AgentsException {
  /// Creates a guest renewal failure exception with [message].
  const GuestRenewalException(this.message);

  @override
  final String message;

  @override
  String toString() => 'GuestRenewalException: $message';
}

/// A listener of `AgentSession.events()` fell [events] events behind.
///
/// It read the ones it held, in order, and its stream ended here rather than go on with a hole
/// in it. The session goes on, its tool calls answered: `events()` again reads what comes next.
final class FellBehindException extends AgentsException {
  /// Creates a fell-behind exception reporting [events] buffered before truncation.
  const FellBehindException(this.events);

  /// How many events it held, unread, when its stream ended.
  final int events;

  @override
  String get message =>
      'a reader of the session\'s events fell $events behind, so its stream ended; the session '
      'goes on';

  @override
  String toString() => 'FellBehindException: $message';
}

/// The agent reported something going wrong in the conversation, over its socket rather than
/// in answer to a request: `Conversation.failure`.
final class ReportedException extends AgentsException {
  /// Creates an agent-reported exception from optional [code], [type], [docUrl], [context], and
  /// [message].
  ReportedException({
    this.code = '',
    this.type = '',
    this.docUrl = '',
    this.context = '',
    String message = '',
  }) : message = message.isNotEmpty
           ? message
           : 'the agent reported a failure${context.isEmpty ? '' : ' in $context'}'
                 '${code.isEmpty ? '' : ' ($code)'}';

  /// What a program branches on, such as `prompt_injection` for a question the screen refused,
  /// or empty when the router named none.
  final String code;

  /// The router error envelope type, such as `invalid_request` or `unavailable`, or empty when
  /// the router named none.
  final String type;

  /// Where [code] is explained, as the router wrote it, or empty when none was given.
  final String docUrl;

  /// The part of the agent that failed, such as `stt`, `llm`, `tts` or `edge`, or empty when
  /// the router named none.
  final String context;

  /// What went wrong, for a person to read.
  ///
  /// Never empty: when the agent gave no sentence it says what the report does name, such as
  /// "the agent reported a failure in llm (rate_limited)", so a banner showing it is never blank.
  @override
  final String message;

  /// Equal when [code], [type], [docUrl], [context] and [message] are, so a conversation
  /// reporting the same thing again is equal to the one before.
  @override
  bool operator ==(Object other) =>
      other is ReportedException &&
      other.code == code &&
      other.type == type &&
      other.docUrl == docUrl &&
      other.context == context &&
      other.message == message;

  @override
  int get hashCode => Object.hash(code, type, docUrl, context, message);

  @override
  String toString() => 'ReportedException${code.isEmpty ? '' : ' ($code)'}: $message';
}

/// Stream Video answered a join, a mute or a camera change with a failure; [message] is what it
/// said.
///
/// What it threw instead of answering is a [TransportException].
final class CallFailedException extends AgentsException {
  /// Creates a call-failure exception with Stream Video's error [message].
  const CallFailedException(this.message);

  @override
  final String message;

  @override
  String toString() => 'CallFailedException: $message';
}

/// What was asked for cannot be done as things stand.
///
/// Not a mistake in how the app calls this SDK, but something a correct app can meet: a session
/// that ended or keeps no transcript, a voice session that left its call, a Stream client
/// connected as somebody else or let go while it opened, a router that admits no anonymous
/// guests, a tool call shown on a message the agent did not write or waiting for somebody else,
/// or an empty id. [message] says which, and what to do instead.
final class ConfigurationException extends AgentsException {
  /// Creates a configuration exception explaining why the call cannot proceed.
  const ConfigurationException(this.message);

  @override
  final String message;

  @override
  String toString() => 'ConfigurationException: $message';
}
