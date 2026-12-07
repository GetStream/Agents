import 'dart:async';

import 'package:meta/meta.dart';

import 'agent_event.dart';
import 'errors.dart';
import 'models.dart';

/// Runs a tool. What it returns is given to the model as the result; throwing tells the model
/// the tool failed, and why, in the error's message.
typedef ToolHandler = Future<String> Function(Map<String, Object?> arguments);

/// Runs a tool that shows pictures as well as words, as [ToolHandler] does.
typedef ToolOutputHandler = Future<ToolOutput> Function(Map<String, Object?> arguments);

/// Who runs a tool, as a persistent conversation shows it.
enum ToolExecutor {
  /// The caller's backend. What the router assumes when nothing is said.
  server,

  /// A person's device: the call is shown as awaiting the device of the person whose command
  /// it answers, with its arguments, which every channel member can read.
  client,
}

/// A function of yours the agent can call.
///
/// The agent runs in the backend but the tool runs here, which is the point: a tool can read
/// the signed-in user's data, or something only the device knows, without any of it leaving
/// the device. The router asks over the session socket and waits for the answer.
final class AgentTool {
  /// A tool that answers in words. For one that shows pictures too, see
  /// [AgentTool.withPictures].
  AgentTool({
    required this.name,
    required this.description,
    required ToolHandler run,
    this.parameters,
    this.displayTitle,
    this.executor,
    this.approval,
  }) : run = ((arguments) async => ToolOutput(text: await run(arguments)));

  /// A tool that answers with pictures as well as words, such as a frame from the camera.
  ///
  ///     AgentTool.withPictures(
  ///       name: 'photograph_room',
  ///       description: 'Take a photo of the room.',
  ///       run: (_) async =>
  ///           ToolOutput(text: 'the room', images: [AgentImage('data:image/jpeg;base64,...')]),
  ///     )
  const AgentTool.withPictures({
    required this.name,
    required this.description,
    required this.run,
    this.parameters,
    this.displayTitle,
    this.executor,
    this.approval,
  });

  /// What the model calls it. Must be unique within a session.
  final String name;

  /// What it is for, in the words the model reads to decide whether to call it.
  final String description;

  /// A JSON Schema object describing the arguments, or null for a tool that takes none.
  final Map<String, Object?>? parameters;

  /// Runs the tool. What it returns is given to the model as the result; throwing tells the
  /// model the tool failed, and why, in the error's message.
  ///
  /// A call the router no longer waits for is cancelled: read [isCancelled] or [cancelled]
  /// to stop there.
  final ToolOutputHandler run;

  /// What a call is doing, in words for the people in the conversation, such as "Checking
  /// your location". Up to 80 characters, shown on the reply's tool call attachment.
  final String? displayTitle;

  /// Who runs it. Null leaves it to the router, which is [ToolExecutor.server].
  final ToolExecutor? executor;

  /// What a person is asked before each call runs, or null to run every call straight away.
  /// A call that asks waits in `AgentSession.approvals` until `AgentSession.decide` answers it.
  final ToolApproval? approval;

  /// Whether the call this code runs for was cancelled.
  ///
  /// A call is cancelled when the router no longer waits for it, because its timeout passed
  /// or the person interrupted it, and when its session closes, detaches, is deleted or loses
  /// its socket. Nothing [run] returns or throws after that is sent. False outside a call's
  /// [run].
  static bool get isCancelled => _currentCall?.isCompleted ?? false;

  /// Completes once the call this code runs for is cancelled, as [isCancelled] says.
  ///
  /// Hand it to what the tool waits on, so the wait ends with the call:
  ///
  ///     final response = await client.send(
  ///       http.AbortableRequest('GET', uri, abortTrigger: AgentTool.cancelled),
  ///     );
  ///
  /// The call is the one whose [run] this code runs in, across its awaits. Code [run] did not
  /// start, such as a listener added before the call, runs outside it and gets a future that
  /// never completes, as code outside any call does.
  static Future<void> get cancelled {
    final call = _currentCall;
    if (call == null) {
      // Outside a tool call: nothing ever cancels it.
      return Completer<void>().future;
    }
    return call.future;
  }

