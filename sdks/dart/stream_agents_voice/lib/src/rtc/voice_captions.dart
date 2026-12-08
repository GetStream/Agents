import 'package:stream_agents_core/stream_agents_core.dart';

/// What a closed caption says, whether the local user said it, and whether it should still be
/// shown.
final class VoiceCaption {
  /// Creates a closed caption showing [text] for the user or agent.
  const VoiceCaption({required this.text, required this.isUser, this.isVisible = true});

  /// The sentence currently being shown.
  final String text;

  /// Whether the local user said this (`true`) or the agent did (`false`).
  final bool isUser;

  /// Whether the caption should currently be visible, becoming false after [VoiceCaptionTracker.linger]
  /// of silence so a view can fade the last sentence out cleanly.
  final bool isVisible;

  @override
  bool operator ==(Object other) =>
      other is VoiceCaption &&
      other.text == text &&
      other.isUser == isUser &&
      other.isVisible == isVisible;

  @override
  int get hashCode => Object.hash(text, isUser, isVisible);

  @override
  String toString() => 'VoiceCaption(text: $text, isUser: $isUser, isVisible: $isVisible)';
}

/// Closed captions for a spoken conversation: what is being said, a sentence at a time, fading out
/// a moment after the talking stops.
///
/// The agent's reply is written before it is spoken, so its words are revealed at the pace of its
/// voice, counting the time its audio is heard, rather than as they arrive. What the user said
/// appears once it has been transcribed.
final class VoiceCaptionTracker {
  /// Creates a caption tracker using [elapsed] as its clock, defaulting to a monotonic stopwatch.
  VoiceCaptionTracker({Duration Function()? elapsed}) : _elapsed = elapsed ?? _defaultClock() {
    _lastNow = _elapsed();
  }

  static Duration Function() _defaultClock() {
    final stopwatch = Stopwatch()..start();
    return () => stopwatch.elapsed;
  }

  /// About how fast the agent speaks, in characters a second.
  static const pace = 15.0;

  /// How long a caption stays visible once nothing new is being said.
  static const linger = Duration(milliseconds: 2500);

  /// How long the agent has to be quiet, with its reply written, for the reply to be over.
  static const finished = Duration(milliseconds: 1500);

  final Duration Function() _elapsed;
  VoiceCaption? _current;
  String? _lastText;
  bool _lastIsUser = false;
  String? _turnId;
  Duration _spoken = Duration.zero;
  Duration? _lastAudible;
  Duration? _lastChange;
  late Duration _lastNow;

  /// The latest caption, or null before anything has been captioned.
  VoiceCaption? get current => _current;

  /// Whether [current] is currently visible.
  bool get isVisible => _current?.isVisible ?? false;

  /// Advances the captions to [now] (or the tracker's clock), [elapsed] after the last update,
  /// and returns the updated [current] caption.
  VoiceCaption? update({
    required Turn? turn,
    required bool agentIsAudible,
    required bool agentIsAnswering,
    Duration? now,
    Duration? elapsed,
  }) {
    final time = now ?? _elapsed();
    final delta = elapsed ?? (time >= _lastNow ? time - _lastNow : Duration.zero);
    _lastNow = time;

    String? nextText;
    var nextIsUser = false;
    if (turn != null && turn.speaker.isAgent) {
      if (turn.id != _turnId) {
        _turnId = turn.id;
        _spoken = Duration.zero;
      }
      if (agentIsAudible) {
        _spoken += delta;
        _lastAudible = time;
      }
      // Once the agent has stopped for good, whatever the pacing has not reached yet is shown, so
      // a reply never ends half captioned.
      final lastAudible = _lastAudible;
      final isOver =
          _spoken > Duration.zero &&
          !agentIsAnswering &&
          (lastAudible == null || time - lastAudible > finished);
      final paced = (_spoken.inMicroseconds / Duration.microsecondsPerSecond * pace).floor();
      final count = isOver ? turn.text.length : paced.clamp(0, turn.text.length);
      final said = sentence(turn.text, count);
      if (said.isNotEmpty) {
        nextText = said;
        nextIsUser = false;
      }
    } else if (turn != null) {
      final said = sentence(turn.text, turn.text.length);
      if (said.isNotEmpty) {
        nextText = said;
        nextIsUser = true;
      }
    }

    if (nextText != null && (nextText != _lastText || nextIsUser != _lastIsUser)) {
      _lastText = nextText;
      _lastIsUser = nextIsUser;
      _lastChange = time;
    }

    final lastText = _lastText;
    if (lastText == null) {
      _current = null;
    } else {
      final lastChange = _lastChange;
      final visible = agentIsAudible || (lastChange != null && time - lastChange < linger);
      _current = VoiceCaption(text: lastText, isUser: _lastIsUser, isVisible: visible);
    }
    return _current;
  }

  /// Resets all caption tracking state.
  void reset() {
    _current = null;
    _lastText = null;
    _lastIsUser = false;
    _turnId = null;
    _spoken = Duration.zero;
    _lastAudible = null;
    _lastChange = null;
    _lastNow = _elapsed();
  }

  /// The sentence being said once the first [count] characters of [text] have been: whole words
  /// only, starting after the last sentence that has ended.
  static String sentence(String text, int count) {
    final clamped = count.clamp(0, text.length);
    var said = text.substring(0, clamped);
    if (clamped < text.length) {
      // Hold back a word until all of it has been said.
      final space = said.lastIndexOf(_space);
      said = space < 0 ? '' : said.substring(0, space);
    }
    var start = 0;
    for (var i = 0; i < said.length - 1; i++) {
      final ends = '.!?'.contains(said[i]) || said[i] == '\n';
      if (ends && said[i + 1].trim().isEmpty) start = i + 1;
    }
    return said.substring(start).trim();
  }

  static final _space = RegExp(r'\s');
}
