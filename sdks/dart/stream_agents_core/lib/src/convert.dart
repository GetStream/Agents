// Between the generated wire types and the hand-written public ones. Not exported.

import 'dart:math';

import 'audio_notes.dart';
import 'errors.dart';
import 'generated/api.dart' as api;
import 'models.dart';
import 'tools.dart';
import 'wire.dart' show parseRouterDate;

/// Converts a wire [api.Session] to the public [Session] model.
Session sessionOf(api.Session wire) => Session(
  id: wire.id,
  callId: wire.callId,
  callType: wire.callType,
  userId: wire.userId,
  agentId: wire.agentId,
  isText: wire.text ?? false,
  state: SessionState(wire.state),
  mode: SessionMode(wire.mode ?? ''),
  modality: SessionModality(wire.modality),
  agent: wire.agent ?? '',
  configId: wire.configId ?? '',
  conversationId: wire.conversationId ?? '',
  instructions: wire.instructions ?? '',
  llm: wire.llm ?? '',
  stt: wire.stt ?? '',
  tts: wire.tts ?? '',
  sts: wire.sts ?? '',
  voice: wire.voice ?? '',
  title: wire.title ?? '',
  description: wire.description ?? '',
  projectId: wire.projectId ?? '',
  team: wire.team ?? '',
  custom: wire.custom ?? const {},
  isIncognito: wire.incognito ?? false,
  forkedFrom: wire.forkedFrom ?? '',
  createdAt: wire.createdAt,
  closedAt: wire.closedAt,
  lastResponseAt: wire.lastResponseAt,
  pinnedAt: wire.pinnedAt,
);

/// Converts a wire [api.AgentResponse] to the public [AgentResponse] model.
AgentResponse responseOf(api.AgentResponse wire) => AgentResponse(
  id: wire.id,
  sessionId: wire.sessionId,
  said: wire.said ?? '',
  status: AgentResponseStatus(wire.status),
  error: wire.error ?? '',
  errorCode: wire.errorCode ?? '',
  createdAt: wire.createdAt,
  finishedAt: wire.finishedAt,
  branch: switch (wire.branch) {
    null => null,
    final branch => ResponseBranch(
      of: ResponseBranchOf(branch.of),
      index: branch.index,
      count: branch.count,
    ),
  },
  rewoundTo: switch (wire.rewoundTo) {
    null => null,
    final rewound => RewoundTo(messageId: rewound.messageId, inclusive: rewound.inclusive),
  },
);

/// Converts a wire [api.ResponseSibling] to the public [ResponseSibling] model.
ResponseSibling siblingOf(api.ResponseSibling wire) => ResponseSibling(
  id: wire.id,
  index: wire.index,
  active: wire.active,
  said: wire.said ?? '',
  createdAt: wire.createdAt,
);

/// Converts a wire [api.BranchMessage] to the public [BranchMessage] model.
BranchMessage branchMessageOf(api.BranchMessage wire) => BranchMessage(
  id: wire.id,
  userId: wire.userId,
  role: wire.role,
  text: wire.text,
  attachments: [for (final item in wire.attachments) Map.unmodifiable(item)],
  custom: Map.unmodifiable(wire.custom),
  createdAt: wire.createdAt,
);

/// Converts a wire [api.BranchMessagePage] to the public [BranchMessagePage] model.
BranchMessagePage branchMessagePageOf(api.BranchMessagePage wire) => BranchMessagePage(
  items: [for (final item in wire.items) branchMessageOf(item)],
  active: wire.active,
  hasMore: wire.hasMore,
  nextCursor: wire.nextCursor == null || wire.nextCursor!.isEmpty ? null : wire.nextCursor,
);

/// Converts a wire [api.ActivatedBranch] to the public [ActivatedBranch] model.
ActivatedBranch activatedBranchOf(api.ActivatedBranch wire) => ActivatedBranch(
  leafResponseId: wire.leafResponseId,
  resent: wire.resent,
  alreadyActive: wire.alreadyActive,
  rewoundTo: switch (wire.rewoundTo) {
    null => null,
    final rewound => RewoundTo(messageId: rewound.messageId, inclusive: rewound.inclusive),
  },
);

