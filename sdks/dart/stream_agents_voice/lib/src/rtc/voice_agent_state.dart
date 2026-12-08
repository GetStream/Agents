import 'package:stream_agents_core/stream_agents_core.dart';

/// What the agent is doing on a call, as Stream Chat's voice views show it.
///
/// [over] is whether the call is over for this device: left, or failed. [joined] is whether this
/// device is on it, [speakers] which of the call's active speakers are this device (`true`) or
/// someone else, the agent, and [state] what the session is doing. Connecting only before the
/// first join: a call left is idle.
VoiceAgentState voiceAgentState({
  required bool over,
  required bool joined,
  required List<bool> speakers,
  required ConversationState state,
}) {
  if (over) return VoiceAgentState.idle;
  if (!joined) return VoiceAgentState.connecting;
  if (speakers.any((isLocal) => !isLocal)) return VoiceAgentState.speaking;
  if (speakers.any((isLocal) => isLocal)) return VoiceAgentState.listening;
  return switch (state) {
    Listening() => VoiceAgentState.listening,
    Responding() || Working() => VoiceAgentState.thinking,
    _ => VoiceAgentState.idle,
  };
}

/// What a voice agent is doing, shown as motion by `VoiceGlow` and `VoiceWave`.
enum VoiceAgentState {
  /// Waiting to be spoken to: a calm, subtle shimmer.
  idle,

  /// Joining or setting up the call: a loader sweep with a pulsing breath.
  connecting,

  /// Hearing the user: a gentle expand and contract.
  listening,

  /// Working on an answer: a slow orbit or travelling wave.
  thinking,

  /// Talking: expressive motion that ebbs and pauses like speech.
  speaking,
}
