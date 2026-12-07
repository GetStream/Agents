/// What a voice agent is doing, shown as motion by `AIVoiceGlowView` and `AIVoiceWaveView`.
enum AIVoiceAgentState {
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
