import 'dart:convert';

import 'wire.dart';

/// Who said something.
final class Participant {
  /// Creates a participant with optional [id], [userId], and [name].
  const Participant({this.id = '', this.userId = '', this.name = ''});

  /// Decodes a participant from a JSON event payload.
  factory Participant.fromJson(Map<String, Object?> fields) => Participant(
    id: _text(fields['id']),
    userId: _text(fields['user_id']),
    name: _text(fields['name']),
  );

  /// The participant's call-scoped identifier.
  final String id;

  /// The participant's Stream user identifier.
  final String userId;

  /// The participant's display name, or empty when none was sent.
  final String name;

  /// What to show for this participant: their name, or their user id when they have none.
  String get display => name.isEmpty ? userId : name;

  @override
  bool operator ==(Object other) =>
      other is Participant && other.id == id && other.userId == userId && other.name == name;

  @override
  int get hashCode => Object.hash(id, userId, name);
}

/// The router's name for an event, kept as the string it sent.
///
/// The events the router documents are named here. One it added after this SDK shipped is kept
/// as it came, equal to none of the names here, so a `switch` with a `default` covers both, and
/// an event named here later breaks no app. Two kinds are equal when their names are, and a
/// kind is that name wherever a `String` is taken. `AgentSession.on` takes any of them.
extension type const AgentEventKind(String _) implements String {
  /// The agent joined the session or call.
  static const joined = AgentEventKind('joined');

  /// A participant joined the session or call.
  static const participantJoined = AgentEventKind('participant_joined');

  /// A participant left the session or call.
  static const participantLeft = AgentEventKind('participant_left');

  /// A participant started speaking: `participant`, `at`, and the `line_id` that the line's
  /// `hearing` and `heard` carry later.
  static const speechStarted = AgentEventKind('speech_started');

  /// A participant stopped speaking: `participant`, `at` and the same `line_id`.
  static const speechStopped = AgentEventKind('speech_stopped');

  /// Interim transcription while a participant is still speaking.
  static const hearing = AgentEventKind('hearing');

  /// Final transcription of what a participant said.
  static const heard = AgentEventKind('heard');

  /// An agent turn-taking or routing decision.
  static const decision = AgentEventKind('decision');

  /// The agent began generating a reply.
  static const responding = AgentEventKind('responding');

  /// An incremental text chunk of the agent's reply.
  static const responseDelta = AgentEventKind('response_delta');

  /// An incremental chunk of the model's reasoning for the current turn.
  static const reasoningDelta = AgentEventKind('reasoning_delta');

  /// An incremental chunk of interactive UI streamed for the current turn.
  static const uiDelta = AgentEventKind('ui_delta');

  /// The interactive UI payload for the current turn finished streaming.
  static const uiCompleted = AgentEventKind('ui_completed');

  /// The agent finished generating its reply.
  static const responded = AgentEventKind('responded');

  /// A guardrail refused the turn, saying why in `reason`.
  static const blocked = AgentEventKind('blocked');

  /// An agent utterance finished playing on the call.
  static const spoke = AgentEventKind('spoke');

  /// A completed conversation turn summary.
  static const turn = AgentEventKind('turn');

  /// Work was delegated to a background skill or sub-task.
  static const delegated = AgentEventKind('delegated');

  /// A delegated background task completed.
  static const taskSettled = AgentEventKind('task_settled');

  /// A delegated background task was cancelled.
  static const taskCancelled = AgentEventKind('task_cancelled');

  /// The model requested execution of a client tool.
  static const toolCall = AgentEventKind('tool_call');

  /// A pending client tool call was cancelled by the router.
  static const toolCancel = AgentEventKind('tool_cancel');

  /// A tool call is waiting for user approval.
  static const toolHeld = AgentEventKind('tool_held');

  /// A legacy tool execution started event.
  static const toolStarted = AgentEventKind('tool_started');

  /// A legacy tool progress update event.
  static const toolUpdated = AgentEventKind('tool_updated');

  /// A legacy tool execution finished event.
  static const toolRan = AgentEventKind('tool_ran');

  /// A tracked tool call started executing or waiting for approval.
  static const toolCallStarted = AgentEventKind('tool_call.started');

  /// A tracked tool call reported a progress update.
  static const toolCallProgress = AgentEventKind('tool_call.progress');

  /// A tracked tool call finished with success, failure, or cancellation.
  static const toolCallFinished = AgentEventKind('tool_call.finished');

