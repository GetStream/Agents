import 'package:flutter/foundation.dart';
import 'package:flutter/widgets.dart';
import 'package:stream_agents/src/chat/chat.dart';
import 'package:stream_agents_core/stream_agents_core.dart';
import 'package:stream_agents/src/rtc/rtc.dart';
import 'package:stream_agents/src/state/state.dart';
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';
import 'package:stream_video_flutter/stream_video_flutter.dart' as video;

/// Immutable point-in-time snapshot of an [AISessionController] and its [AIConversation].
@immutable
final class AISessionSnapshot {
  /// Creates an [AISessionSnapshot].
  const AISessionSnapshot({
    required this.conversation,
    required this.status,
    required this.messages,
    required this.isOpening,
    required this.isConnected,
    required this.isReconnecting,
    required this.canSend,
    required this.activeSessionId,
    required this.error,
    required this.pendingApprovals,
    this.isOffline = false,
    this.activeToolCalls = const [],
    this.toolCallStartTimes = const {},
  });

  /// Captures the current state of [controller] and its [AISessionController.conversation].
  factory AISessionSnapshot.fromController(AISessionController controller) {
    final conversation = controller.conversation;
    return AISessionSnapshot(
      conversation: conversation,
      status: conversation.status,
      messages: List<AgentMessage>.unmodifiable(conversation.messages),
      isOpening: controller.isOpening.value,
      isConnected: controller.isConnected.value,
      isReconnecting: controller.isReconnecting.value,
      canSend: controller.canSend,
      activeSessionId: controller.activeSessionId.value,
      error: controller.error.value,
      pendingApprovals: List<ToolApprovalRequest>.unmodifiable(controller.pendingApprovals.value),
      isOffline: controller.isOffline.value,
      activeToolCalls: List<AgentToolCallUIState>.unmodifiable(controller.activeToolCalls.value),
      toolCallStartTimes: Map<String, DateTime>.unmodifiable(controller.toolCallStartTimes.value),
    );
  }

  /// The [AIConversation] driving message rendering and composer interactions.
  final AIConversation<AgentMessage> conversation;

  /// Where the latest exchange with the agent is (ready, submitted, streaming, or error).
  final AIConversationStatus status;

  /// Current conversation messages, oldest first.
  final List<AgentMessage> messages;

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
  final List<AgentToolCallUIState> activeToolCalls;

  /// First-seen start timestamps for tool calls observed in this session, keyed by tool call id.
  final Map<String, DateTime> toolCallStartTimes;

  /// Whether the conversation currently contains at least one message.
  bool get hasMessages => messages.isNotEmpty;

  @override
  bool operator ==(Object other) =>
      identical(this, other) ||
      other is AISessionSnapshot &&
          identical(other.conversation, conversation) &&
          other.status == status &&
          listEquals(other.messages, messages) &&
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
    identityHashCode(conversation),
    status,
    Object.hashAll(messages),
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

/// Headless builder widget that observes an [AISessionController] and its
/// [AISessionController.conversation].
///
/// Rebuilds whenever either the session controller or its underlying [AIConversation] changes,
/// supplying an immutable [AISessionSnapshot] to [builder]. Automatically re-subscribes if
/// [controller] is replaced and detaches all listeners on disposal.
class AgentSessionBuilder extends StatefulWidget {
  /// Creates an [AgentSessionBuilder].
  const AgentSessionBuilder({
    super.key,
    required this.controller,
    required this.builder,
    this.child,
  });

  /// The session controller to observe.
  final AISessionController controller;

  /// Called with the latest [AISessionSnapshot] and optional static [child].
  final Widget Function(BuildContext context, AISessionSnapshot snapshot, Widget? child) builder;

  /// Optional static subtree passed through to [builder] unchanged across rebuilds.
  final Widget? child;

  @override
  State<AgentSessionBuilder> createState() => _AgentSessionBuilderState();
}

class _AgentSessionBuilderState extends State<AgentSessionBuilder> {
  @override
  void initState() {
    super.initState();
    _attach(widget.controller);
  }

  @override
  void didUpdateWidget(AgentSessionBuilder oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (!identical(oldWidget.controller, widget.controller)) {
      _detach(oldWidget.controller);
      _attach(widget.controller);
    }
  }

  @override
  void dispose() {
    _detach(widget.controller);
    super.dispose();
  }

  void _attach(AISessionController controller) {
    controller.addListener(_handleChanged);
    controller.conversation.addListener(_handleChanged);
  }

  void _detach(AISessionController controller) {
    controller.removeListener(_handleChanged);
    controller.conversation.removeListener(_handleChanged);
  }

  void _handleChanged() {
    if (mounted) setState(() {});
  }

  @override
  Widget build(BuildContext context) {
    return widget.builder(
      context,
      AISessionSnapshot.fromController(widget.controller),
      widget.child,
    );
  }
}

/// Immutable point-in-time snapshot of an [AIVoiceController].
@immutable
final class AIVoiceSnapshot {
  /// Creates an [AIVoiceSnapshot].
  const AIVoiceSnapshot({
    required this.presence,
    required this.caption,
    required this.isStarting,
    required this.isJoined,
    required this.isMuted,
    required this.isCameraEnabled,
    required this.cameraFacing,
    required this.call,
    required this.localParticipant,
    required this.liveUITurn,
    required this.pendingApproval,
    required this.approvalState,
    required this.failure,
  });