  /// A tool whose arguments [fromJson] reads into a [T] before [run] gets them.
  ///
  /// [parameters] is still what the model is shown; [fromJson] only reads what it sends. One
  /// that throws, such as on a missing argument, tells the model the tool failed, as [run]
  /// throwing does.
  ///
  ///     AgentTool.typed<WeatherLookup>(
  ///       name: 'weather_lookup',
  ///       description: 'Look up the current weather for a location',
  ///       parameters: AgentTool.strings({'location': 'a city or region'}, required: ['location']),
  ///       fromJson: WeatherLookup.fromJson,
  ///       run: (lookup) => weather.today(lookup.location),
  ///     )
  static AgentTool typed<T>({
    required String name,
    required String description,
    required T Function(Map<String, Object?> json) fromJson,
    required Future<String> Function(T arguments) run,
    Map<String, Object?>? parameters,
    String? displayTitle,
    ToolExecutor? executor,
    ToolApproval? approval,
  }) => AgentTool(
    name: name,
    description: description,
    run: (arguments) async => run(fromJson(arguments)),
    parameters: parameters,
    displayTitle: displayTitle,
    executor: executor,
    approval: approval,
  );

  /// A tool whose arguments [fromJson] reads into a [T] before [run] gets them, and that
  /// answers with pictures as well as words, as [AgentTool.withPictures] does.
  static AgentTool typedWithPictures<T>({
    required String name,
    required String description,
    required T Function(Map<String, Object?> json) fromJson,
    required Future<ToolOutput> Function(T arguments) run,
    Map<String, Object?>? parameters,
    String? displayTitle,
    ToolExecutor? executor,
    ToolApproval? approval,
  }) => AgentTool.withPictures(
    name: name,
    description: description,
    run: (arguments) async => run(fromJson(arguments)),
    parameters: parameters,
    displayTitle: displayTitle,
    executor: executor,
    approval: approval,
  );

  /// A JSON Schema object for a tool whose arguments are all strings.
  ///
  /// A convenience for the common shape; for anything else, write the object yourself.
  ///
  ///     AgentTool.strings({'location': 'the city, e.g. Boulder, CO'}, required: ['location'])
  static Map<String, Object?> strings(
    Map<String, String> properties, {
    List<String> required = const [],
  }) => {
    'type': 'object',
    'properties': {
      for (final MapEntry(key: name, value: description) in properties.entries)
        name: {'type': 'string', 'description': description},
    },
    'required': required,
  };
}

/// The cancellation of the call whose `run` the current code runs in, null outside one.
Completer<void>? get _currentCall => Zone.current[_callKey] as Completer<void>?;

/// The zone value [runCall] keeps a call's cancellation under.
final _callKey = Object();

/// Runs [body] as the call [cancellation] cancels, which [AgentTool.isCancelled] and
/// [AgentTool.cancelled] read, across its awaits.
@internal
R runCall<R>(Completer<void> cancellation, R Function() body) =>
    runZoned(body, zoneValues: {_callKey: cancellation});

/// The most of a tool's failure the model is told, in UTF-16 code units.
const _mostFailureUnits = 1024;

/// What the model is told of a tool failing with [error]: the error's message, cut to 1,024
/// characters.
///
/// The message is what the error was made with, without the type that `toString()` puts in
/// front of it ("Bad state: "), since the model reads it and may say it to the person: an
/// [AgentsException] is told as its [AgentsException.message]. An
/// error with no message, or an empty one, or whose `toString()` adds more than its type, such
/// as a [RangeError]'s index or an [ArgumentError]'s value, is told as `toString()` says it:
/// an empty error would tell the model the tool worked.
@internal
String toolFailure(
  Object error, {
  ToolCall? call,
  String Function(ToolCall call, Object error)? onToolError,
}) {
  if (onToolError != null && call != null) {
    String? formatted;
    try {
      formatted = onToolError(call, error);
    } catch (_) {
      formatted = null;
    }
    return _clipped(formatted == null || formatted.isEmpty ? '${call.name} failed' : formatted);
  }
  final message = switch (error) {
    AgentsException(:final message) => message,
    StateError(:final message) => message,
    UnsupportedError(:final message) => message,
    FormatException(source: null, offset: null, :final message) => message,
    ArgumentError(name: null, invalidValue: null, message: final String message)
        when error is! RangeError =>
      message,
    AssertionError(message: final String message) => message,
    Exception() when '$error'.startsWith('Exception: ') => '$error'.substring('Exception: '.length),
    _ => null,
  };
  return _clipped(message == null || message.isEmpty ? '$error' : message);
}

