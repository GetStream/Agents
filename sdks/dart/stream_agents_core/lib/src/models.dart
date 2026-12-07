import 'package:meta/meta.dart';

import 'tools.dart';

/// Whether the agent is still in the conversation, as the router names it.
///
/// A state the router added after this SDK shipped is kept as it came, equal to none of the
/// names here, so a `switch` over it needs a `default`.
extension type const SessionState(String _) implements String {
  /// The session is active and accepting turns or call participation.
  static const live = SessionState('live');

  /// The session has ended and no longer accepts turns.
  static const ended = SessionState('ended');
}

/// How a session hears and speaks, as the router names it.
///
/// A mode the router added after this SDK shipped is kept as it came, equal to none of the
/// names here, so a `switch` over it needs a `default`. It is empty when the router reported
/// none.
extension type const SessionMode(String _) implements String {
  /// A transcriber, a conversation model and a voice.
  static const cascade = SessionMode('cascade');

  /// One speech-to-speech model.
  static const native = SessionMode('native');

  /// In writing.
  static const text = SessionMode('text');
}

/// How the user took part, as the router names it.
///
/// A modality the router added after this SDK shipped is kept as it came, equal to none of the
/// names here, so a `switch` over it needs a `default`.
extension type const SessionModality(String _) implements String {
  /// A written text conversation.
  static const text = SessionModality('text');

  /// A spoken audio conversation.
  static const voice = SessionModality('voice');

  /// A spoken conversation with video or camera input.
  static const video = SessionModality('video');
}

/// A running or finished conversation.
final class Session {
  /// Creates a session record.
  const Session({
    required this.id,
    required this.createdAt,
    required this.modality,
    this.callId = '',
    this.callType = '',
    this.userId = '',
    this.agentId = '',
    this.isText = false,
    this.mode = const SessionMode(''),
    this.state = SessionState.live,
    this.agent = '',
    this.configId = '',
    this.conversationId = '',
    this.instructions = '',
    this.llm = '',
    this.stt = '',
    this.tts = '',
    this.sts = '',
    this.voice = '',
    this.title = '',
    this.description = '',
    this.projectId = '',
    this.team = '',
    this.custom = const {},
    this.isIncognito = false,
    this.forkedFrom = '',
    this.closedAt,
    this.lastResponseAt,
    this.pinnedAt,
  });

  /// What the router holds this session by. It addresses the session and its socket, and it
  /// is not the call id.
  final String id;

  /// The Stream call the agent joined, which is what a video SDK joins. Empty for a text
  /// session.
  final String callId;

  /// The Stream Video call type (for example, `default`), or empty for a text session.
  final String callType;

  /// Who the agent is on the call.
  final String userId;

  /// Keys the transcript and the statistics, and is who the agent's replies are written as in
  /// chat.
  final String agentId;

  /// Whether this session was created as a text-only session.
  final bool isText;

  /// Whether the session is currently live or has ended.
  final SessionState state;

  /// How the session hears and speaks (`cascade`, `native`, or `text`).
  final SessionMode mode;

  /// The modality of the session (`text`, `voice`, or `video`).
  final SessionModality modality;

  /// The agent config's name, as the session was opened against it.
  final String agent;

  /// The identifier of the agent config used for this session.
  final String configId;

  /// The Stream Chat channel the conversation is kept in, as `type:id`. Empty for a call and
  /// for an incognito session.
  final String conversationId;

  /// The system instructions active for this session.
  final String instructions;

  /// The language model answering, once routing has picked it.
  final String llm;

  /// The speech-to-text model used for voice sessions.
  final String stt;

  /// The text-to-speech model used for voice sessions.
  final String tts;

  /// The speech-to-speech model used for native voice sessions.
  final String sts;

  /// The voice identifier used for speech synthesis.
  final String voice;

  /// The labels a person finds the conversation by again. Never shown to the model.
  final String title;

  /// Optional human-readable description of the conversation.
  final String description;

  /// Project identifier used to group and filter sessions.
  final String projectId;

  /// The team the session's usage is counted under. Empty for none.
  final String team;

  /// The caller's own, handed back untouched.
  final Map<String, Object?> custom;

  /// Nothing about the session was recorded, so it cannot be listed, rewound or forked.
  final bool isIncognito;

  /// The session this one was forked from, empty for one opened fresh.
  final String forkedFrom;

  /// When the session was created.
  final DateTime createdAt;

  /// When the session closed, or null while still live.
  final DateTime? closedAt;

  /// When the agent last answered in this session, or null before any response.
  final DateTime? lastResponseAt;

  /// When the user pinned this conversation, null for one that is not pinned.
  final DateTime? pinnedAt;

  /// Returns a copy of this session with the given fields replaced.
  Session copyWith({
    String? id,
    String? callId,
    String? callType,
    String? userId,
    String? agentId,
    bool? isText,
    SessionState? state,
    SessionMode? mode,
    SessionModality? modality,
    String? agent,
    String? configId,
    String? conversationId,
    String? instructions,
    String? llm,
    String? stt,
    String? tts,
    String? sts,
    String? voice,
    String? title,
    String? description,
    String? projectId,
    String? team,
    Map<String, Object?>? custom,
    bool? isIncognito,
    String? forkedFrom,
    DateTime? createdAt,
    DateTime? closedAt,
    DateTime? lastResponseAt,
    DateTime? pinnedAt,
  }) => Session(
    id: id ?? this.id,
    callId: callId ?? this.callId,
    callType: callType ?? this.callType,
    userId: userId ?? this.userId,
    agentId: agentId ?? this.agentId,
    isText: isText ?? this.isText,
    state: state ?? this.state,
    mode: mode ?? this.mode,
    modality: modality ?? this.modality,
    agent: agent ?? this.agent,
    configId: configId ?? this.configId,
    conversationId: conversationId ?? this.conversationId,
    instructions: instructions ?? this.instructions,
    llm: llm ?? this.llm,
    stt: stt ?? this.stt,
    tts: tts ?? this.tts,
    sts: sts ?? this.sts,
    voice: voice ?? this.voice,
    title: title ?? this.title,
    description: description ?? this.description,
    projectId: projectId ?? this.projectId,
    team: team ?? this.team,
    custom: custom ?? this.custom,
    isIncognito: isIncognito ?? this.isIncognito,
    forkedFrom: forkedFrom ?? this.forkedFrom,
    createdAt: createdAt ?? this.createdAt,
    closedAt: closedAt ?? this.closedAt,
    lastResponseAt: lastResponseAt ?? this.lastResponseAt,
    pinnedAt: pinnedAt ?? this.pinnedAt,
  );

