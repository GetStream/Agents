/// Who is speaking on a voice call, and how loudly.
final class VoiceSpeaker {
  /// Creates a speaker reading with [isUser] and audio [level].
  const VoiceSpeaker({required this.isUser, required this.level});

  /// Whether the local user is speaking (`true`) or the agent is (`false`).
  final bool isUser;

  /// The speaker's current audio level.
  final double level;

  @override
  bool operator ==(Object other) =>
      other is VoiceSpeaker && other.isUser == isUser && other.level == level;

  @override
  int get hashCode => Object.hash(isUser, level);

  @override
  String toString() => 'VoiceSpeaker(isUser: $isUser, level: $level)';
}

/// Tells who is speaking on a call from whether each side is heard.
///
/// The agent comes first: while its voice plays, the microphone hears it too. The local user
/// counts once they have kept talking for [onset], and not while what is left of the agent's
/// voice after echo cancellation could still be what the microphone hears ([echoTail]).
final class VoiceSpeakerTracker {
  /// Creates a speaker tracker using [elapsed] as its clock, defaulting to a monotonic stopwatch.
  VoiceSpeakerTracker({Duration Function()? elapsed}) : _elapsed = elapsed ?? _defaultClock();

  static Duration Function() _defaultClock() {
    final stopwatch = Stopwatch()..start();
    return () => stopwatch.elapsed;
  }

  /// How long after the agent was last heard the microphone is still ignored.
  static const echoTail = Duration(milliseconds: 300);

  /// How long the user has to keep talking to count, so brief room noise does not.
  static const onset = Duration(milliseconds: 120);

  final Duration Function() _elapsed;
  Duration? _agentLastHeard;
  Duration? _userSince;

  /// Who is speaking at [now] (or the tracker's clock), or null while nobody is.
  VoiceSpeaker? update({
    required bool agentIsSpeaking,
    required double agentLevel,
    required bool userIsSpeaking,
    required double userLevel,
    Duration? now,
  }) {
    final time = now ?? _elapsed();
    _userSince = userIsSpeaking ? _userSince ?? time : null;
    if (agentIsSpeaking) {
      _agentLastHeard = time;
      return VoiceSpeaker(isUser: false, level: agentLevel);
    }
    final userSince = _userSince;
    if (userSince == null || time - userSince < onset) return null;
    final agentLastHeard = _agentLastHeard;
    if (agentLastHeard != null && time - agentLastHeard <= echoTail) return null;
    return VoiceSpeaker(isUser: true, level: userLevel);
  }

  /// Resets tracked echo-tail and onset history.
  void reset() {
    _agentLastHeard = null;
    _userSince = null;
  }
}