  /// The conversation was transferred to another agent or target.
  static const transferred = AgentEventKind('transferred');

  /// A DTMF or keypad press was received.
  static const pressed = AgentEventKind('pressed');

  /// A knowledge or search lookup completed.
  static const lookedUp = AgentEventKind('looked_up');

  /// A brief backchannel acknowledgment from the agent or participant.
  static const backchannel = AgentEventKind('backchannel');

  /// The agent's current reply or speech was interrupted.
  static const interrupted = AgentEventKind('interrupted');

  /// Overlapping speech between participant and agent was resolved.
  static const overlapDecided = AgentEventKind('overlap_decided');

  /// Earlier conversation history was compacted into a summary.
  static const conversationCompacted = AgentEventKind('conversation_compacted');

  /// A persistent text session's message as it now is: `conversation_id` and `message`.
  static const conversationUpdated = AgentEventKind('conversation_updated');

  /// A connector tool requires additional OAuth scopes before running.
  static const connectorScopeRequired = AgentEventKind('connector_scope_required');

  /// A command the router took, with its receipt.
  static const commandAccepted = AgentEventKind('command_accepted');

  /// A command an `interrupt` naming its request stopped, with its last receipt.
  static const commandStopped = AgentEventKind('command_stopped');

  /// The session moved onto other models partway through a call.
  static const modelsChanged = AgentEventKind('models_changed');

  /// The agent reported a runtime error during the session.
  static const error = AgentEventKind('error');

  /// The agent left the call or session.
  static const left = AgentEventKind('left');

  /// A line the agent says as written rather than asking the model, such as its greeting. On
  /// a call it comes in place of `responded`, the model's answer to somebody.
  static const said = AgentEventKind('said');

  /// One of the agent's utterances started being heard on the call. It comes before its
  /// `spoke`.
  static const speaking = AgentEventKind('speaking');

  /// One attempt at a provider: what for, which model, and how long it took.
  static const modelCall = AgentEventKind('model_call');

  /// A `tool_approval` no waiting call took, with the ids it named and `reason`.
  static const toolApprovalIgnored = AgentEventKind('tool_approval_ignored');

  /// A `tool_result` no call took, with the ids it named and `reason`.
  static const toolResultIgnored = AgentEventKind('tool_result_ignored');

  /// An optional connector the session opened without: `name`, `connector_id` and `reason`.
  static const connectorUnavailable = AgentEventKind('connector_unavailable');

  /// The first frame of a socket opened to resume: the `cursor` it carries on from, and
  /// `complete`, false when some frames after it were no longer kept.
  static const resumed = AgentEventKind('resumed');

  /// Sent every `interval_ms` to a socket opened with `healthcheck=true`, so a client that
  /// cannot see the WebSocket pings can tell the socket is dead. It carries no `cursor`.
  static const healthcheck = AgentEventKind('healthcheck');
}

/// One event on a session's socket.
///
/// The fields are kept as they arrived, so an event added to the router after this SDK
/// shipped still reaches the caller, its [kind] carrying the router's name for it. Switching on
/// [kind] covers what is known; `event['whatever']` covers the rest.
final class AgentEvent {
  /// Creates an event of [type] with optional raw payload [fields].
  const AgentEvent(this.type, [this.fields = const {}]);

  /// Reads one frame, or returns null for one that is not a JSON object with a type.
  ///
  /// Null rather than a throw, because an unreadable frame is skipped rather than ending the
  /// conversation, which is what the router does with a command it cannot read.
  static AgentEvent? tryParse(String frame) {
    final Object? decoded;
    try {
      decoded = jsonDecode(frame);
    } on FormatException {
      return null;
    }
    if (decoded is! Map || decoded['type'] is! String) {
      return null;
    }
    final fields = decoded.cast<String, Object?>();
    return AgentEvent(fields['type'] as String, {
      for (final MapEntry(:key, :value) in fields.entries)
        if (key != 'type') key: value,
    });
  }

  /// The router's own name for this event, always present.
  final String type;

  /// The event's fields, flattened as the router sends them.
  final Map<String, Object?> fields;

  /// What kind of event this is, which is one of the constants on [AgentEventKind] unless the
  /// router added it after this SDK shipped.
  AgentEventKind get kind => AgentEventKind(type);

  /// Returns the raw field value for [key], or null if absent.
  Object? operator [](String key) => fields[key];

  /// What was said, transcribed or generated, depending on the event.
  String get text => _text(fields['text']);

  /// The turn this belongs to, or the empty string for events outside a turn.
  String get turnId => _text(fields['turn_id']);