  @override
  bool operator ==(Object other) =>
      identical(other, this) ||
      other is Session &&
          other.id == id &&
          other.callId == callId &&
          other.callType == callType &&
          other.userId == userId &&
          other.agentId == agentId &&
          other.isText == isText &&
          other.state == state &&
          other.mode == mode &&
          other.modality == modality &&
          other.agent == agent &&
          other.configId == configId &&
          other.conversationId == conversationId &&
          other.instructions == instructions &&
          other.llm == llm &&
          other.stt == stt &&
          other.tts == tts &&
          other.sts == sts &&
          other.voice == voice &&
          other.title == title &&
          other.description == description &&
          other.projectId == projectId &&
          other.team == team &&
          _sameJson(other.custom, custom) &&
          other.isIncognito == isIncognito &&
          other.forkedFrom == forkedFrom &&
          other.createdAt == createdAt &&
          other.closedAt == closedAt &&
          other.lastResponseAt == lastResponseAt &&
          other.pinnedAt == pinnedAt;

  @override
  int get hashCode => Object.hashAll([
    id,
    callId,
    callType,
    userId,
    agentId,
    isText,
    state,
    mode,
    modality,
    agent,
    configId,
    conversationId,
    instructions,
    llm,
    stt,
    tts,
    sts,
    voice,
    title,
    description,
    projectId,
    team,
    _deepHash(custom),
    isIncognito,
    forkedFrom,
    createdAt,
    closedAt,
    lastResponseAt,
    pinnedAt,
  ]);

  @override
  String toString() => 'Session($id, $state)';
}

/// How answering one turn ended, as the router names it.
///
/// A status the router added after this SDK shipped is kept as it came, equal to none of the
/// names here, so a `switch` over it needs a `default`.
extension type const AgentResponseStatus(String _) implements String {
  /// The agent is still answering this turn.
  static const running = AgentResponseStatus('running');

  /// The agent finished answering this turn.
  static const completed = AgentResponseStatus('completed');

  /// Answering this turn failed with an error.
  static const failed = AgentResponseStatus('failed');

  /// Interrupted by the caller, which is not a failure: what was said still counts.
  static const cancelled = AgentResponseStatus('cancelled');

  /// Refused by the prompt injection screen. A rewind or a fork carries what it asked forward
  /// as withheld.
  static const refused = AgentResponseStatus('refused');
}

/// One turn of a session as the router wrote it down: what was asked, and how answering it
/// ended. This is what a rewind or a fork names.
///
/// Its [id] is not the `turn_id` socket events carry.
final class AgentResponse {
  /// Creates a recorded response turn.
  const AgentResponse({
    required this.id,
    required this.sessionId,
    required this.createdAt,
    required this.status,
    this.said = '',
    this.error = '',
    this.errorCode = '',
    this.finishedAt,
  });

  /// The unique response identifier used for rewinding or forking.
  final String id;

  /// The session identifier this response belongs to.
  final String sessionId;

  /// What the person asked. Empty for a turn the agent started on its own, like a greeting.
  final String said;

  /// How answering this turn ended, or [AgentResponseStatus.running] while in progress.
  final AgentResponseStatus status;

  /// What went wrong, for a failed turn.
  final String error;

  /// The error code for a failed turn, such as `model_failed` or `insufficient_credits`, or empty
  /// when absent.
  final String errorCode;

  /// When this response started.
  final DateTime createdAt;

  /// When this response finished, or null while still running.
  final DateTime? finishedAt;

  /// Returns a copy of this response with the given fields replaced.
  AgentResponse copyWith({
    String? id,
    String? sessionId,
    String? said,
    AgentResponseStatus? status,
    String? error,
    String? errorCode,
    DateTime? createdAt,
    DateTime? finishedAt,
  }) => AgentResponse(
    id: id ?? this.id,
    sessionId: sessionId ?? this.sessionId,
    said: said ?? this.said,
    status: status ?? this.status,
    error: error ?? this.error,
    errorCode: errorCode ?? this.errorCode,
    createdAt: createdAt ?? this.createdAt,
    finishedAt: finishedAt ?? this.finishedAt,
  );

  @override
  bool operator ==(Object other) =>
      identical(other, this) ||
      other is AgentResponse &&
          other.id == id &&
          other.sessionId == sessionId &&
          other.said == said &&
          other.status == status &&
          other.error == error &&
          other.errorCode == errorCode &&
          other.createdAt == createdAt &&
          other.finishedAt == finishedAt;

  @override
  int get hashCode =>
      Object.hash(id, sessionId, said, status, error, errorCode, createdAt, finishedAt);

  @override
  String toString() => 'AgentResponse($id, $status)';
}

/// What one step of a turn was, as the router names it.
///
/// A kind the router added after this SDK shipped is kept as it came, equal to none of the
/// names here, so a `switch` over it needs a `default`.
extension type const ResponseItemKind(String _) implements String {
  /// What the user said or asked.
  static const said = ResponseItemKind('said');

  /// A reasoning step produced by the model.
  static const thought = ResponseItemKind('thought');

  /// A tool call requested by the model.
  static const toolCall = ResponseItemKind('tool_call');

  /// The result returned by a tool call.
  static const toolResult = ResponseItemKind('tool_result');

  /// The agent's spoken or written answer.
  static const answer = ResponseItemKind('answer');

  /// A guardrail refusal recorded for the turn.
  static const blocked = ResponseItemKind('blocked');

  /// An error recorded during the turn.
  static const error = ResponseItemKind('error');
}

