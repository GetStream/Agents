import 'package:meta/meta.dart';

import 'tools.dart';

/// Whether the agent is still in the conversation, as the router names it.
///
/// A state the router added after this SDK shipped is kept as it came, equal to none of the
/// names here, so a `switch` over it needs a `default`.
extension type const SessionState(String _) implements String {
  static const live = SessionState('live');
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
  static const text = SessionModality('text');
  static const voice = SessionModality('voice');
  static const video = SessionModality('video');
}

/// A running or finished conversation.
final class Session {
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
  final String callType;

  /// Who the agent is on the call.
  final String userId;

  /// Keys the transcript and the statistics, and is who the agent's replies are written as in
  /// chat.
  final String agentId;
  final bool isText;
  final SessionState state;
  final SessionMode mode;
  final SessionModality modality;

  /// The agent config's name, as the session was opened against it.
  final String agent;
  final String configId;

  /// The Stream Chat channel the conversation is kept in, as `type:id`. Empty for a call and
  /// for an incognito session.
  final String conversationId;
  final String instructions;

  /// The models answering, once routing has picked them.
  final String llm;
  final String stt;
  final String tts;
  final String sts;
  final String voice;

  /// The labels a person finds the conversation by again. Never shown to the model.
  final String title;
  final String description;
  final String projectId;

  /// The team the session's usage is counted under. Empty for none.
  final String team;

  /// The caller's own, handed back untouched.
  final Map<String, Object?> custom;

  /// Nothing about the session was recorded, so it cannot be listed, rewound or forked.
  final bool isIncognito;

  /// The session this one was forked from, empty for one opened fresh.
  final String forkedFrom;
  final DateTime createdAt;
  final DateTime? closedAt;
  final DateTime? lastResponseAt;

  /// When the user pinned this conversation, null for one that is not pinned.
  final DateTime? pinnedAt;

  @override
  bool operator ==(Object other) =>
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
    Object.hashAllUnordered(custom.keys),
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
  static const running = AgentResponseStatus('running');
  static const completed = AgentResponseStatus('completed');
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
  const AgentResponse({
    required this.id,
    required this.sessionId,
    required this.createdAt,
    required this.status,
    this.said = '',
    this.error = '',
    this.finishedAt,
  });

  final String id;
  final String sessionId;

  /// What the person asked. Empty for a turn the agent started on its own, like a greeting.
  final String said;
  final AgentResponseStatus status;

  /// What went wrong, for a failed turn.
  final String error;
  final DateTime createdAt;
  final DateTime? finishedAt;

  @override
  bool operator ==(Object other) =>
      other is AgentResponse &&
      other.id == id &&
      other.sessionId == sessionId &&
      other.said == said &&
      other.status == status &&
      other.error == error &&
      other.createdAt == createdAt &&
      other.finishedAt == finishedAt;

  @override
  int get hashCode => Object.hash(id, sessionId, said, status, error, createdAt, finishedAt);

  @override
  String toString() => 'AgentResponse($id, $status)';
}

/// What one step of a turn was, as the router names it.
///
/// A kind the router added after this SDK shipped is kept as it came, equal to none of the
/// names here, so a `switch` over it needs a `default`.
extension type const ResponseItemKind(String _) implements String {
  static const said = ResponseItemKind('said');
  static const thought = ResponseItemKind('thought');
  static const toolCall = ResponseItemKind('tool_call');
  static const toolResult = ResponseItemKind('tool_result');
  static const answer = ResponseItemKind('answer');
  static const blocked = ResponseItemKind('blocked');
  static const error = ResponseItemKind('error');
}

/// One thing that happened inside a turn, in the order it happened.
///
/// Deltas are not items: a hundred fragments of one sentence are the sentence.
final class ResponseItem {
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
  final ResponseItemKind kind;
  final String text;
  final String toolName;

  /// Whatever the kind carries that text cannot: a tool's arguments, a guardrail's reason.
  final Map<String, Object?> payload;
  final DateTime at;

  @override
  String toString() => 'ResponseItem($responseId#$ordinal, $kind)';
}

/// Somebody talking to an agent before signing up.
///
/// The [token] is a Stream user token with role guest: it is what the chat and video SDKs
/// connect with, and what a router verifying tokens takes as this guest.
final class Guest {
  const Guest({
    required this.id,
    required this.token,
    this.name = '',
    this.custom = const {},
    this.expiresAt,
  }) : assert(id != '', 'a guest needs an id'),
       assert(token != '', 'a guest needs a token');

  final String id;
  final String token;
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
  const GuestOptions({this.name, this.custom, this.fresh = false});

  final String? name;
  final Map<String, Object?>? custom;

  /// Mint a new guest even if one is remembered.
  ///
  /// For a "not me" button: the person holding the phone is somebody else, and the remembered
  /// guest would hand them the last one's conversations.
  final bool fresh;
}

/// An image handed to the model alongside a question.
final class AgentImage {
  const AgentImage(this.url, {this.detail});

  /// An absolute HTTP(S) URL or a base64 data URI.
  final String url;

  /// How closely the model looks.
  ///
  /// Null lets the model decide.
  final ImageDetail? detail;
}

/// How closely the model looks at an [AgentImage].
enum ImageDetail { auto, low, high }