  /// Who this is about, or null for the events that are about nobody.
  Participant? get participant => switch (fields['participant']) {
    final Map<Object?, Object?> who => Participant.fromJson(who.cast<String, Object?>()),
    _ => null,
  };

  /// What went wrong, for `error` and for the events that carry a failure of their own.
  String get errorText => _text(fields['error']);

  /// What went wrong on an `error` event, or null for any other event.
  AgentError? get error => kind == AgentEventKind.error
      ? AgentError(
          code: _text(fields['code']),
          type: _text(fields['error_type']),
          docUrl: _text(fields['doc_url']),
          context: AgentErrorContext(_text(fields['context'])),
          message: errorText,
        )
      : null;

  /// A tool the model wants run, or null when this event is not a tool call.
  ToolCall? get toolCall => kind == AgentEventKind.toolCall
      ? ToolCall(
          id: _text(fields['id']),
          name: _text(fields['name']),
          arguments: _text(fields['arguments']),
          requestId: _text(fields['request_id']),
          turnId: turnId,
          run: fields['run'] != false,
          approved: fields['approved'] == true,
        )
      : null;

  /// The call's whole state on a `tool_call.started`, `tool_call.progress` or
  /// `tool_call.finished`, or null for any other event.
  ToolCallState? get toolCallState => switch (kind) {
    AgentEventKind.toolCallStarted ||
    AgentEventKind.toolCallProgress ||
    AgentEventKind.toolCallFinished when _text(fields['tool_call_id']).isNotEmpty => ToolCallState(
      id: _text(fields['tool_call_id']),
      tool: _text(fields['tool']),
      turnId: turnId,
      status: ToolCallStatus(_text(fields['status'])),
      progress: _text(fields['progress']),
      startedAt: parseRouterDate(_text(fields['started_at'])),
      duration: Duration(
        milliseconds: switch (fields['duration_ms']) {
          final num ms when ms.isFinite && ms.abs() <= _longestMilliseconds => ms.toInt(),
          _ => 0,
        },
      ),
      approvedAt: parseRouterDate(_text(fields['approved_at'])),
      rejectedAt: parseRouterDate(_text(fields['rejected_at'])),
      error: _text(fields['error']),
      displayTitle: _text(fields['display_title']),
      custom: switch (fields['custom']) {
        final Map<String, Object?> custom => custom,
        _ => const {},
      },
    ),
    _ => null,
  };

  /// A connector tool call the provider refused because the person's own connection lacks
  /// access it asked for, and the step-up consent the router began for it, or null when this
  /// event is not one. The old grant keeps working until the step-up succeeds, and the same
  /// call works afterwards in the same session.
  ///
  /// The person grants it as they sign in to a connector: in a session opened with a
  /// `SessionOptions.returnUrl` in the app's own scheme, open
  /// [ConnectorScopeRequired.authorizationUrl] in a web authentication sheet whose callback is
  /// that scheme, and the router carries the consent back to the app. In a session opened
  /// without one, the launch page waits for a page of the dashboard to hand it the token, so an
  /// app cannot finish it.
  ConnectorScopeRequired? get connectorScopeRequired =>
      kind == AgentEventKind.connectorScopeRequired
      ? ConnectorScopeRequired(
          name: _text(fields['name']),
          connectorId: _text(fields['connector_id']),
          connectionId: _text(fields['connection_id']),
          scopes: [
            if (fields['scopes'] case final List<Object?> scopes) ...scopes.whereType<String>(),
          ],
          authorizationId: _text(fields['authorization_id']),
          launchUrl: _text(fields['launch_url']),
          handoffToken: _text(fields['handoff_token']),
          expiresAt: parseRouterDate(_text(fields['expires_at'])),
        )
      : null;

  @override
  String toString() => 'AgentEvent($type)';
}

/// The part of the agent that reported a failure, as the router names it.
///
/// A context the router added after this SDK shipped is kept as it came, equal to none of the
/// names here, so a `switch` over it needs a `default`.
extension type const AgentErrorContext(String _) implements String {
  /// The language model provider.
  static const llm = AgentErrorContext('llm');

  /// The speech-to-speech realtime model provider.
  static const sts = AgentErrorContext('sts');

  /// The speech-to-text transcription provider.
  static const stt = AgentErrorContext('stt');

  /// The text-to-speech synthesis provider.
  static const tts = AgentErrorContext('tts');

  /// The WebRTC edge or call media transport.
  static const edge = AgentErrorContext('edge');