/// One thing that happened inside a turn, in the order it happened.
///
/// Deltas are not items: a hundred fragments of one sentence are the sentence.
final class ResponseItem {
  /// Creates a recorded response item.
  const ResponseItem({
    required this.responseId,
    required this.ordinal,
    required this.at,
    required this.kind,
    this.text = '',
    this.toolName = '',
    this.payload = const {},
  });

  /// The response it belongs to, which is what a rewind or a fork names.
  final String responseId;

  /// The position within the response.
  final int ordinal;

  /// What kind of step this item represents.
  final ResponseItemKind kind;

  /// The text content of this item, if any.
  final String text;

  /// The tool name for tool call or tool result items, or empty otherwise.
  final String toolName;

  /// Whatever the kind carries that text cannot: a tool's arguments, a guardrail's reason.
  final Map<String, Object?> payload;

  /// When this item occurred.
  final DateTime at;

  /// Returns a copy of this item with the given fields replaced.
  ResponseItem copyWith({
    String? responseId,
    int? ordinal,
    DateTime? at,
    ResponseItemKind? kind,
    String? text,
    String? toolName,
    Map<String, Object?>? payload,
  }) => ResponseItem(
    responseId: responseId ?? this.responseId,
    ordinal: ordinal ?? this.ordinal,
    at: at ?? this.at,
    kind: kind ?? this.kind,
    text: text ?? this.text,
    toolName: toolName ?? this.toolName,
    payload: payload ?? this.payload,
  );

  @override
  bool operator ==(Object other) =>
      identical(other, this) ||
      other is ResponseItem &&
          other.responseId == responseId &&
          other.ordinal == ordinal &&
          other.at == at &&
          other.kind == kind &&
          other.text == text &&
          other.toolName == toolName &&
          _sameJson(other.payload, payload);

  @override
  int get hashCode =>
      Object.hash(responseId, ordinal, at, kind, text, toolName, _deepHash(payload));

  @override
  String toString() => 'ResponseItem($responseId#$ordinal, $kind)';
}

/// Somebody talking to an agent before signing up.
///
/// The [token] is a Stream user token with role guest: it is what the chat and video SDKs
/// connect with, and what a router verifying tokens takes as this guest.
final class Guest {
  /// Creates a guest user identity with a non-empty [id] and [token].
  const Guest({
    required this.id,
    required this.token,
    this.name = '',
    this.custom = const {},
    this.expiresAt,
  }) : assert(id != '', 'a guest needs an id'),
       assert(token != '', 'a guest needs a token');

  /// The guest's Stream user identifier.
  final String id;

  /// The Stream guest authentication token.
  final String token;

  /// Optional display name for the guest.
  final String name;

  /// What the app attached to the guest. Equality reads it, so a map passed in is not changed
  /// afterwards; guests the SDK hands out carry an unmodifiable one.
  final Map<String, Object?> custom;

  /// When the token stops working, or null when the router did not say.
  final DateTime? expiresAt;

  /// Equal when every field is, the name, custom and expiry included: a guest read back from a
  /// store equals the one written to it, and one whose name, custom or expiry changed does not.
  @override
  bool operator ==(Object other) =>
      other is Guest &&
      other.id == id &&
      other.token == token &&
      other.name == name &&
      _sameJson(other.custom, custom) &&
      other.expiresAt == expiresAt;

  @override
  int get hashCode => Object.hash(id, token, name, expiresAt);

  /// Who the guest is, never their token.
  @override
  String toString() =>
      'Guest(id: $id, token: [redacted], name: $name, custom: $custom, expiresAt: $expiresAt)';
}

/// Who a new guest is, for a transcript a person reads later.
final class GuestOptions {
  /// Creates options for minting or returning a guest user.
  const GuestOptions({this.name, this.custom, this.fresh = false});

  /// Optional display name for the guest.
  final String? name;

  /// Optional custom metadata attached to the guest.
  final Map<String, Object?>? custom;

  /// Mint a new guest even if one is remembered.
  ///
  /// For a "not me" button: the person holding the phone is somebody else, and the remembered
  /// guest would hand them the last one's conversations.
  final bool fresh;

  /// Returns a copy of these options with the given fields replaced.
  GuestOptions copyWith({String? name, Map<String, Object?>? custom, bool? fresh}) => GuestOptions(
    name: name ?? this.name,
    custom: custom ?? this.custom,
    fresh: fresh ?? this.fresh,
  );

  @override
  bool operator ==(Object other) =>
      identical(other, this) ||
      other is GuestOptions &&
          other.name == name &&
          _sameJson(other.custom, custom) &&
          other.fresh == fresh;

  @override
  int get hashCode => Object.hash(name, _deepHash(custom), fresh);

  @override
  String toString() => 'GuestOptions(name: $name, custom: $custom, fresh: $fresh)';
}

/// An image handed to the model alongside a question.
final class AgentImage {
  /// Creates an image attachment from [url] with optional [detail].
  const AgentImage(this.url, {this.detail});

  /// An absolute HTTP(S) URL or a base64 data URI.
  final String url;

  /// How closely the model looks.
  ///
  /// Null lets the model decide.
  final ImageDetail? detail;

  /// Returns a copy of this image with the given fields replaced.
  AgentImage copyWith({String? url, ImageDetail? detail}) =>
      AgentImage(url ?? this.url, detail: detail ?? this.detail);

  @override
  bool operator ==(Object other) =>
      identical(other, this) || other is AgentImage && other.url == url && other.detail == detail;

  @override
  int get hashCode => Object.hash(url, detail);

  @override
  String toString() => 'AgentImage($url, detail: $detail)';
}

/// How closely the model looks at an [AgentImage].
enum ImageDetail {
  /// Lets the model pick the appropriate resolution automatically.
  auto,

  /// Uses low-resolution inspection for faster, lower-token processing.
  low,

  /// Uses high-resolution inspection for fine visual details.
  high,
}

/// What a session should be, for the cases the shorthands do not cover.
///
/// Everything is optional because everything has an answer already: a named config decides
/// what this does not say, and the router decides what the config does not. A field left
/// null is left out of the request, never sent as a copy of the server's default.
final class SessionOptions {
  /// Creates options for opening a new session.
  const SessionOptions({
    this.id,
    this.agent,
    this.configId,
    this.startVoice = false,
    this.title,
    this.description,
    this.projectId,
    this.custom,
    this.incognito,
    this.tools = const [],
    this.returnUrl,
    this.memory,
    this.timezone,
    this.watch = true,
    this.ui,
  });