/// Converts a wire [api.AgentResponseItem] to the public [ResponseItem] model.
ResponseItem itemOf(api.AgentResponseItem wire) => ResponseItem(
  responseId: wire.responseId,
  ordinal: wire.ordinal,
  kind: ResponseItemKind(wire.kind),
  text: wire.text ?? '',
  toolName: wire.toolName ?? '',
  payload: wire.payload ?? const {},
  at: wire.at,
);

/// Converts a wire [api.GuestUser] to the public [Guest] model.
Guest guestOf(api.GuestUser wire) => Guest(
  id: wire.id,
  token: wire.token,
  name: wire.name ?? '',
  custom: Map.unmodifiable(wire.custom ?? const {}),
  expiresAt: wire.expiresAt,
);

/// The request for a session. [agent] is the name to open it against when the options name
/// no config of their own.
api.CreateSessionRequest createRequestOf(
  SessionOptions options, {
  required bool startVoice,
  String? agent,
  bool? watch,
  String? timezone,
}) => api.CreateSessionRequest(
  id: _set(options.id),
  startVoice: startVoice ? true : null,
  agent: _set(options.agent) ?? (_set(options.configId) == null ? _set(agent) : null),
  configId: _set(options.configId),
  title: options.title,
  description: options.description,
  projectId: options.projectId,
  custom: options.custom,
  incognito: options.incognito,
  // Unwatched, nothing here answers a call, so no tool is declared.
  tools: !(watch ?? options.watch) || options.tools.isEmpty
      ? null
      : [for (final tool in options.tools) sessionToolOf(tool)],
  // The router keeps it as a 32-bit integer, so a longer time is the longest one holds, as
  // Kotlin and Swift send.
  toolTimeoutMs: _millis(options.toolTimeout)?.clamp(-0x80000000, 0x7FFFFFFF),
  returnUrl: _set(options.returnUrl),
  // The router keeps a device's memories under the user in its token, so a device sends no user id.
  memory: switch (options.memory) {
    null => null,
    final memory => api.SessionMemory(
      appId: _set(memory.appId),
      enabled: true,
      filter: memory.filter.isEmpty ? null : memory.filter,
    ),
  },
  timezone: _set(timezone ?? options.timezone),
  ui: options.ui,
);

/// Builds a wire [api.ForkSessionRequest] from [options].
api.ForkSessionRequest forkRequestOf(ForkOptions options) => api.ForkSessionRequest(
  responseId: _set(options.responseId),
  agent: _set(options.agent),
  configId: _set(options.configId),
  title: options.title,
  description: options.description,
  projectId: options.projectId,
  custom: options.custom,
  incognito: options.incognito,
  // Only ever false: true is the default, and sending the default is how a caller loses what
  // the parent was opened with.
  messages: options.withoutHistory ? false : null,
);

/// A tool as the router is told of it, when a session opens or while it runs.
api.SessionTool sessionToolOf(AgentTool tool) => api.SessionTool(
  name: tool.name,
  description: tool.description,
  parameters: tool.parameters,
  displayTitle: _set(tool.displayTitle),
  executor: tool.executor?.name,
  approval: switch (tool.approval) {
    null => null,
    final approval => api.SessionToolApproval(
      title: approval.title,
      message: approval.message,
      reasonArgument: approval.reasonArgument,
      allowTitle: approval.allowTitle,
      declineTitle: approval.declineTitle,
    ),
  },
  timeoutMs: _millis(tool.timeout),
);

/// Converts [images] into wire [api.ImageSource] entries, or null when empty.
List<api.ImageSource>? imagesOf(List<AgentImage> images) => images.isEmpty
    ? null
    : [for (final image in images) api.ImageSource(url: image.url, detail: image.detail?.name)];

/// Converts [audio] into a wire [api.AudioSource], or null when absent.
api.AudioSource? audioOf(AgentAudio? audio) =>
    audio == null ? null : api.AudioSource(url: audio.url);