  /// Captures the current state of [controller].
  factory AIVoiceSnapshot.fromController(AIVoiceController controller) => AIVoiceSnapshot(
    presence: controller.presence.value,
    caption: controller.caption.value,
    isStarting: controller.isStarting.value,
    isJoined: controller.isJoined.value,
    isMuted: controller.isMuted.value,
    isCameraEnabled: controller.isCameraEnabled.value,
    cameraFacing: controller.cameraFacing.value,
    call: controller.call.value,
    localParticipant: controller.localParticipant.value,
    liveUITurn: controller.liveUITurn.value,
    pendingApproval: controller.pendingApproval.value,
    approvalState: controller.approvalState.value,
    failure: controller.failure.value,
  );

  /// Combined voice presence (visualizer state, status label, speaker, active skills).
  final VoicePresence presence;

  /// Live closed caption for the current spoken turn, or `null`.
  final VoiceCaption? caption;

  /// Whether a voice call is currently starting or joining.
  final bool isStarting;

  /// Whether this device is currently joined to the voice call.
  final bool isJoined;

  /// Whether the local microphone is muted.
  final bool isMuted;

  /// Whether the local camera is enabled on the call.
  final bool isCameraEnabled;

  /// Which camera lens is selected.
  final CameraFacing cameraFacing;

  /// The active Stream Video [video.Call], or `null` when not joined.
  final video.Call? call;

  /// Current local participant state for rendering camera video, or `null`.
  final video.CallParticipantState? localParticipant;

  /// Latest agent turn with generated UI produced during this voice session, or `null`.
  final Turn? liveUITurn;

  /// First pending tool approval request waiting for a user decision, or `null`.
  final ToolApprovalRequest? pendingApproval;

  /// Submission state for [pendingApproval].
  final AIToolApprovalState approvalState;

  /// Unified voice failure, or `null` when healthy.
  final AgentsException? failure;

  /// Convenience getter for [VoicePresence.agentState].
  AIVoiceAgentState get agentState => presence.agentState;

  /// Convenience getter for [VoicePresence.statusLabel].
  String get statusLabel => presence.statusLabel;

  /// Active speaker and level, or `null` while nobody is speaking.
  VoiceSpeaker? get speaker => presence.speaker;

  /// Skills the agent is currently running, or empty when none are active.
  List<String> get activeSkills => presence.activeSkills;

  /// Normalized audio level in `[0.0, 1.0]` derived from [presence].
  double get audioLevel {
    final raw = presence.audioLevel;
    if (raw == null || !raw.isFinite) return 0.0;
    return raw.clamp(0.0, 1.0).toDouble();
  }

  /// Whether the local user is currently speaking.
  bool get isUserSpeaking => presence.isUserSpeaking;

  @override
  bool operator ==(Object other) =>
      identical(this, other) ||
      other is AIVoiceSnapshot &&
          other.presence == presence &&
          other.caption == caption &&
          other.isStarting == isStarting &&
          other.isJoined == isJoined &&
          other.isMuted == isMuted &&
          other.isCameraEnabled == isCameraEnabled &&
          other.cameraFacing == cameraFacing &&
          identical(other.call, call) &&
          other.localParticipant == localParticipant &&
          other.liveUITurn == liveUITurn &&
          other.pendingApproval == pendingApproval &&
          other.approvalState == approvalState &&
          other.failure == failure;

  @override
  int get hashCode => Object.hash(
    presence,
    caption,
    isStarting,
    isJoined,
    isMuted,
    isCameraEnabled,
    cameraFacing,
    call == null ? null : identityHashCode(call),
    localParticipant,
    liveUITurn,
    pendingApproval,
    approvalState,
    failure,
  );
}

/// Headless builder widget that observes an [AIVoiceController].
///
/// Rebuilds whenever the voice controller notifies listeners, supplying an immutable
/// [AIVoiceSnapshot] to [builder]. Automatically re-subscribes if [controller] is replaced and
/// detaches its listener on disposal.
class AgentVoiceBuilder extends StatefulWidget {
  /// Creates an [AgentVoiceBuilder].
  const AgentVoiceBuilder({super.key, required this.controller, required this.builder, this.child});

  /// The voice controller to observe.
  final AIVoiceController controller;

  /// Called with the latest [AIVoiceSnapshot] and optional static [child].
  final Widget Function(BuildContext context, AIVoiceSnapshot snapshot, Widget? child) builder;

  /// Optional static subtree passed through to [builder] unchanged across rebuilds.
  final Widget? child;

  @override
  State<AgentVoiceBuilder> createState() => _AgentVoiceBuilderState();
}

class _AgentVoiceBuilderState extends State<AgentVoiceBuilder> {
  @override
  void initState() {
    super.initState();
    widget.controller.addListener(_handleChanged);
  }

  @override
  void didUpdateWidget(AgentVoiceBuilder oldWidget) {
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
  Widget build(BuildContext context) {
    return widget.builder(context, AIVoiceSnapshot.fromController(widget.controller), widget.child);
  }
}