  /// An id to hold the session by, for a caller that wants to know it before the session
  /// exists: up to 64 letters, digits, `-` and `_`. One already taken is refused with a 409.
  /// Left out, the router generates one.
  final String? id;

  /// The agent config to start from, by the name it was stored under.
  final String? agent;

  /// The agent config to start from, by id. Naming both this and [agent] is refused.
  final String? configId;

  /// Has the agent join the session's own call, `agent:<session id>`, as soon as it opens.
  /// False holds the conversation in writing until [AgentSession.startVoice] starts it.
  final bool startVoice;

  /// What to call the conversation, for a list a person reads. Never shown to the model.
  final String? title;

  /// Optional description for the conversation. Never shown to the model.
  final String? description;

  /// What the conversation belongs to, to list and filter sessions by. Sent from a device it
  /// tags no usage: only your backend's is the conversation's "project" cost tag.
  final String? projectId;

  /// Anything of the caller's own. Sessions can be queried by it.
  final Map<String, Object?>? custom;

  /// Hold the conversation and record nothing about it. It cannot be found, rewound or
  /// forked afterwards, which is the point.
  final bool? incognito;

  /// Functions of yours the agent may call, answered on this device.
  final List<AgentTool> tools;

  /// Where a sign-in the conversation asks for goes back to. Name the app's own scheme in
  /// reverse domain form, such as `com.example.app:/connected`, and the router hands the
  /// browser back to the app. It is kept with the session, so a conversation carried on later
  /// goes back there too. Null sends the sign-in back to the dashboard, which a phone cannot
  /// open.
  final String? returnUrl;

  /// Has the agent remember the signed-in user: what it learned about them before is recalled
  /// here, and what it learns here is kept for their next session. Null remembers nothing, and
  /// an [incognito] session recalls but keeps nothing new.
  final SessionMemory? memory;

  /// The user's IANA zone, such as `Europe/Amsterdam`, which the device knows and the router
  /// does not. Dart's own `DateTime.timeZoneName` is an abbreviation such as `CET`, not a
  /// zone, so read it with a plugin such as `flutter_timezone`. The agent reads dates in it,
  /// and it is remembered as the user's for the scheduled tasks that follow. Null sends none,
  /// and a zone the router does not know is refused.
  final String? timezone;

  /// Whether to follow the conversation over its socket, which is what answers [tools] and
  /// reports what the agent is doing word by word.
  ///
  /// False opens it without a socket: [tools] are not declared, nothing here answers a call,
  /// and `interrupt`, `decide`, `events` and `addTools` throw a [StateError]. Turns go
  /// in through `responses.create` and are read back from `responses.items`. A session opened
  /// with `voice()` is followed whatever this says, since the call's transcript and tools are
  /// what it is for.
  final bool watch;

  /// Whether the model is told its config's UI instructions in this session.
  ///
  /// False is for an app that shows no UI: they are left out and prose is the expected answer,
  /// but it does not prevent the model from writing UI, and a block it writes still reaches the
  /// reply. Null leaves them in. Reopening or forking the session keeps it.
  final bool? ui;

  /// Returns a copy of these options with the given fields replaced.
  SessionOptions copyWith({
    String? id,
    String? agent,
    String? configId,
    bool? startVoice,
    String? title,
    String? description,
    String? projectId,
    Map<String, Object?>? custom,
    bool? incognito,
    List<AgentTool>? tools,
    String? returnUrl,
    SessionMemory? memory,
    String? timezone,
    bool? watch,
    bool? ui,
  }) => SessionOptions(
    id: id ?? this.id,
    agent: agent ?? this.agent,
    configId: configId ?? this.configId,
    startVoice: startVoice ?? this.startVoice,
    title: title ?? this.title,
    description: description ?? this.description,
    projectId: projectId ?? this.projectId,
    custom: custom ?? this.custom,
    incognito: incognito ?? this.incognito,
    tools: tools ?? this.tools,
    returnUrl: returnUrl ?? this.returnUrl,
    memory: memory ?? this.memory,
    timezone: timezone ?? this.timezone,
    watch: watch ?? this.watch,
    ui: ui ?? this.ui,
  );

  @override
  bool operator ==(Object other) =>
      identical(other, this) ||
      other is SessionOptions &&
          other.id == id &&
          other.agent == agent &&
          other.configId == configId &&
          other.startVoice == startVoice &&
          other.title == title &&
          other.description == description &&
          other.projectId == projectId &&
          _sameJson(other.custom, custom) &&
          other.incognito == incognito &&
          _sameList(other.tools, tools) &&
          other.returnUrl == returnUrl &&
          other.memory == memory &&
          other.timezone == timezone &&
          other.watch == watch &&
          other.ui == ui;

  @override
  int get hashCode => Object.hashAll([
    id,
    agent,
    configId,
    startVoice,
    title,
    description,
    projectId,
    _deepHash(custom),
    incognito,
    Object.hashAll(tools),
    returnUrl,
    memory,
    timezone,
    watch,
    ui,
  ]);

  @override
  String toString() =>
      'SessionOptions(id: $id, agent: $agent, configId: $configId, startVoice: $startVoice, '
      'title: $title, projectId: $projectId, incognito: $incognito, tools: ${tools.length}, '
      'timezone: $timezone, watch: $watch, ui: $ui)';
}

/// What a session remembers about the user [Backend.setUser] names.
///
/// It is always theirs: a device recalls nobody else's. With no user set, nothing is recalled
/// or kept.
final class SessionMemory {
  /// Creates memory recall options with optional [filter] labels and [appId].
  const SessionMemory({this.filter = const {}, this.appId});

  /// Your own labels, which narrow what is recalled. They cannot widen it past the user, and
  /// since a device may set them or leave them out, they keep none of the user's other memories
  /// out of reach: memories a user must not reach across groups, such as workspaces, need a user
  /// id per group, which your backend names.
  final Map<String, String> filter;

