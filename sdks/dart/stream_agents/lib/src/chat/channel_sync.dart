// Sibling Flutter package bridging internal hooks in stream_agents_core.
// ignore_for_file: invalid_use_of_internal_member

import 'dart:async';

import 'package:meta/meta.dart';
import 'package:stream_agents_core/stream_agents_core.dart';
import 'package:stream_chat/stream_chat.dart' as stream;

import 'ai_message.dart';
import 'ai_request_options.dart';
import 'session_chat.dart';

/// Direct synchronizer between an [AgentSession] (plus its optional Stream Chat [stream.Channel])
/// and reactive [AIMessage] snapshots owned by `AISessionController`.
///
/// Replaces the old `AgentTransport` / `AIConversationTransport` / `AIConversationFeed` indirection
/// with a single lightweight watcher that folds [LiveReasoning], [LiveUI], pagination, activity,
/// and direct tool-approval decisions (`shownToolCall` -> `decideShown` / `decide`).
@internal
final class AIChannelSync {
  /// Creates an [AIChannelSync] bound to [session] and optional already-watched [_channel].
  AIChannelSync(
    this.session,
    this._channel, {
    required this.onMessages,
    required this.onActivity,
    this._ownsChannel = false,
    this._hasOlderMessages = false,
  }) {
    _follow();
    _publish();
    _tell();
  }

  /// Opens [session]'s Stream Chat channel (unless incognito) and begins syncing immediately.
  static Future<AIChannelSync> open(
    AgentSession session, {
    required void Function(List<AIMessage> messages, bool hasOlderMessages) onMessages,
    required void Function(AIAgentActivity? activity) onActivity,
  }) async {
    if (session.session.conversationId.isEmpty) {
      return AIChannelSync(session, null, onMessages: onMessages, onActivity: onActivity);
    }
    final channel = await session.chat();
    final owns = channel.state == null;
    try {
      final watched = await channel.watch(
        messagesPagination: const stream.PaginationParams(limit: _pageSize),
      );
      return AIChannelSync(
        session,
        channel,
        ownsChannel: owns,
        hasOlderMessages: (watched.messages?.length ?? 0) >= _pageSize,
        onMessages: onMessages,
        onActivity: onActivity,
      );
    } on Object {
      if (owns) channel.dispose();
      rethrow;
    }
  }

  static const _pageSize = 30;

  /// The session being synchronized.
  final AgentSession session;

  /// Callback invoked with updated messages (oldest first) and pagination availability.
  final void Function(List<AIMessage> messages, bool hasOlderMessages) onMessages;

  /// Callback invoked when the agent's live activity state changes.
  final void Function(AIAgentActivity? activity) onActivity;

  final stream.Channel? _channel;
  final bool _ownsChannel;

  final _reasoning = LiveReasoning();
  final _liveUI = LiveUI();
  final _kept = Expando<({AIMessage message, Map<String, Object?>? live, int reasoningRevision})>();
  var _keptTurns = <TurnMessage, AIMessage>{};

  final _subscriptions = <StreamSubscription<Object?>>[];
  var _hasOlderMessages = false;
  var _publishScheduled = false;
  var _disconnected = false;
  Completer<void>? _idle;

  AIAgentActivity? _activity;
  var _unanswered = false;

  /// Whether any reply in the channel or incognito turns is currently generating.
  bool get isGenerating {
    final channel = _channel;
    if (channel != null) {
      final messages = channel.state?.messages ?? const <stream.Message>[];
      for (var i = messages.length - 1; i >= 0; i--) {
        final message = messages[i];
        if (message.deletedAt != null) continue;
        if (_isAssistantReply(message) && message.extraData['generating'] == true) return true;
      }
      return false;
    }
    return session.turnMessages.any((turn) => turn.isGenerating);
  }

  /// Completes once no reply is currently generating, or immediately when disconnected.
  Future<void> whenIdle() {
    if (_disconnected || !isGenerating) return Future<void>.value();
    return (_idle ??= Completer<void>()).future;
  }

  /// Loads the next older page of channel messages.
  Future<void> loadOlderMessages() async {
    final channel = _channel;
    final first = channel?.state?.messages.firstOrNull;
    if (channel == null || first == null) return;
    final page = await channel.query(
      messagesPagination: stream.PaginationParams(lessThan: first.id, limit: _pageSize),
    );
    _hasOlderMessages = (page.messages?.length ?? 0) >= _pageSize;
    _publish();
  }

  /// Answers a tool call approval from either the agent's channel message ([SessionChat.shownToolCall])
  /// or [AgentSession.approvals].
  void decideTool(String toolCallId, {required bool allowed, String summary = ''}) {
    final shown = session.shownToolCall(_channel?.state?.messages ?? const [], toolCallId);
    if (shown != null) {
      session.decideShown(shown, allowed: allowed, summary: summary);
      return;
    }
    if (!session.approvals.value.any((request) => request.id == toolCallId)) {
      throw ConfigurationException(
        "no reply of the agent's shows tool call $toolCallId waiting for an answer",
      );
    }
    session.decide(toolCallId, allowed: allowed, summary: summary);
  }

