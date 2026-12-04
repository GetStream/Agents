import 'agent_event.dart';
import 'agent_session.dart';
import 'conversation.dart';

/// A message of an incognito session, in the shape a kept one has in Stream Chat.
///
/// Stream's AI components show both alike. The agent's turns between two of the person's are
/// one reply, as the router writes a reply whose tools it waited on.
final class TurnMessage {
  TurnMessage._({
    required this.id,
    required this.isAgentReply,
    required this.text,
    required this.at,
    this.isGenerating = false,
    this.steps = const [],
    this.reasoning = const {},
    this.customData = const {},
  });

  /// Its first turn's id.
  final String id;

  /// Whether the agent wrote it, rather than the person.
  final bool isAgentReply;

  /// What it says: the person's question, or the reply's text, its turns' text joined by a
  /// blank line.
  final String text;

  /// When its first turn began.
  final DateTime at;

  /// Whether the agent is still writing it.
  final bool isGenerating;

  /// The reply's `ai_reasoning` and `ai_tool_call` steps, in order.
  ///
  /// Each is the record `AIMessagePart.parseAll` reads. Rounds are numbered from `r1` across the
  /// reply.
  final List<({String type, Map<String, Object?> payload})> steps;

  /// The whole of each round of thinking, by its step's id.
  final Map<String, String> reasoning;

  /// The reply's UI under `ai_ui`, as a kept one holds it, or nothing.
  final Map<String, Object?> customData;

  /// The messages of [conversation], oldest first.
  ///
  /// A call in [approvals] asks [userId] on its step: the person, whom `AIToolApprover` matches,
  /// not `Session.userId`, the agent's name on the call. Only the latest reply is generating,
  /// and only while [isConnected].
  static List<TurnMessage> messages(
    Conversation conversation, {
    List<ToolApprovalRequest> approvals = const [],
    required String userId,
    required bool isConnected,
  }) {
    final groups = <List<Turn>>[];
    for (final turn in conversation.turns) {
      if (turn.speaker.isAgent && (groups.lastOrNull?.first.speaker.isAgent ?? false)) {
        groups.last.add(turn);
      } else {
        groups.add([turn]);
      }
    }
    return [
      for (final (index, turns) in groups.indexed)
        _of(
          turns,
          isGenerating: index == groups.length - 1 && isConnected && !turns.last.isDone,
          approvals: approvals,
          userId: userId,
        ),
    ];
  }

  static TurnMessage _of(
    List<Turn> turns, {
    required bool isGenerating,
    required List<ToolApprovalRequest> approvals,
    required String userId,
  }) {
    final first = turns.first;
    if (!first.speaker.isAgent) {
      return TurnMessage._(id: first.id, isAgentReply: false, text: first.text, at: first.at);
    }
    final steps = <({String type, Map<String, Object?> payload})>[];
    final reasoning = <String, String>{};
    for (final step in turns.expand((turn) => turn.steps)) {
      switch (step) {
        case ReasoningStep():
          final id = 'r${reasoning.length + 1}';
          reasoning[id] = step.text;
          steps.add((
            type: 'ai_reasoning',
            payload: {
              'id': id,
              'status': step.isStreaming ? 'streaming' : 'completed',
              'duration_ms': ?step.duration?.inMilliseconds,
            },
          ));
        case ToolCallStep(:final call):
          // As the router keeps a call's step in Chat: the title its tool was declared with,
          // where it is, how it is going while it runs, how long it took once it ended, and what
          // a declined one shows.
          final finished = call.status.isFinished;
          final waiting = finished
              ? null
              : approvals.where((request) => request.id == call.id).firstOrNull;
          steps.add((
            type: 'ai_tool_call',
            payload: {
              'id': call.id,
              'name': call.tool,
              'status': waiting != null ? 'awaiting_approval' : _status(call.status),
              if (call.displayTitle.isNotEmpty) 'display_title': call.displayTitle,
              if (!finished && call.progress.isNotEmpty)
                'summary': call.progress
              else if (call.status == ToolCallStatus.cancelled &&
                  call.rejectedAt != null &&
                  call.error.isNotEmpty)
                'summary': call.error,
              if (finished) 'duration_ms': call.duration.inMilliseconds,
              if (waiting != null) ...{'target_user_id': userId, 'approval': _approval(waiting)},
            },
          ));
      }
    }
    final ui = turns.lastWhere((turn) => turn.ui != null, orElse: () => first).ui;
    return TurnMessage._(
      id: first.id,
      isAgentReply: true,
      text: turns.map((turn) => turn.text).where((text) => text.isNotEmpty).join('\n\n'),
      at: first.at,
      isGenerating: isGenerating,
      steps: steps,
      reasoning: reasoning,
      customData: {if (ui != null) 'ai_ui': ui.customData},
    );
  }

  /// A call's status as its step in Stream Chat names it. One the router adds later is passed
  /// on as it came, which Stream's views read as still in progress.
  static String _status(ToolCallStatus status) => switch (status) {
    ToolCallStatus.inProgress || ToolCallStatus.waiting => 'running',
    ToolCallStatus.success => 'completed',
    ToolCallStatus.failed => 'failed',
    ToolCallStatus.cancelled => 'cancelled',
    _ => status,
  };

  static Map<String, Object?> _approval(ToolApprovalRequest waiting) => {
    'title': waiting.approval.title,
    if (waiting.approval.message case final message? when message.isNotEmpty) 'message': message,
    if (waiting.reason.isNotEmpty) 'reason': waiting.reason,
    if (waiting.approval.allowTitle case final title? when title.isNotEmpty) 'allow_title': title,
    if (waiting.approval.declineTitle case final title? when title.isNotEmpty)
      'decline_title': title,
  };

  /// Equal when it shows the same, its maps compared by value.
  @override
  bool operator ==(Object other) =>
      other is TurnMessage &&
      other.id == id &&
      other.isAgentReply == isAgentReply &&
      other.text == text &&
      other.at == at &&
      other.isGenerating == isGenerating &&
      _sameValue(other.reasoning, reasoning) &&
      _sameValue(other.customData, customData) &&
      other.steps.length == steps.length &&
      [
        for (var i = 0; i < steps.length; i++)
          other.steps[i].type == steps[i].type &&
              _sameValue(other.steps[i].payload, steps[i].payload),
      ].every((same) => same);

  @override
  int get hashCode => Object.hash(id, isAgentReply, text, at, isGenerating, steps.length);

  @override
  String toString() => 'TurnMessage($id, ${isAgentReply ? 'agent' : 'person'}: $text)';
}

/// An incognito session's conversation as messages.
extension TurnMessages on AgentSession {
  /// The conversation as messages, for a session with no channel.
  ///
  /// Read it again when [AgentSession.conversation], [AgentSession.approvals] or
  /// [AgentSession.isConnected] changes.
  List<TurnMessage> get turnMessages => TurnMessage.messages(
    conversation.value,
    approvals: approvals.value,
    userId: backend.user?.id ?? '',
    isConnected: isConnected.value,
  );
}

bool _sameValue(Object? a, Object? b) => switch ((a, b)) {
  (final Map<Object?, Object?> a, final Map<Object?, Object?> b) =>
    a.length == b.length &&
        a.entries.every(
          (entry) => b.containsKey(entry.key) && _sameValue(entry.value, b[entry.key]),
        ),
  (final List<Object?> a, final List<Object?> b) =>
    a.length == b.length &&
        [for (var i = 0; i < a.length; i++) _sameValue(a[i], b[i])].every((same) => same),
  _ => a == b,
};