  /// Narrows what is recalled to one of your apps sharing a memory account. As with [filter], a
  /// device may leave it out, so it keeps nothing of the user's out of reach.
  final String? appId;

  /// Returns a copy of these memory options with the given fields replaced.
  SessionMemory copyWith({Map<String, String>? filter, String? appId}) =>
      SessionMemory(filter: filter ?? this.filter, appId: appId ?? this.appId);

  @override
  bool operator ==(Object other) =>
      identical(other, this) ||
      other is SessionMemory && _sameJson(other.filter, filter) && other.appId == appId;

  @override
  int get hashCode => Object.hash(_deepHash(filter), appId);

  @override
  String toString() => 'SessionMemory(filter: $filter, appId: $appId)';
}

/// What to change about a conversation while continuing it as a new one.
///
/// Null means the fork keeps what the parent had.
final class ForkOptions {
  /// Creates options for forking an existing session.
  const ForkOptions({
    this.responseId,
    this.agent,
    this.configId,
    this.title,
    this.description,
    this.projectId,
    this.custom,
    this.incognito,
    this.withoutHistory = false,
  }) : assert(
         !(withoutHistory && responseId != null),
         'a fork at a response carries the history up to it',
       );

  /// Carry the history only up to the end of this response, and branch from there.
  final String? responseId;

  /// Another agent config to continue as, by name.
  final String? agent;

  /// Another agent config to continue as, by id.
  final String? configId;

  /// Replacement title for the forked session, or null to keep the parent's.
  final String? title;

  /// Replacement description for the forked session, or null to keep the parent's.
  final String? description;

  /// Replacement project identifier for the forked session, or null to keep the parent's.
  final String? projectId;

  /// Replacement custom metadata for the forked session, or null to keep the parent's.
  final Map<String, Object?>? custom;

  /// Whether the forked session is incognito, or null to keep the parent's setting.
  final bool? incognito;

  /// Start the fork with none of the parent's history. Cannot be combined with [responseId],
  /// which is a point in that history.
  final bool withoutHistory;

  /// Returns a copy of these fork options with the given fields replaced.
  ForkOptions copyWith({
    String? responseId,
    String? agent,
    String? configId,
    String? title,
    String? description,
    String? projectId,
    Map<String, Object?>? custom,
    bool? incognito,
    bool? withoutHistory,
  }) => ForkOptions(
    responseId: responseId ?? this.responseId,
    agent: agent ?? this.agent,
    configId: configId ?? this.configId,
    title: title ?? this.title,
    description: description ?? this.description,
    projectId: projectId ?? this.projectId,
    custom: custom ?? this.custom,
    incognito: incognito ?? this.incognito,
    withoutHistory: withoutHistory ?? this.withoutHistory,
  );

  @override
  bool operator ==(Object other) =>
      identical(other, this) ||
      other is ForkOptions &&
          other.responseId == responseId &&
          other.agent == agent &&
          other.configId == configId &&
          other.title == title &&
          other.description == description &&
          other.projectId == projectId &&
          _sameJson(other.custom, custom) &&
          other.incognito == incognito &&
          other.withoutHistory == withoutHistory;

  @override
  int get hashCode => Object.hash(
    responseId,
    agent,
    configId,
    title,
    description,
    projectId,
    _deepHash(custom),
    incognito,
    withoutHistory,
  );

  @override
  String toString() =>
      'ForkOptions(responseId: $responseId, agent: $agent, configId: $configId, title: $title, '
      'projectId: $projectId, incognito: $incognito, withoutHistory: $withoutHistory)';
}

/// Which of this caller's conversations to list, in the shape the router reads.
///
/// Each one is a condition, and [SessionFilter.and] and [SessionFilter.or] put conditions
/// together: each takes 1 to 10 filters, and they nest at most 3 deep.
///
///     SessionFilter.or([SessionFilter.projectId('a'), SessionFilter.projectId('b')])
///     SessionFilter.and([SessionFilter.projectIdIn(['a', 'b']), SessionFilter.agent('support')])
///
/// A device only ever lists its own user's conversations, so there is no filter by user, and
/// none by review score, which only a backend may read. Words are searched for with
/// `Sessions.search`, which is why there is no filter by text either.
sealed class SessionFilter {
  const SessionFilter._();

  /// Only this project's: `{"project_id": {"$eq": id}}`.
  const factory SessionFilter.projectId(String id) = _ProjectId;

  /// Any of these projects', up to 50: `{"project_id": {"$in": ids}}`.
  const factory SessionFilter.projectIdIn(List<String> ids) = _ProjectIdIn;

  /// Only the ones opened against the agent of this name: `{"agent": name}`.
  ///
  /// An agent's own `Sessions` already names its agent, and one named at the top of the
  /// filter is replaced by it.
  const factory SessionFilter.agent(String name) = _Agent;

  /// Every one of these holds: `{"$and": [...]}`.
  const factory SessionFilter.and(List<SessionFilter> filters) = _And;

  /// At least one of these holds: `{"$or": [...]}`.
  const factory SessionFilter.or(List<SessionFilter> filters) = _Or;

  /// The filter as it goes on the wire, with the router's own key names.
  Map<String, Object?> toJson();
}

final class _ProjectId extends SessionFilter {
  const _ProjectId(this.id) : super._();

  final String id;

  @override
  Map<String, Object?> toJson() => {
    'project_id': {r'$eq': id},
  };

  @override
  bool operator ==(Object other) => other is _ProjectId && other.id == id;

  @override
  int get hashCode => id.hashCode;

  @override
  String toString() => 'SessionFilter.projectId($id)';
}

final class _ProjectIdIn extends SessionFilter {
  const _ProjectIdIn(this.ids) : super._();

  final List<String> ids;

  @override
  Map<String, Object?> toJson() => {
    'project_id': {r'$in': ids},
  };

  @override
  bool operator ==(Object other) => other is _ProjectIdIn && _sameList(other.ids, ids);

  @override
  int get hashCode => Object.hashAll(ids);

  @override
  String toString() => 'SessionFilter.projectIdIn($ids)';
}