  /// Tool execution or invocation handling.
  static const tool = AgentErrorContext('tool');

  /// Client command handling over the session socket.
  static const command = AgentErrorContext('command');

  /// Conversation history compaction.
  static const compaction = AgentErrorContext('compaction');

  /// Task or turn dispatch inside the router.
  static const dispatch = AgentErrorContext('dispatch');

  /// Agent workflow or orchestration flow.
  static const flow = AgentErrorContext('flow');
}

/// A failure the agent reported on the session's socket.
final class AgentError {
  /// Creates an agent error from optional [code], [type], [docUrl], [context], and [message].
  const AgentError({
    this.code = '',
    this.type = '',
    this.docUrl = '',
    this.context = const AgentErrorContext(''),
    this.message = '',
  });

  /// What a program branches on, such as `prompt_injection` or `rate_limited`, or empty when
  /// the router named none.
  final String code;

  /// The router error envelope type, such as `invalid_request` or `unavailable`, or empty when
  /// the router named none.
  final String type;

  /// Where [code] is explained, as the router wrote it, or empty when none was given.
  final String docUrl;

  /// The part of the agent that failed, such as [AgentErrorContext.llm], or empty when the
  /// router named none.
  final AgentErrorContext context;

  /// What went wrong, as the router sent it, or empty when none was given.
  final String message;

  /// Returns a copy of this error with the given fields replaced.
  AgentError copyWith({
    String? code,
    String? type,
    String? docUrl,
    AgentErrorContext? context,
    String? message,
  }) => AgentError(
    code: code ?? this.code,
    type: type ?? this.type,
    docUrl: docUrl ?? this.docUrl,
    context: context ?? this.context,
    message: message ?? this.message,
  );

  @override
  bool operator ==(Object other) =>
      identical(other, this) ||
      other is AgentError &&
          other.code == code &&
          other.type == type &&
          other.docUrl == docUrl &&
          other.context == context &&
          other.message == message;

  @override
  int get hashCode => Object.hash(code, type, docUrl, context, message);

  @override
  String toString() =>
      'AgentError(code: $code, type: $type, context: $context, message: $message'
      '${docUrl.isEmpty ? '' : ', docUrl: $docUrl'})';
}

/// The access a connector tool call needs, and where the person grants it.
final class ConnectorScopeRequired {
  /// Creates a connector scope-consent requirement event payload.
  const ConnectorScopeRequired({
    required this.name,
    required this.connectorId,
    required this.connectionId,
    required this.scopes,
    required this.authorizationId,
    required this.launchUrl,
    required this.handoffToken,
    this.expiresAt,
  });

  /// The binding's alias.
  final String name;

  /// The connector identifier on the router.
  final String connectorId;

  /// The user's existing connection identifier for this connector.
  final String connectionId;

  /// What the provider asked for, empty for a claims challenge.
  final List<String> scopes;

  /// The identifier of this pending step-up authorization request.
  final String authorizationId;

  /// The base URL to open for granting the additional scopes.
  final String launchUrl;

  /// The one-time handoff token appended as a URL fragment by [authorizationUrl].
  final String handoffToken;

  /// When this authorization request expires, if reported.
  final DateTime? expiresAt;

  /// What an app opens to grant it: [launchUrl] with [handoffToken] in its fragment, which no
  /// server and no Referer sees. Null when [launchUrl] is not an absolute URL.
  Uri? get authorizationUrl {
    final launch = Uri.tryParse(launchUrl);
    if (launch == null || !launch.hasScheme) {
      return null;
    }
    return launch.replace(fragment: 'handoff_token=$handoffToken');
  }

  /// Returns a copy of this payload with the given fields replaced.
  ConnectorScopeRequired copyWith({
    String? name,
    String? connectorId,
    String? connectionId,
    List<String>? scopes,
    String? authorizationId,
    String? launchUrl,
    String? handoffToken,
    DateTime? expiresAt,
  }) => ConnectorScopeRequired(
    name: name ?? this.name,
    connectorId: connectorId ?? this.connectorId,
    connectionId: connectionId ?? this.connectionId,
    scopes: scopes ?? this.scopes,
    authorizationId: authorizationId ?? this.authorizationId,
    launchUrl: launchUrl ?? this.launchUrl,
    handoffToken: handoffToken ?? this.handoffToken,
    expiresAt: expiresAt ?? this.expiresAt,
  );