  /// Stops watching the channel and session, disposing the channel if this sync opened it.
  void disconnect() {
    if (_disconnected) return;
    _disconnected = true;
    _publishScheduled = false;
    _keptTurns.clear();
    final idle = _idle;
    if (idle != null && !idle.isCompleted) {
      _idle = null;
      idle.complete();
    }
    if (_ownsChannel) _channel?.dispose();
    for (final subscription in _subscriptions) {
      unawaited(subscription.cancel());
    }
    _subscriptions.clear();
  }

  void _follow() {
    if (session.isWatched) {
      _subscriptions
        ..add(session.on(AgentEventKind.error, _onEvent))
        ..add(session.on(AgentEventKind.responding, _onEvent));
    }
    final channel = _channel;
    if (channel != null) {
      _subscriptions
        ..add(
          channel.state!.messagesStream.listen((_) {
            _checkIdle();
            _schedulePublish();
          }),
        )
        ..add(channel.client.on(stream.EventType.messageUpdated).listen(_onMessageUpdated));
    } else {
      _subscriptions
        ..add(session.approvals.stream.listen((_) => _schedulePublish()))
        ..add(
          session.isConnected.stream.listen((_) {
            _checkIdle();
            _schedulePublish();
          }),
        );
    }
    _subscriptions.add(session.conversation.stream.listen(_onConversationChanged));
  }

  void _checkIdle() {
    final idle = _idle;
    if (idle != null && !idle.isCompleted && (_disconnected || !isGenerating)) {
      _idle = null;
      idle.complete();
    }
  }

  void _schedulePublish() {
    if (_publishScheduled || _disconnected) return;
    _publishScheduled = true;
    scheduleMicrotask(() {
      if (!_publishScheduled || _disconnected) return;
      _publishScheduled = false;
      _publish();
    });
  }

  void _publish() {
    _publishScheduled = false;
    if (_disconnected) return;
    final channel = _channel;
    if (channel == null) {
      final nextKept = <TurnMessage, AIMessage>{};
      final messages = List<AIMessage>.unmodifiable([
        for (final turn in session.turnMessages)
          nextKept[turn] = _keptTurns[turn] ?? AIMessage.fromTurn(turn),
      ]);
      _keptTurns = nextKept;
      onMessages(messages, false);
      return;
    }
    final shown = [
      for (final message in channel.state?.messages ?? const <stream.Message>[])
        if (message.deletedAt == null) message,
    ];
    final live = _liveUI.overlay(shown);
    final messages = List<AIMessage>.unmodifiable([
      for (final message in shown) _toMessage(message, live[message.id]),
    ]);
    onMessages(messages, _hasOlderMessages);
  }

  AIMessage _toMessage(stream.Message message, Map<String, Object?>? live) {
    final revision = _reasoning.revisionOf(message.id);
    final shown = _kept[message];
    if (shown != null && identical(shown.live, live) && shown.reasoningRevision == revision) {
      return shown.message;
    }
    final fresh = AIMessage.fromMessage(
      message,
      _reasoning,
      live: live,
      reasoningRevision: revision,
    );
    _kept[message] = (message: fresh, live: live, reasoningRevision: revision);
    return fresh;
  }

  void _onMessageUpdated(stream.Event event) {
    final message = event.message;
    if (message == null || event.cid != _channel?.cid) return;
    _reasoning.read(message);
    _checkIdle();
    _schedulePublish();
  }

  void _onConversationChanged(Conversation conversation) {
    if (_channel == null) _checkIdle();
    if (_channel == null || _liveUI.observe(conversation)) _schedulePublish();
    _tell();
  }

  void _onEvent(AgentEvent event) {
    if (event.kind == AgentEventKind.error && const {'llm', 'sts'}.contains(event['context'])) {
      _unanswered = true;
    } else if (event.kind == AgentEventKind.responding) {
      _unanswered = false;
    } else {
      return;
    }
    _tell();
  }

  void _tell() {
    if (_disconnected) return;
    final activity = _unanswered
        ? const AIAgentActivity(state: AIAgentActivityState.error)
        : _activityOf(session.state);
    if (activity == _activity) return;
    _activity = activity;
    onActivity(activity);
  }

  static AIAgentActivity? _activityOf(ConversationState state) => switch (state) {
    Responding() => const AIAgentActivity(state: AIAgentActivityState.thinking),
    Working(:final skills) => AIAgentActivity(
      state: AIAgentActivityState.checkingExternalSources,
      text: skills.isEmpty
          ? null
          : 'Working on ${skills.map((skill) => skill.replaceAll('_', ' ')).join(' and ')}',
    ),
    _ => null,
  };
}

bool _isAssistantReply(stream.Message message) =>
    message.extraData['ai_generated'] == true ||
    switch (message.extraData['support_runtime']) {
      {'role': 'assistant'} => true,
      _ => false,
    };