final class _Agent extends SessionFilter {
  const _Agent(this.name) : super._();

  final String name;

  @override
  Map<String, Object?> toJson() => {'agent': name};

  @override
  bool operator ==(Object other) => other is _Agent && other.name == name;

  @override
  int get hashCode => name.hashCode;

  @override
  String toString() => 'SessionFilter.agent($name)';
}

final class _And extends SessionFilter {
  const _And(this.filters) : super._();

  final List<SessionFilter> filters;

  @override
  Map<String, Object?> toJson() => {
    r'$and': [for (final filter in filters) filter.toJson()],
  };

  @override
  bool operator ==(Object other) => other is _And && _sameList(other.filters, filters);

  @override
  int get hashCode => Object.hash(_And, Object.hashAll(filters));

  @override
  String toString() => 'SessionFilter.and($filters)';
}

final class _Or extends SessionFilter {
  const _Or(this.filters) : super._();

  final List<SessionFilter> filters;

  @override
  Map<String, Object?> toJson() => {
    r'$or': [for (final filter in filters) filter.toJson()],
  };

  @override
  bool operator ==(Object other) => other is _Or && _sameList(other.filters, filters);

  @override
  int get hashCode => Object.hash(_Or, Object.hashAll(filters));

  @override
  String toString() => 'SessionFilter.or($filters)';
}

bool _sameList<T>(List<T> a, List<T> b) {
  if (a.length != b.length) return false;
  for (var i = 0; i < a.length; i++) {
    if (a[i] != b[i]) return false;
  }
  return true;
}

/// One step of the order a query lists conversations in.
///
/// Leaving the sort out is `[SessionSort.lastMessageAt()]`. `[SessionSort.pinned]` or
/// `[SessionSort.pinned, SessionSort.lastMessageAt()]` lists the pinned ones first. A device
/// cannot sort by review score, and there is no sort by relevance: a search, `Sessions.search`,
/// is in order of how well it matched and takes no sort.
final class SessionSort {
  const SessionSort._(this.field, this.direction);

  /// By when the agent last answered, or when the session began if it has not: most recent
  /// first, or oldest first when [ascending].
  const SessionSort.lastMessageAt({bool ascending = false})
    : field = 'last_message_at',
      direction = ascending ? 1 : -1;

  /// The pinned conversations first. It comes first in a sort, and [lastMessageAt] may follow.
  static const pinned = SessionSort._('pinned', -1);

  /// The router's name for the field: `last_message_at` or `pinned`.
  @internal
  final String field;

  /// -1 is descending and 1 ascending.
  @internal
  final int direction;

  @override
  bool operator ==(Object other) =>
      other is SessionSort && other.field == field && other.direction == direction;

  @override
  int get hashCode => Object.hash(field, direction);

  @override
  String toString() => 'SessionSort($field, $direction)';
}

/// One page of a list, and where the next one starts.
final class ListPage<T> {
  /// Creates a page of [items] with pagination cursor metadata.
  const ListPage(this.items, {this.hasMore = false, this.nextCursor});

  /// The items returned in this page.
  final List<T> items;

  /// Whether there is a page after this one.
  final bool hasMore;

  /// What to ask for the next page with, null on the last one.
  final String? nextCursor;
}

/// Which of this user's tasks to list. Null or empty leaves a filter out.
final class ScheduledTaskQuery {
  /// Creates a filter query for listing scheduled tasks.
  const ScheduledTaskQuery({this.state, this.configId, this.sessionId, this.limit, this.cursor});

  /// Only the ones in this state.
  final ScheduledTaskState? state;

  /// Only the ones on this agent config.
  final String? configId;

  /// Only the ones following up in this conversation.
  final String? sessionId;

  /// Up to 200. Left out is 25.
  final int? limit;

  /// The [ListPage.nextCursor] of the page before, asked with the same filters. Left out is
  /// the first page.
  final String? cursor;

  /// Returns a copy of this query with the given fields replaced.
  ScheduledTaskQuery copyWith({
    ScheduledTaskState? state,
    String? configId,
    String? sessionId,
    int? limit,
    String? cursor,
  }) => ScheduledTaskQuery(
    state: state ?? this.state,
    configId: configId ?? this.configId,
    sessionId: sessionId ?? this.sessionId,
    limit: limit ?? this.limit,
    cursor: cursor ?? this.cursor,
  );

  @override
  bool operator ==(Object other) =>
      identical(other, this) ||
      other is ScheduledTaskQuery &&
          other.state == state &&
          other.configId == configId &&
          other.sessionId == sessionId &&
          other.limit == limit &&
          other.cursor == cursor;

  @override
  int get hashCode => Object.hash(state, configId, sessionId, limit, cursor);

  @override
  String toString() =>
      'ScheduledTaskQuery(state: $state, configId: $configId, sessionId: $sessionId, '
      'limit: $limit, cursor: $cursor)';
}

/// Something an agent will do for the user later: a reminder, a check-in, a recurring report.
final class ScheduledTask {
  /// Creates a scheduled task record.
  const ScheduledTask({
    required this.id,
    required this.createdAt,
    required this.updatedAt,
    required this.state,
    required this.createdBy,
    this.title = '',
    this.instructions = '',
    this.schedule = const ScheduledTaskSchedule(),
    this.deliverTo = const [],
    this.quietHours,
    this.nextRunAt,
    this.upcoming = const [],
    this.lastRunAt,
    this.consecutiveFailures = 0,
    this.sessionId = '',
    this.configId = '',
    this.custom = const {},
  });

  /// The unique identifier of this scheduled task.
  final String id;

  /// A short name the user will recognise.
  final String title;

  /// What the agent is told when the task comes due.
  final String instructions;

  /// The recurrence and timing schedule for this task.
  final ScheduledTaskSchedule schedule;

  /// Where an occurrence goes, in order, the first that lands: `conversation`, `sms`,
  /// `whatsapp`, `imessage` or `phone`.
  final List<String> deliverTo;

  /// The part of the day an occurrence is held through, or null for no hold.
  final ScheduledTaskQuietHours? quietHours;