/// [text], cut to [_mostFailureUnits] with an ellipsis where it was cut, never between the two
/// halves of a character such as an emoji.
String _clipped(String text) {
  if (text.length <= _mostFailureUnits) {
    return text;
  }
  var end = _mostFailureUnits;
  // The first half of a surrogate pair.
  if (text.codeUnitAt(end - 1) & 0xFC00 == 0xD800) {
    end -= 1;
  }
  return '${text.substring(0, end)}…';
}

/// What a tool gives the model: words, and pictures beside them, such as a photo the person
/// picked or a frame from the camera.
///
/// The router hands a result's pictures to the agent's `vision` skill on a call, which looks at
/// them and tells the conversation what it found. With no such worker, as in a chat, a model
/// that sees images is shown them with its next reply alone; one that reads only text is told
/// the tool failed. Each picture is a data URI or an https URL, and one socket message holds at
/// most 5 MB, so shrink a photo before returning it.
final class ToolOutput {
  /// Creates a tool output carrying optional [text] and [images].
  const ToolOutput({this.text = '', this.images = const []});

  /// What the tool says.
  final String text;

  /// What the tool shows.
  final List<AgentImage> images;

  /// Returns a copy of this output with the given fields replaced.
  ToolOutput copyWith({String? text, List<AgentImage>? images}) =>
      ToolOutput(text: text ?? this.text, images: images ?? this.images);

  @override
  bool operator ==(Object other) =>
      identical(other, this) ||
      other is ToolOutput && other.text == text && _sameImages(other.images, images);

  @override
  int get hashCode => Object.hash(text, Object.hashAll(images));

  @override
  String toString() => 'ToolOutput(text: $text, images: $images)';
}

/// A tool's question to the person whose message a call answers.
///
/// In a conversation kept in Stream Chat the call's step carries it as `awaiting_approval`,
/// and every channel member can read it: keep anything private out of it. A client tool is
/// asked about only once the router knows the install to address it to; until then, declare
/// it with [ToolExecutor.server].
final class ToolApproval {
  /// Creates a tool approval prompt with [title] and optional supporting copy.
  const ToolApproval({
    required this.title,
    this.message,
    this.reasonArgument,
    this.allowTitle,
    this.declineTitle,
  });

  /// The question, such as "Share your location?". At most 80 characters.
  final String title;

  /// What allowing it shares or does, such as "Only your city is shared."
  final String? message;

  /// The string argument in which the model says why it wants the call, shown beside the
  /// question. Declare it in `parameters` so the model fills it in.
  final String? reasonArgument;

  /// The label of the button that allows the call.
  final String? allowTitle;

  /// The label of the button that declines it.
  final String? declineTitle;

  /// Returns a copy of this approval prompt with the given fields replaced.
  ToolApproval copyWith({
    String? title,
    String? message,
    String? reasonArgument,
    String? allowTitle,
    String? declineTitle,
  }) => ToolApproval(
    title: title ?? this.title,
    message: message ?? this.message,
    reasonArgument: reasonArgument ?? this.reasonArgument,
    allowTitle: allowTitle ?? this.allowTitle,
    declineTitle: declineTitle ?? this.declineTitle,
  );

  @override
  bool operator ==(Object other) =>
      identical(other, this) ||
      other is ToolApproval &&
          other.title == title &&
          other.message == message &&
          other.reasonArgument == reasonArgument &&
          other.allowTitle == allowTitle &&
          other.declineTitle == declineTitle;

  @override
  int get hashCode => Object.hash(title, message, reasonArgument, allowTitle, declineTitle);

  @override
  String toString() =>
      'ToolApproval(title: $title, message: $message, reasonArgument: $reasonArgument, '
      'allowTitle: $allowTitle, declineTitle: $declineTitle)';
}

bool _sameImages(List<AgentImage> a, List<AgentImage> b) {
  if (identical(a, b)) return true;
  if (a.length != b.length) return false;
  for (var i = 0; i < a.length; i++) {
    if (a[i] != b[i]) return false;
  }
  return true;
}
