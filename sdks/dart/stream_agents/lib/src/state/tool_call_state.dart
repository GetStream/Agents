import 'package:meta/meta.dart';

/// Lifecycle status of a tool call displayed in the agent conversation UI.
enum AgentToolCallUIStatus {
  /// The tool call is actively executing.
  running,

  /// The tool call is paused waiting for the user to approve or decline it.
  awaitingApproval,

  /// The tool call is paused waiting for the user to authorize a connector or scope.
  awaitingAuthorization,

  /// The tool call finished successfully.
  completed,

  /// The tool call ended with an error.
  failed,

  /// The tool call was cancelled or declined before finishing.
  cancelled,
}

/// Immutable UI snapshot of a single agent tool call, including its display title, lifecycle
/// status, optional progress or error detail, start timestamp, and duration.
@immutable
final class AgentToolCallUIState {
  /// Creates a tool call UI state snapshot.
  ///
  /// When [title] is omitted or blank, defaults to [humanizeToolName] of [name].
  AgentToolCallUIState({
    required this.id,
    required this.name,
    String? title,
    this.status = AgentToolCallUIStatus.running,
    this.detail,
    this.startedAt,
    this.duration,
  }) : title = (title != null && title.trim().isNotEmpty) ? title : humanizeToolName(name);

  /// Unique identifier of this tool call.
  final String id;

  /// Raw tool name as declared by the agent or client tool.
  final String name;

  /// Human-readable display title shown in the UI.
  final String title;

  /// Current lifecycle status of the tool call.
  final AgentToolCallUIStatus status;

  /// Optional progress text while running, or error/cancellation reason once finished.
  final String? detail;

  /// Timestamp when the tool call was first observed starting, if known.
  final DateTime? startedAt;

  /// Reported elapsed or final duration of the tool call, if known.
  final Duration? duration;

  /// Whether this tool call is still active (running, awaiting approval, or awaiting
  /// authorization).
  bool get isRunning =>
      status == AgentToolCallUIStatus.running ||
      status == AgentToolCallUIStatus.awaitingApproval ||
      status == AgentToolCallUIStatus.awaitingAuthorization;

  /// Computes the elapsed duration at [now].
  ///
  /// Once finished, returns [duration] when available (clamped to at least [Duration.zero]).
  /// Otherwise returns `now.difference(startedAt)` clamped to at least `duration ?? Duration.zero`.
  Duration elapsedAt(DateTime now) {
    final recorded = duration;
    final floor = recorded != null && !recorded.isNegative ? recorded : Duration.zero;
    if (!isRunning && recorded != null) {
      return floor;
    }
    final started = startedAt;
    if (started == null) {
      return floor;
    }
    final live = now.difference(started);
    return live > floor ? live : floor;
  }

  /// Returns a copy of this state with the provided fields replaced.
  AgentToolCallUIState copyWith({
    String? id,
    String? name,
    String? title,
    AgentToolCallUIStatus? status,
    String? detail,
    DateTime? startedAt,
    Duration? duration,
  }) => AgentToolCallUIState(
    id: id ?? this.id,
    name: name ?? this.name,
    title: title ?? this.title,
    status: status ?? this.status,
    detail: detail ?? this.detail,
    startedAt: startedAt ?? this.startedAt,
    duration: duration ?? this.duration,
  );

  @override
  bool operator ==(Object other) =>
      identical(this, other) ||
      other is AgentToolCallUIState &&
          other.id == id &&
          other.name == name &&
          other.title == title &&
          other.status == status &&
          other.detail == detail &&
          other.startedAt == startedAt &&
          other.duration == duration;

  @override
  int get hashCode => Object.hash(id, name, title, status, detail, startedAt, duration);

  @override
  String toString() =>
      'AgentToolCallUIState(id: $id, name: $name, title: $title, status: $status, '
      'detail: $detail, startedAt: $startedAt, duration: $duration)';
}

final _camelBoundary = RegExp(r'([a-z0-9])([A-Z])');
final _acronymBoundary = RegExp(r'([A-Z]+)([A-Z][a-z])');
final _separators = RegExp(r'[_\-./\s]+');

/// Converts a raw tool [name] in `snake_case`, `kebab-case`, or `camelCase` into a readable
/// sentence-cased title.
///
/// Examples:
/// * `'get_weather'` -> `'Get weather'`
/// * `'searchPortfolio'` -> `'Search portfolio'`
/// * `'fetch-user-profile'` -> `'Fetch user profile'`
String humanizeToolName(String name) {
  final spaced = name
      .replaceAllMapped(_acronymBoundary, (match) => '${match[1]} ${match[2]}')
      .replaceAllMapped(_camelBoundary, (match) => '${match[1]} ${match[2]}')
      .replaceAll(_separators, ' ')
      .trim();
  if (spaced.isEmpty) return '';
  final lowered = spaced.toLowerCase();
  return '${lowered[0].toUpperCase()}${lowered.substring(1)}';
}

/// Formats a tool call [duration] for compact UI display.
///
/// * While [isRunning] is `true`, renders smooth tenths of a second under a minute (e.g. `'0.4s'`,
///   `'2.7s'`) and minutes + zero-padded seconds at or above one minute (e.g. `'1m 04s'`).
/// * Once finished ([isRunning] is `false`), renders milliseconds for `< 100ms` (e.g. `'42ms'`),
///   tenths of a second under a minute (e.g. `'0.8s'`, `'2.5s'`), and minutes + zero-padded
///   seconds at or above one minute (e.g. `'1m 04s'`).
String formatToolCallDuration(Duration duration, {bool isRunning = false}) {
  final totalMs = duration.isNegative ? 0 : duration.inMilliseconds;
  if (totalMs >= 60000) {
    final minutes = totalMs ~/ 60000;
    final seconds = (totalMs % 60000) ~/ 1000;
    return '${minutes}m ${seconds.toString().padLeft(2, '0')}s';
  }
  if (!isRunning && totalMs < 100) {
    return '${totalMs}ms';
  }
  final tenths = isRunning ? totalMs ~/ 100 : (totalMs / 100).round();
  if (tenths >= 600) {
    final minutes = tenths ~/ 600;
    final seconds = (tenths % 600) ~/ 10;
    return '${minutes}m ${seconds.toString().padLeft(2, '0')}s';
  }
  return '${tenths ~/ 10}.${tenths % 10}s';
}