  /// The current lifecycle state of this task.
  final ScheduledTaskState state;

  /// Null when there is none left.
  final DateTime? nextRunAt;

  /// Up to the next five occurrences.
  final List<DateTime> upcoming;

  /// When a run last finished, or null when none has.
  final DateTime? lastRunAt;

  /// Failed occurrences in a row. Five fail a repeat and one fails a one-shot, a run that
  /// failed with `already_called` not counting.
  final int consecutiveFailures;

  /// Who created this task (`agent` or `api`).
  final ScheduledTaskCreatedBy createdBy;

  /// The conversation the task follows up in. Empty until its first occurrence opens one.
  final String sessionId;

  /// The agent config identifier that runs this task.
  final String configId;

  /// Anything the backend that made the task kept on it.
  final Map<String, Object?> custom;

  /// When this task was created.
  final DateTime createdAt;

  /// When this task was last modified.
  final DateTime updatedAt;

  /// Returns a copy of this task with the given fields replaced.
  ScheduledTask copyWith({
    String? id,
    String? title,
    String? instructions,
    ScheduledTaskSchedule? schedule,
    List<String>? deliverTo,
    ScheduledTaskQuietHours? quietHours,
    ScheduledTaskState? state,
    DateTime? nextRunAt,
    List<DateTime>? upcoming,
    DateTime? lastRunAt,
    int? consecutiveFailures,
    ScheduledTaskCreatedBy? createdBy,
    String? sessionId,
    String? configId,
    Map<String, Object?>? custom,
    DateTime? createdAt,
    DateTime? updatedAt,
  }) => ScheduledTask(
    id: id ?? this.id,
    title: title ?? this.title,
    instructions: instructions ?? this.instructions,
    schedule: schedule ?? this.schedule,
    deliverTo: deliverTo ?? this.deliverTo,
    quietHours: quietHours ?? this.quietHours,
    state: state ?? this.state,
    nextRunAt: nextRunAt ?? this.nextRunAt,
    upcoming: upcoming ?? this.upcoming,
    lastRunAt: lastRunAt ?? this.lastRunAt,
    consecutiveFailures: consecutiveFailures ?? this.consecutiveFailures,
    createdBy: createdBy ?? this.createdBy,
    sessionId: sessionId ?? this.sessionId,
    configId: configId ?? this.configId,
    custom: custom ?? this.custom,
    createdAt: createdAt ?? this.createdAt,
    updatedAt: updatedAt ?? this.updatedAt,
  );

  @override
  bool operator ==(Object other) =>
      identical(other, this) ||
      other is ScheduledTask &&
          other.id == id &&
          other.title == title &&
          other.instructions == instructions &&
          other.schedule == schedule &&
          _sameJson(other.deliverTo, deliverTo) &&
          other.quietHours == quietHours &&
          other.state == state &&
          other.nextRunAt == nextRunAt &&
          _sameJson(other.upcoming, upcoming) &&
          other.lastRunAt == lastRunAt &&
          other.consecutiveFailures == consecutiveFailures &&
          other.createdBy == createdBy &&
          other.sessionId == sessionId &&
          other.configId == configId &&
          _sameJson(other.custom, custom) &&
          other.createdAt == createdAt &&
          other.updatedAt == updatedAt;

  @override
  int get hashCode => Object.hashAll([
    id,
    title,
    instructions,
    schedule,
    Object.hashAll(deliverTo),
    quietHours,
    state,
    nextRunAt,
    Object.hashAll(upcoming),
    lastRunAt,
    consecutiveFailures,
    createdBy,
    sessionId,
    configId,
    _deepHash(custom),
    createdAt,
    updatedAt,
  ]);

  @override
  String toString() => 'ScheduledTask($id, $state)';
}

/// Whether a task will come due, as the router names it.
///
/// A state the router added after this SDK shipped is kept as it came, equal to none of the
/// names here, so a `switch` over it needs a `default`.
extension type const ScheduledTaskState(String _) implements String {
  /// The task is active and will fire on its next scheduled occurrence.
  static const active = ScheduledTaskState('active');

  /// The task is paused and will not fire until resumed.
  static const paused = ScheduledTaskState('paused');

  /// A one-shot that ran, or a repeat past its end.
  static const completed = ScheduledTaskState('completed');

  /// A one-shot whose occurrence failed, or a repeat paused after five failed occurrences in a
  /// row, a run that failed with `already_called` not counting. `ScheduledTasks.resume` clears
  /// it.
  static const failed = ScheduledTaskState('failed');
}

/// Who made a task, as the router names it.
///
/// A maker the router added after this SDK shipped is kept as it came, equal to none of the
/// names here, so a `switch` over it needs a `default`.
extension type const ScheduledTaskCreatedBy(String _) implements String {
  /// The model, in a conversation.
  static const agent = ScheduledTaskCreatedBy('agent');

  /// The app's backend.
  static const api = ScheduledTaskCreatedBy('api');
}

/// When a task comes due. On a change, exactly one of [at] and [after] is given.
final class ScheduledTaskSchedule {
  /// Creates a task schedule specification.
  const ScheduledTaskSchedule({
    this.at,
    this.after,
    this.repeat,
    this.timezone,
    this.until,
    this.description = '',
  });

  /// When it first runs as the user's clock reads it, `2026-10-20T09:00:00`. With an offset or
  /// `Z` it is that instant.
  final String? at;

  /// How long from now instead, an ISO 8601 duration: `PT20M`, `P1D`. Never read back.
  final String? after;

  /// Null for once. Otherwise an RRULE without DTSTART or UNTIL: `FREQ=DAILY`,
  /// `FREQ=WEEKLY;BYDAY=MO,WE,FR`.
  final String? repeat;

  /// An IANA zone, such as `Europe/Amsterdam`. Null keeps the task's own.
  final String? timezone;

  /// The last local date it repeats on, inclusive: `2026-12-31`.
  final String? until;

  /// What the schedule says in one sentence, written by the router and never sent.
  final String description;

  @override
  bool operator ==(Object other) =>
      other is ScheduledTaskSchedule &&
      other.at == at &&
      other.after == after &&
      other.repeat == repeat &&
      other.timezone == timezone &&
      other.until == until &&
      other.description == description;

