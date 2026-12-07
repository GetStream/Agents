import 'package:flutter/foundation.dart';
import 'package:flutter/widgets.dart';
import 'package:stream_agents/src/chat/chat.dart';
import 'package:stream_agents/src/state/state.dart';
import 'package:stream_agents_core/stream_agents_core.dart';

/// Immutable point-in-time snapshot of an [AISessionController].
@immutable
final class AISessionSnapshot {
  /// Creates an [AISessionSnapshot].
  const AISessionSnapshot({
    required this.status,
    required this.messages,
    required this.isOpening,
    required this.isConnected,
    required this.isReconnecting,
    required this.canSend,
    required this.activeSessionId,
    required this.error,
    required this.pendingApprovals,
    this.pendingMessage,
    this.activity,
    this.hasOlderMessages = false,
    this.isLoadingOlderMessages = false,
    this.isOffline = false,
    this.activeToolCalls = const [],
    this.toolCallStartTimes = const {},
  });

  /// Captures the current state of [controller].
  factory AISessionSnapshot.fromController(AISessionController controller) => AISessionSnapshot(
    status: controller.status.value,
    messages: List<AIMessage>.unmodifiable(controller.messages.value),
    pendingMessage: controller.pendingMessage.value,
    activity: controller.activity.value,
    hasOlderMessages: controller.hasOlderMessages.value,
    isLoadingOlderMessages: controller.isLoadingOlderMessages.value,
    isOpening: controller.isOpening.value,
    isConnected: controller.isConnected.value,
    isReconnecting: controller.isReconnecting.value,
    canSend: controller.canSend,
    activeSessionId: controller.activeSessionId.value,
    error: controller.error.value,
    pendingApprovals: List<ToolApprovalRequest>.unmodifiable(controller.pendingApprovals.value),
    isOffline: controller.isOffline.value,
    activeToolCalls: List<AIToolCallUIState>.unmodifiable(controller.activeToolCalls.value),
    toolCallStartTimes: Map<String, DateTime>.unmodifiable(controller.toolCallStartTimes.value),
  );

  /// High-level conversation status (`ready`, `submitted`, `streaming`, `error`).
  final AIConversationStatus status;

  /// Current conversation messages, oldest first.
  final List<AIMessage> messages;

  /// Optimistic user message waiting for the server/channel echo, or `null`.
  final AIPendingMessage? pendingMessage;

  /// Live activity reported by the agent while answering a turn, or `null`.
  final AIAgentActivity? activity;

  /// Whether older messages can be fetched via `loadOlderMessages`.
  final bool hasOlderMessages;

  /// Whether older messages are currently being loaded.
  final bool isLoadingOlderMessages;

  /// Whether the session or its channel history is currently opening.
  final bool isOpening;

  /// Whether the underlying session socket is connected.
  final bool isConnected;

  /// Whether the session socket dropped and is reconnecting.
  final bool isReconnecting;

  /// Whether the user can currently send a message.
  final bool canSend;

  /// Active session identifier, or `null` for an unused lazy session.
  final String? activeSessionId;

  /// Current unified session error, or `null` when healthy.
  final AgentsException? error;

  /// Tool approval requests currently waiting for a decision on this session.
  final List<ToolApprovalRequest> pendingApprovals;

  /// Whether the session currently reports an offline or unreachable network state.
  final bool isOffline;

  /// Live UI states for tool calls in the latest agent turn.
  final List<AIToolCallUIState> activeToolCalls;

  /// First-seen start timestamps for tool calls observed in this session, keyed by tool call id.
  final Map<String, DateTime> toolCallStartTimes;

  /// Whether the conversation currently contains at least one message.
  bool get hasMessages => messages.isNotEmpty;

  @override
  bool operator ==(Object other) =>
      identical(this, other) ||
      other is AISessionSnapshot &&
          other.status == status &&
          listEquals(other.messages, messages) &&
          other.pendingMessage == pendingMessage &&
          other.activity == activity &&
          other.hasOlderMessages == hasOlderMessages &&
          other.isLoadingOlderMessages == isLoadingOlderMessages &&
          other.isOpening == isOpening &&
          other.isConnected == isConnected &&
          other.isReconnecting == isReconnecting &&
          other.canSend == canSend &&
          other.activeSessionId == activeSessionId &&
          other.error == error &&
          listEquals(other.pendingApprovals, pendingApprovals) &&
          other.isOffline == isOffline &&
          listEquals(other.activeToolCalls, activeToolCalls) &&
          mapEquals(other.toolCallStartTimes, toolCallStartTimes);

  @override
  int get hashCode => Object.hash(
    status,
    Object.hashAll(messages),
    pendingMessage,
    activity,
    hasOlderMessages,
    isLoadingOlderMessages,
    isOpening,
    isConnected,
    isReconnecting,
    canSend,
    activeSessionId,
    error,
    Object.hashAll(pendingApprovals),
    isOffline,
    Object.hashAll(activeToolCalls),
    Object.hashAllUnordered(
      toolCallStartTimes.entries.map((entry) => Object.hash(entry.key, entry.value)),
    ),
  );
}

/// Headless builder widget that observes an [AISessionController].
///
/// Rebuilds whenever [controller] notifies listeners, supplying an immutable [AISessionSnapshot]
/// to [builder]. Automatically re-subscribes if [controller] is replaced and detaches on disposal.
class AISessionBuilder extends StatefulWidget {
  /// Creates an [AISessionBuilder].
  const AISessionBuilder({super.key, required this.controller, required this.builder, this.child});

  /// The session controller to observe.
  final AISessionController controller;

  /// Called with the latest [AISessionSnapshot] and optional static [child].
  final Widget Function(BuildContext context, AISessionSnapshot snapshot, Widget? child) builder;

  /// Optional static subtree passed through to [builder] unchanged across rebuilds.
  final Widget? child;

  @override
  State<AISessionBuilder> createState() => _AISessionBuilderState();
}

class _AISessionBuilderState extends State<AISessionBuilder> {
  @override
  void initState() {
    super.initState();
    widget.controller.addListener(_handleChanged);
  }

  @override
  void didUpdateWidget(AISessionBuilder oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (!identical(oldWidget.controller, widget.controller)) {
      oldWidget.controller.removeListener(_handleChanged);
      widget.controller.addListener(_handleChanged);
    }
  }

  @override
  void dispose() {
    widget.controller.removeListener(_handleChanged);
    super.dispose();
  }

  void _handleChanged() {
    if (mounted) setState(() {});
  }

  @override
  Widget build(BuildContext context) =>
      widget.builder(context, AISessionSnapshot.fromController(widget.controller), widget.child);
}
