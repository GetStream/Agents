import 'package:stream_agents_core/stream_agents_core.dart';
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';

import 'voice_speaker.dart';

/// Combined voice call presence: what Stream Chat's voice indicator should show, a human-readable
/// status label, who is currently speaking (with audio level), and any active skills.
final class VoicePresence {
  /// Creates a voice presence snapshot from [agentState], [statusLabel], and optional [speaker].
  const VoicePresence({
    required this.agentState,
    required this.statusLabel,
    this.speaker,
    this.activeSkills = const [],
  });

  /// The agent's state for Stream Chat's `AIVoiceGlowView` or `AIVoiceWaveView`.
  final AIVoiceAgentState agentState;

  /// Human-readable status text describing what the agent is currently doing.
  final String statusLabel;

  /// Who is currently speaking and at what level, or null while nobody is.
  final VoiceSpeaker? speaker;

  /// Skills the agent is currently working on, or empty when none are active.
  final List<String> activeSkills;

  /// The active speaker's audio level, or null when nobody is speaking.
  double? get audioLevel => speaker?.level;

  /// Whether the local user is currently speaking.
  bool get isUserSpeaking => speaker?.isUser ?? false;

  @override
  bool operator ==(Object other) =>
      other is VoicePresence &&
      other.agentState == agentState &&
      other.statusLabel == statusLabel &&
      other.speaker == speaker &&
      _sameStrings(other.activeSkills, activeSkills);

  @override
  int get hashCode => Object.hash(agentState, statusLabel, speaker, Object.hashAll(activeSkills));

  @override
  String toString() =>
      'VoicePresence(agentState: $agentState, statusLabel: $statusLabel, '
      'speaker: $speaker, activeSkills: $activeSkills)';
}

/// Human-readable label for the skills the agent is working on.
String describeAgentWork(List<String> skills) {
  if (skills.isEmpty) return 'Thinking';
  return 'Working on ${skills.map((s) => s.replaceAll('_', ' ')).join(' and ')}';
}

/// Computes the combined [VoicePresence] from call lifecycle, conversation state, and smoothed
/// speaker detection.
///
/// [over] is whether the call is over for this device (left, ended, or failed). [joined] is whether
/// this device is on the call, [state] is the session's [ConversationState], and [speaker] is the
/// smoothed speaker from [VoiceSpeakerTracker], or null while nobody is speaking.
VoicePresence computeVoicePresence({
  required bool over,
  required bool joined,
  required ConversationState state,
  VoiceSpeaker? speaker,
}) {
  if (over) {
    return const VoicePresence(agentState: AIVoiceAgentState.idle, statusLabel: '');
  }
  if (!joined) {
    return const VoicePresence(agentState: AIVoiceAgentState.connecting, statusLabel: 'Connecting');
  }
  final activeSkills = state is Working ? state.skills : const <String>[];
  if (speaker != null) {
    return VoicePresence(
      agentState: speaker.isUser ? AIVoiceAgentState.listening : AIVoiceAgentState.speaking,
      statusLabel: speaker.isUser ? 'Listening' : 'Speaking',
      speaker: speaker,
      activeSkills: activeSkills,
    );
  }
  return switch (state) {
    Listening() => const VoicePresence(
      agentState: AIVoiceAgentState.listening,
      statusLabel: 'Listening',
    ),
    Responding() => const VoicePresence(
      agentState: AIVoiceAgentState.thinking,
      statusLabel: 'Thinking',
    ),
    Working(:final skills) => VoicePresence(
      agentState: AIVoiceAgentState.thinking,
      statusLabel: describeAgentWork(skills),
      activeSkills: skills,
    ),
    _ => const VoicePresence(agentState: AIVoiceAgentState.idle, statusLabel: 'Ready'),
  };
}

bool _sameStrings(List<String> a, List<String> b) {
  if (identical(a, b)) return true;
  if (a.length != b.length) return false;
  for (var i = 0; i < a.length; i++) {
    if (a[i] != b[i]) return false;
  }
  return true;
}