/// A name the caller left empty, which means the same as leaving it out.
String? _set(String? value) => value == null || value.isEmpty ? null : value;

/// [duration] as the router's whole milliseconds. Any time above zero is at least 1, since 0 is
/// the router's default.
int? _millis(Duration? duration) => switch (duration) {
  null => null,
  final duration when duration > Duration.zero => max(1, duration.inMilliseconds),
  final duration => duration.inMilliseconds,
};

/// Converts a wire [api.ScheduledTask] to the public [ScheduledTask] model.
ScheduledTask scheduledTaskOf(api.ScheduledTask wire) => ScheduledTask(
  id: wire.id,
  title: wire.title,
  instructions: wire.instructions,
  schedule: ScheduledTaskSchedule(
    at: wire.schedule.at,
    after: wire.schedule.inValue,
    repeat: wire.schedule.repeat,
    timezone: wire.schedule.timezone,
    until: wire.schedule.until,
    description: wire.schedule.description ?? '',
  ),
  deliverTo: wire.deliverTo,
  quietHours: switch (wire.quietHours) {
    null => null,
    final hours => ScheduledTaskQuietHours(start: hours.start, end: hours.end),
  },
  state: ScheduledTaskState(wire.state),
  nextRunAt: _dateOrNull(wire.nextRunAt, 'ScheduledTask.next_run_at'),
  upcoming: [for (final at in wire.upcoming) _date(at, 'ScheduledTask.upcoming')],
  lastRunAt: _dateOrNull(wire.lastRunAt, 'ScheduledTask.last_run_at'),
  consecutiveFailures: wire.consecutiveFailures,
  createdBy: ScheduledTaskCreatedBy(wire.createdBy),
  sessionId: wire.sessionId,
  configId: wire.configId,
  custom: wire.custom ?? const {},
  createdAt: wire.createdAt,
  updatedAt: wire.updatedAt,
);

/// Converts a wire [api.ScheduledTaskRun] to the public [ScheduledTaskRun] model.
ScheduledTaskRun scheduledTaskRunOf(api.ScheduledTaskRun wire) => ScheduledTaskRun(
  id: wire.id,
  taskId: wire.taskId,
  scheduledFor: _date(wire.scheduledFor, 'ScheduledTaskRun.scheduled_for'),
  trigger: ScheduledTaskRunTrigger(wire.trigger),
  state: ScheduledTaskRunState(wire.state),
  deliveredTo: wire.deliveredTo,
  sessionId: wire.sessionId,
  attempts: wire.attempts,
  startedAt: wire.startedAt,
  finishedAt: wire.finishedAt,
  error: wire.error ?? '',
);

/// A change to a task as the router takes one. Its instructions are a backend's to change.
api.UpdateScheduledTaskRequest updateTaskRequestOf({
  String? title,
  ScheduledTaskSchedule? schedule,
  ScheduledTaskNext? next,
  List<String>? deliverTo,
  ScheduledTaskQuietHours? quietHours,
}) => api.UpdateScheduledTaskRequest(
  title: title,
  schedule: switch (schedule) {
    null => null,
    final schedule => api.ScheduledTaskSchedule(
      at: schedule.at,
      inValue: schedule.after,
      repeat: schedule.repeat,
      timezone: schedule.timezone,
      until: schedule.until,
    ),
  },
  next: switch (next) {
    null => null,
    ScheduledTaskNextAt(:final at) => api.ScheduledTaskNext(at: at),
    ScheduledTaskNextAfter(:final duration) => api.ScheduledTaskNext(inValue: duration),
  },
  deliverTo: deliverTo,
  quietHours: switch (quietHours) {
    null => null,
    final hours => api.ScheduledTaskQuietHours(start: hours.start, end: hours.end),
  },
);

/// A timestamp the router wrote as a plain string, refused by name when it is not one.
DateTime _date(String value, String at) =>
    parseRouterDate(value) ?? (throw UnreadableException('$at is not a timestamp'));

/// The same, where empty or absent means there is none.
DateTime? _dateOrNull(String? value, String at) =>
    value == null || value.isEmpty ? null : _date(value, at);