  @override
  bool operator ==(Object other) =>
      identical(other, this) ||
      other is ConnectorScopeRequired &&
          other.name == name &&
          other.connectorId == connectorId &&
          other.connectionId == connectionId &&
          _deepEquals(other.scopes, scopes) &&
          other.authorizationId == authorizationId &&
          other.launchUrl == launchUrl &&
          other.handoffToken == handoffToken &&
          other.expiresAt == expiresAt;

  @override
  int get hashCode => Object.hash(
    name,
    connectorId,
    connectionId,
    Object.hashAll(scopes),
    authorizationId,
    launchUrl,
    handoffToken,
    expiresAt,
  );

  @override
  String toString() =>
      'ConnectorScopeRequired(name: $name, connectorId: $connectorId, '
      'connectionId: $connectionId, scopes: $scopes, authorizationId: $authorizationId, '
      'launchUrl: $launchUrl, handoffToken: [redacted], expiresAt: $expiresAt)';
}

/// A request from the model to run one of the caller's functions.
final class ToolCall {
  /// Creates a tool invocation request from the model.
  const ToolCall({
    required this.id,
    required this.name,
    required this.arguments,
    this.requestId = '',
    this.turnId = '',
    this.run = true,
    this.approved = false,
  });

  /// The unique identifier for this tool call.
  final String id;

  /// The declared name of the tool being called.
  final String name;

  /// Whether this device is the one to run it.
  ///
  /// Every watcher of the session is sent every call, and only one of them runs it.
  final bool run;

  /// Whether the person already said yes to it, on a voice call, so nobody asks again.
  final bool approved;

  /// The arguments as the model wrote them, which is a JSON object encoded as a string.
  final String arguments;

  /// The request that made this call, which its result has to repeat. Empty for
  /// most calls.
  final String requestId;

  /// The turn identifier that made this call, or empty when absent.
  final String turnId;

  /// The arguments decoded, or an empty map if the model wrote something else.
  Map<String, Object?> get argumentValues {
    try {
      final decoded = jsonDecode(arguments);
      return decoded is Map ? decoded.cast<String, Object?>() : const {};
    } on FormatException {
      return const {};
    }
  }

  /// Returns a copy of this tool call with the given fields replaced.
  ToolCall copyWith({
    String? id,
    String? name,
    String? arguments,
    String? requestId,
    String? turnId,
    bool? run,
    bool? approved,
  }) => ToolCall(
    id: id ?? this.id,
    name: name ?? this.name,
    arguments: arguments ?? this.arguments,
    requestId: requestId ?? this.requestId,
    turnId: turnId ?? this.turnId,
    run: run ?? this.run,
    approved: approved ?? this.approved,
  );

  @override
  bool operator ==(Object other) =>
      identical(other, this) ||
      other is ToolCall &&
          other.id == id &&
          other.name == name &&
          other.arguments == arguments &&
          other.requestId == requestId &&
          other.turnId == turnId &&
          other.run == run &&
          other.approved == approved;

  @override
  int get hashCode => Object.hash(id, name, arguments, requestId, turnId, run, approved);

  @override
  String toString() =>
      'ToolCall(id: $id, name: $name, requestId: $requestId, turnId: $turnId, '
      'run: $run, approved: $approved)';
}

/// Where a tool call stands, as the router names it.
///
/// A status the router added after this SDK shipped is kept as it came, equal to none of the
/// names here, so a `switch` over it needs a `default`.
extension type const ToolCallStatus(String _) implements String {
  /// The tool call is currently running.
  static const inProgress = ToolCallStatus('in_progress');

  /// Held for a person's approval.
  static const waiting = ToolCallStatus('waiting');

  /// The tool call completed successfully.
  static const success = ToolCallStatus('success');

  /// The tool call ended with an error.
  static const failed = ToolCallStatus('failed');

  /// The tool call was cancelled or declined before finishing.
  static const cancelled = ToolCallStatus('cancelled');

  /// Whether the call is over. A status this SDK does not know is not.
  bool get isFinished => this == success || this == failed || this == cancelled;
}

/// One tool call as the session last reported it, whichever process runs it.
final class ToolCallState {
  /// Creates a snapshot of a tracked tool call's state.
  const ToolCallState({
    required this.id,
    required this.tool,
    required this.status,
    this.turnId = '',
    this.progress = '',
    this.startedAt,
    this.duration = Duration.zero,
    this.approvedAt,
    this.rejectedAt,
    this.error = '',
    this.displayTitle = '',
    this.custom = const {},
  });

  /// The call's `tool_call_id`.
  final String id;

