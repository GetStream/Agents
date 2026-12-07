import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';
import 'package:stream_agents_core/stream_agents_core.dart';

/// What the agent is doing on a call, as Stream Chat's voice views show it.
///
/// [over] is whether the call is over for this device: left, or failed. [joined] is whether this
/// device is on it, [speakers] which of the call's active speakers are this device (`true`) or
/// someone else, the agent, and [state] what the session is doing. Connecting only before the
/// first join: a call left is idle.
AIVoiceAgentState voiceAgentState({
  required bool over,
  required bool joined,
  required List<bool> speakers,
  required ConversationState state,
}) {
  if (over) return AIVoiceAgentState.idle;
  if (!joined) return AIVoiceAgentState.connecting;
  if (speakers.any((isLocal) => !isLocal)) return AIVoiceAgentState.speaking;
  if (speakers.any((isLocal) => isLocal)) return AIVoiceAgentState.listening;
  return switch (state) {
    Listening() => AIVoiceAgentState.listening,
    Responding() || Working() => AIVoiceAgentState.thinking,
    _ => AIVoiceAgentState.idle,
  };
}