  @override
  int get hashCode => Object.hash(at, after, repeat, timezone, until, description);
}

/// Where the next occurrence moves to.
sealed class ScheduledTaskNext {
  const ScheduledTaskNext();

  /// As the user's clock reads it, in the task's zone: `2026-10-20T09:00:00`.
  const factory ScheduledTaskNext.at(String at) = ScheduledTaskNextAt;

  /// How long from now, an ISO 8601 duration: `PT15M`.
  const factory ScheduledTaskNext.after(String duration) = ScheduledTaskNextAfter;
}

/// [ScheduledTaskNext.at].
final class ScheduledTaskNextAt extends ScheduledTaskNext {
  /// Moves the next occurrence to the timestamp [at].
  const ScheduledTaskNextAt(this.at);

  /// Local or offset timestamp for the next occurrence.
  final String at;

  @override
  bool operator ==(Object other) => other is ScheduledTaskNextAt && other.at == at;

  @override
  int get hashCode => at.hashCode;
}

/// [ScheduledTaskNext.after].
final class ScheduledTaskNextAfter extends ScheduledTaskNext {
  /// Moves the next occurrence to [duration] from now.
  const ScheduledTaskNextAfter(this.duration);

  /// ISO 8601 duration until the next occurrence (for example, `PT15M`).
  final String duration;

  @override
  bool operator ==(Object other) => other is ScheduledTaskNextAfter && other.duration == duration;

  @override
  int get hashCode => duration.hashCode;
}

/// The part of the user's day an occurrence that comes due in is held through, as their clock
/// reads it. It may run past midnight: `22:00` to `07:00` holds the night.
final class ScheduledTaskQuietHours {
  /// Creates a quiet-hours window from [start] to [end] in `HH:MM` local time.
  const ScheduledTaskQuietHours({required this.start, required this.end});

  /// Start time of the quiet window in `HH:MM` format.
  final String start;

  /// End time of the quiet window in `HH:MM` format.
  final String end;

  @override
  bool operator ==(Object other) =>
      other is ScheduledTaskQuietHours && other.start == start && other.end == end;

  @override
  int get hashCode => Object.hash(start, end);
}

/// One time a task came due, or was run by hand.
final class ScheduledTaskRun {
  /// Creates a scheduled task run record.
  const ScheduledTaskRun({
    required this.id,
    required this.scheduledFor,
    required this.trigger,
    required this.state,
    this.taskId = '',
    this.deliveredTo = '',
    this.sessionId = '',
    this.attempts = 0,
    this.startedAt,
    this.finishedAt,
    this.error = '',
  });

  /// The unique identifier of this run.
  final String id;

  /// The scheduled task identifier this run belongs to.
  final String taskId;

  /// When the occurrence was due.
  final DateTime scheduledFor;

  /// What triggered this run (`schedule` or `manual`).
  final ScheduledTaskRunTrigger trigger;

  /// The current or terminal state of this run.
  final ScheduledTaskRunState state;

  /// Where the follow-up landed: `conversation`, `sms`, `whatsapp`, `imessage` or `phone`.
  /// Empty until it lands.
  final String deliveredTo;

  /// The session identifier opened or updated by this run, or empty if none.
  final String sessionId;

  /// Number of delivery attempts made for this run.
  final int attempts;

  /// When execution of this run began, or null if not yet started.
  final DateTime? startedAt;

  /// When execution of this run finished, or null while still running.
  final DateTime? finishedAt;

  /// Why it failed or was missed, as a short code such as `delivery_failed` or `task_paused`.
  /// Empty otherwise.
  final String error;

  @override
  bool operator ==(Object other) =>
      other is ScheduledTaskRun &&
      other.id == id &&
      other.taskId == taskId &&
      other.scheduledFor == scheduledFor &&
      other.trigger == trigger &&
      other.state == state &&
      other.deliveredTo == deliveredTo &&
      other.sessionId == sessionId &&
      other.attempts == attempts &&
      other.startedAt == startedAt &&
      other.finishedAt == finishedAt &&
      other.error == error;

  @override
  int get hashCode => Object.hash(
    id,
    taskId,
    scheduledFor,
    trigger,
    state,
    deliveredTo,
    sessionId,
    attempts,
    startedAt,
    finishedAt,
    error,
  );

  @override
  String toString() => 'ScheduledTaskRun($id, $state)';
}

/// What set a run going, as the router names it.
///
/// A trigger the router added after this SDK shipped is kept as it came, equal to none of the
/// names here, so a `switch` over it needs a `default`.
extension type const ScheduledTaskRunTrigger(String _) implements String {
  /// It came due.
  static const schedule = ScheduledTaskRunTrigger('schedule');

  /// It was run by hand.
  static const manual = ScheduledTaskRunTrigger('manual');
}

/// How a run went, as the router names it.
///
/// A state the router added after this SDK shipped is kept as it came, equal to none of the
/// names here, so a `switch` over it needs a `default`.
extension type const ScheduledTaskRunState(String _) implements String {
  /// Retries included.
  static const running = ScheduledTaskRunState('running');

  /// The run was delivered successfully.
  static const delivered = ScheduledTaskRunState('delivered');

  /// The run failed after exhausting its delivery attempts.
  static const failed = ScheduledTaskRunState('failed');

  /// Too late to be worth delivering, or due while the task was paused.
  static const missed = ScheduledTaskRunState('missed');
}

/// Whether two values decoded from JSON hold the same thing, maps and lists compared by what
/// is in them.
bool _sameJson(Object? a, Object? b) {
  if (identical(a, b)) return true;
  if (a is Map<Object?, Object?> && b is Map<Object?, Object?>) {
    if (a.length != b.length) return false;
    for (final MapEntry(:key, :value) in a.entries) {
      if (!b.containsKey(key) || !_sameJson(value, b[key])) return false;
    }
    return true;
  }
  if (a is List<Object?> && b is List<Object?>) {
    if (a.length != b.length) return false;
    for (var i = 0; i < a.length; i++) {
      if (!_sameJson(a[i], b[i])) return false;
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