  /// The declared name of the tool.
  final String tool;

  /// The turn identifier this tool call belongs to, or empty when absent.
  final String turnId;

  /// The current execution status of the tool call.
  final ToolCallStatus status;

  /// The last thing said about the call while it runs, such as "Searching for flights", or the
  /// question it waits on.
  final String progress;

  /// When execution of the tool call started, if reported.
  final DateTime? startedAt;

  /// From [startedAt] to this report; once finished, how long the call took.
  final Duration duration;

  /// When a person allowed the call.
  final DateTime? approvedAt;

  /// When a person declined the call, or its wait for them passed.
  final DateTime? rejectedAt;

  /// Why a failed call failed, or what a declined one shows.
  final String error;

  /// What the call is doing, such as "Checking the weather", as its tool was declared with, or
  /// empty for none.
  final String displayTitle;

  /// What the tool last sent for the app to show, such as a card under the message. Kept once the
  /// call finishes.
  final Map<String, Object?> custom;

  /// What to call the call in the conversation: [progress] while it runs or waits, otherwise
  /// [displayTitle], or [tool] for a tool declared without one.
  String get title {
    final running = status == ToolCallStatus.inProgress || status == ToolCallStatus.waiting;
    if (running && progress.isNotEmpty) return progress;
    return displayTitle.isEmpty ? tool : displayTitle;
  }

  /// Returns a copy of this tool call state with the given fields replaced.
  ToolCallState copyWith({
    String? id,
    String? tool,
    String? turnId,
    ToolCallStatus? status,
    String? progress,
    DateTime? startedAt,
    Duration? duration,
    DateTime? approvedAt,
    DateTime? rejectedAt,
    String? error,
    String? displayTitle,
    Map<String, Object?>? custom,
  }) => ToolCallState(
    id: id ?? this.id,
    tool: tool ?? this.tool,
    turnId: turnId ?? this.turnId,
    status: status ?? this.status,
    progress: progress ?? this.progress,
    startedAt: startedAt ?? this.startedAt,
    duration: duration ?? this.duration,
    approvedAt: approvedAt ?? this.approvedAt,
    rejectedAt: rejectedAt ?? this.rejectedAt,
    error: error ?? this.error,
    displayTitle: displayTitle ?? this.displayTitle,
    custom: custom ?? this.custom,
  );

  @override
  bool operator ==(Object other) =>
      identical(other, this) ||
      other is ToolCallState &&
          other.id == id &&
          other.tool == tool &&
          other.turnId == turnId &&
          other.status == status &&
          other.progress == progress &&
          other.startedAt == startedAt &&
          other.duration == duration &&
          other.approvedAt == approvedAt &&
          other.rejectedAt == rejectedAt &&
          other.error == error &&
          other.displayTitle == displayTitle &&
          _deepEquals(other.custom, custom);

  @override
  int get hashCode => Object.hash(
    id,
    tool,
    turnId,
    status,
    progress,
    startedAt,
    duration,
    approvedAt,
    rejectedAt,
    error,
    displayTitle,
    _deepHash(custom),
  );

  @override
  String toString() => 'ToolCallState($id, $tool, $status)';
}

bool _deepEquals(Object? a, Object? b) {
  if (identical(a, b)) return true;
  if (a is Map<Object?, Object?> && b is Map<Object?, Object?>) {
    if (a.length != b.length) return false;
    for (final MapEntry(:key, :value) in a.entries) {
      if (!b.containsKey(key) || !_deepEquals(value, b[key])) return false;
    }
    return true;
  }
  if (a is List<Object?> && b is List<Object?>) {
    if (a.length != b.length) return false;
    for (var i = 0; i < a.length; i++) {
      if (!_deepEquals(a[i], b[i])) return false;
    }
    return true;
  }
  return a == b;
}

int _deepHash(Object? value) {
  if (value is Map<Object?, Object?>) {
    return Object.hashAllUnordered([
      for (final MapEntry(:key, :value) in value.entries)
        Object.hash(_deepHash(key), _deepHash(value)),
    ]);
  }
  if (value is List<Object?>) {
    return Object.hashAll([for (final item in value) _deepHash(item)]);
  }
  return value.hashCode;
}

String _text(Object? value) => value is String ? value : '';

/// About the most milliseconds a [Duration] holds, which counts microseconds in 64 bits.
///
/// A double, since a web build has no exact one for the true bound, 9223372036854775.
const _longestMilliseconds = 9223372036854774.0;
