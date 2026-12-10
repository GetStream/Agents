import 'package:flutter/foundation.dart' show listEquals;
import 'package:flutter/widgets.dart';
import 'package:stream_agents_ui/stream_agents_ui.dart';
import 'package:stream_agents_voice/src/rtc/rtc.dart';
import 'package:stream_agents_voice/src/state/state.dart';
import 'package:stream_video_flutter/stream_video_flutter.dart' as video;

/// Immutable point-in-time snapshot of an [VoiceController].
@immutable
final class VoiceSnapshot {
  /// Creates an [VoiceSnapshot].
  const VoiceSnapshot({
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
    this.toolCalls = const [],
  });

  /// Captures the current state of [controller].
  factory VoiceSnapshot.fromController(VoiceController controller) => VoiceSnapshot(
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
    toolCalls: controller.toolCalls.value,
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

  /// The tool calls of the agent's answer on the call ([VoiceController.toolCalls]).
  final List<AIToolCallPart> toolCalls;

  /// Convenience getter for [VoicePresence.agentState].
  VoiceAgentState get agentState => presence.agentState;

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
      other is VoiceSnapshot &&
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
          other.failure == failure &&
          listEquals(other.toolCalls, toolCalls);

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
    Object.hashAll(toolCalls),
  );
}

/// Headless builder widget that observes an [VoiceController].
class VoiceBuilder extends StatefulWidget {
  /// Creates an [VoiceBuilder].
  const VoiceBuilder({super.key, required this.controller, required this.builder, this.child});

  /// The voice controller to observe.
  final VoiceController controller;

  /// Called with the latest [VoiceSnapshot] and optional static [child].
  final Widget Function(BuildContext context, VoiceSnapshot snapshot, Widget? child) builder;

  /// Optional static subtree passed through to [builder] unchanged across rebuilds.
  final Widget? child;

  @override
  State<VoiceBuilder> createState() => _AIVoiceBuilderState();
}

class _AIVoiceBuilderState extends State<VoiceBuilder> {
  @override
  void initState() {
    super.initState();
    widget.controller.addListener(_handleChanged);
  }

  @override
  void didUpdateWidget(VoiceBuilder oldWidget) {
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
    return widget.builder(context, VoiceSnapshot.fromController(widget.controller), widget.child);
  }
}