/// What a session should be, for the cases the shorthands do not cover.
///
/// Everything is optional because everything has an answer already: a named config decides
/// what this does not say, and the router decides what the config does not. A field left
/// null is left out of the request, never sent as a copy of the server's default.
final class SessionOptions {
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
}

/// What a session remembers about the user [Backend.setUser] names.
///
/// It is always theirs: a device recalls nobody else's. With no user set, nothing is recalled
/// or kept.
final class SessionMemory {
  const SessionMemory({this.filter = const {}, this.appId});

  /// Your own labels, which narrow what is recalled. They cannot widen it past the user, and
  /// since a device may set them or leave them out, they keep none of the user's other memories
  /// out of reach: memories a user must not reach across groups, such as workspaces, need a user
  /// id per group, which your backend names.
  final Map<String, String> filter;

  /// Narrows what is recalled to one of your apps sharing a memory account. As with [filter], a
  /// device may leave it out, so it keeps nothing of the user's out of reach.
  final String? appId;
}

/// What to change about a conversation while continuing it as a new one.
///
/// Null means the fork keeps what the parent had.
final class ForkOptions {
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
  final String? title;
  final String? description;
  final String? projectId;
  final Map<String, Object?>? custom;
  final bool? incognito;

  /// Start the fork with none of the parent's history. Cannot be combined with [responseId],
  /// which is a point in that history.
  final bool withoutHistory;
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
  const ListPage(this.items, {this.hasMore = false, this.nextCursor});

  final List<T> items;

  /// Whether there is a page after this one.
  final bool hasMore;

  /// What to ask for the next page with, null on the last one.
  final String? nextCursor;
}

/// Which of this user's tasks to list. Null or empty leaves a filter out.
final class ScheduledTaskQuery {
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
}

/// Something an agent will do for the user later: a reminder, a check-in, a recurring report.
final class ScheduledTask {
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

  final String id;

  /// A short name the user will recognise.
  final String title;

  /// What the agent is told when the task comes due.
  final String instructions;
  final ScheduledTaskSchedule schedule;

  /// Where an occurrence goes, in order, the first that lands: `conversation`, `sms`,
  /// `whatsapp`, `imessage` or `phone`.
  final List<String> deliverTo;

  /// The part of the day an occurrence is held through, or null for no hold.
  final ScheduledTaskQuietHours? quietHours;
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
  final ScheduledTaskCreatedBy createdBy;

  /// The conversation the task follows up in. Empty until its first occurrence opens one.
  final String sessionId;
  final String configId;

  /// Anything the backend that made the task kept on it.
  final Map<String, Object?> custom;
  final DateTime createdAt;
  final DateTime updatedAt;

  @override
  bool operator ==(Object other) =>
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
    Object.hashAllUnordered(custom.keys),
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
  static const active = ScheduledTaskState('active');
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
  const ScheduledTaskNextAt(this.at);

  final String at;

  @override
  bool operator ==(Object other) => other is ScheduledTaskNextAt && other.at == at;

  @override
  int get hashCode => at.hashCode;
}

/// [ScheduledTaskNext.after].
final class ScheduledTaskNextAfter extends ScheduledTaskNext {
  const ScheduledTaskNextAfter(this.duration);

  final String duration;

  @override
  bool operator ==(Object other) => other is ScheduledTaskNextAfter && other.duration == duration;

  @override
  int get hashCode => duration.hashCode;
}

/// The part of the user's day an occurrence that comes due in is held through, as their clock
/// reads it. It may run past midnight: `22:00` to `07:00` holds the night.
final class ScheduledTaskQuietHours {
  const ScheduledTaskQuietHours({required this.start, required this.end});

  final String start;
  final String end;

  @override
  bool operator ==(Object other) =>
      other is ScheduledTaskQuietHours && other.start == start && other.end == end;

  @override
  int get hashCode => Object.hash(start, end);
}

/// One time a task came due, or was run by hand.
final class ScheduledTaskRun {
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

  final String id;
  final String taskId;

  /// When the occurrence was due.
  final DateTime scheduledFor;
  final ScheduledTaskRunTrigger trigger;
  final ScheduledTaskRunState state;

  /// Where the follow-up landed: `conversation`, `sms`, `whatsapp`, `imessage` or `phone`.
  /// Empty until it lands.
  final String deliveredTo;
  final String sessionId;
  final int attempts;
  final DateTime? startedAt;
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
  static const delivered = ScheduledTaskRunState('delivered');
  static const failed = ScheduledTaskRunState('failed');

  /// Too late to be worth delivering, or due while the task was paused.
  static const missed = ScheduledTaskRunState('missed');
}

/// Whether two values decoded from JSON hold the same thing, maps and lists compared by what
/// is in them.
bool _sameJson(Object? a, Object? b) => switch ((a, b)) {
  (final Map<Object?, Object?> a, final Map<Object?, Object?> b) =>
    a.length == b.length &&
        a.entries.every(
          (entry) => b.containsKey(entry.key) && _sameJson(entry.value, b[entry.key]),
        ),
  (final List<Object?> a, final List<Object?> b) =>
    a.length == b.length && a.indexed.every((item) => _sameJson(item.$2, b[item.$1])),
  _ => a == b,
};
