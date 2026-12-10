import 'package:flutter/foundation.dart';
import 'package:flutter/widgets.dart';
import 'package:stream_agents_ui/src/chat/chat.dart';
import 'package:stream_agents_ui/src/state/state.dart';
import 'package:stream_agents_core/stream_agents_core.dart';

/// Immutable point-in-time snapshot of an [AgentSessionController].
@immutable
final class AgentSessionSnapshot {
  /// Creates an [AgentSessionSnapshot].
  const AgentSessionSnapshot({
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
  factory AgentSessionSnapshot.fromController(AgentSessionController controller) =>
      AgentSessionSnapshot(
        status: controller.status.value,
        messages: controller.messages.value,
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
        pendingApprovals: controller.pendingApprovals.value,
        isOffline: controller.isOffline.value,
        activeToolCalls: controller.activeToolCalls.value,
        toolCallStartTimes: controller.toolCallStartTimes.value,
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

  /// The tool calls of the answer the agent is working on ([AgentSessionController.activeToolCalls]).
  final List<AIToolCallPart> activeToolCalls;

  /// When those calls began ([AgentSessionController.toolCallStartTimes]).
  final Map<String, DateTime> toolCallStartTimes;

  /// Whether the conversation currently contains at least one message.
  bool get hasMessages => messages.isNotEmpty;

  @override
  bool operator ==(Object other) =>
      identical(this, other) ||
      other is AgentSessionSnapshot &&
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

/// Headless builder widget that observes an [AgentSessionController].
///
/// Rebuilds whenever [controller] notifies listeners, supplying an immutable [AgentSessionSnapshot]
/// to [builder]. Automatically re-subscribes if [controller] is replaced and detaches on disposal.
class AgentSessionBuilder extends StatefulWidget {
  /// Creates an [AgentSessionBuilder].
  const AgentSessionBuilder({
    super.key,
    required this.controller,
    required this.builder,
    this.child,
  });

  /// The session controller to observe.
  final AgentSessionController controller;

  /// Called with the latest [AgentSessionSnapshot] and optional static [child].
  final Widget Function(BuildContext context, AgentSessionSnapshot snapshot, Widget? child) builder;

  /// Optional static subtree passed through to [builder] unchanged across rebuilds.
  final Widget? child;

  @override
  State<AgentSessionBuilder> createState() => _AISessionBuilderState();
}

class _AISessionBuilderState extends State<AgentSessionBuilder> {
  @override
  void initState() {
    super.initState();
    widget.controller.addListener(_handleChanged);
  }

  @override
  void didUpdateWidget(AgentSessionBuilder oldWidget) {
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
      widget.builder(context, AgentSessionSnapshot.fromController(widget.controller), widget.child);
}
