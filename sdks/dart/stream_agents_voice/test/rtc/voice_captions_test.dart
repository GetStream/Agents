import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_voice/stream_agents_voice.dart';

Turn _agentTurn(String id, String text) =>
    Turn(id: id, speaker: Speaker.agent, text: text, at: DateTime(2026));

Turn _userTurn(String id, String text) =>
    Turn(id: id, speaker: const ParticipantSpeaker(), text: text, at: DateTime(2026));

void main() {
  group('VoiceCaptionTracker', () {
    test('supports VoiceCaption value semantics and sentence word/boundary slicing', () {
      const a = VoiceCaption(text: 'Hello', isUser: true);
      const b = VoiceCaption(text: 'Hello', isUser: true, isVisible: true);
      const c = VoiceCaption(text: 'Hello', isUser: true, isVisible: false);

      expect(a, equals(b));
      expect(a.hashCode, equals(b.hashCode));
      expect(a, isNot(equals(c)));
      expect(a.toString(), contains('Hello'));
      expect(a.toString(), contains('isUser: true'));
      expect(c.toString(), contains('isVisible: false'));

      // Holds back partial words until a whole word is revealed.
      expect(VoiceCaptionTracker.sentence('Hello world', 0), '');
      expect(VoiceCaptionTracker.sentence('Hello world', 3), '');
      expect(VoiceCaptionTracker.sentence('Hello world', 6), 'Hello');
      expect(VoiceCaptionTracker.sentence('Hello world', 10), 'Hello');
      expect(VoiceCaptionTracker.sentence('Hello world', 11), 'Hello world');

      // Splits on sentence-ending punctuation and newlines, and clamps out-of-range counts.
      const text = 'First sentence. Second! Third?\nFourth line';
      expect(VoiceCaptionTracker.sentence(text, text.length), 'Fourth line');
      expect(VoiceCaptionTracker.sentence('First sentence. Second word', 23), 'Second');
      expect(VoiceCaptionTracker.sentence('Hi', -5), '');
      expect(VoiceCaptionTracker.sentence('Hi', 99), 'Hi');
    });

    test('paces agent speech, flushes on finish, lingers user turns, and resets cleanly', () {
      // Reveals agent words at 15 chars/sec while audible and pauses during silence.
      {
        var now = Duration.zero;
        final tracker = VoiceCaptionTracker(elapsed: () => now);
        final turn = _agentTurn('t1', 'Hello there friend');

        expect(tracker.update(turn: turn, agentIsAudible: true, agentIsAnswering: true), isNull);

        now = const Duration(milliseconds: 400);
        expect(
          tracker.update(turn: turn, agentIsAudible: true, agentIsAnswering: true),
          const VoiceCaption(text: 'Hello', isUser: false, isVisible: true),
        );

        now = const Duration(milliseconds: 1000);
        expect(
          tracker.update(turn: turn, agentIsAudible: false, agentIsAnswering: true),
          const VoiceCaption(text: 'Hello', isUser: false, isVisible: true),
        );

        now = const Duration(milliseconds: 1400);
        expect(
          tracker.update(turn: turn, agentIsAudible: true, agentIsAnswering: true),
          const VoiceCaption(text: 'Hello there', isUser: false, isVisible: true),
        );
      }

      // Flushes remaining agent text once silent >1500ms and not answering.
      {
        var now = Duration.zero;
        final tracker = VoiceCaptionTracker(elapsed: () => now);
        final turn = _agentTurn('t1', 'Hello there friend');

        now = const Duration(milliseconds: 400);
        expect(
          tracker.update(turn: turn, agentIsAudible: true, agentIsAnswering: false),
          const VoiceCaption(text: 'Hello', isUser: false, isVisible: true),
        );

        now = const Duration(milliseconds: 1900);
        expect(
          tracker.update(turn: turn, agentIsAudible: false, agentIsAnswering: false),
          const VoiceCaption(text: 'Hello', isUser: false, isVisible: true),
        );

        now = const Duration(milliseconds: 1901);
        expect(
          tracker.update(turn: turn, agentIsAudible: false, agentIsAnswering: false),
          const VoiceCaption(text: 'Hello there friend', isUser: false, isVisible: true),
        );
      }

      // Shows user turn immediately and hides after 2500ms linger without flickering.
      {
        var now = Duration.zero;
        final tracker = VoiceCaptionTracker(elapsed: () => now);
        final turn = _userTurn('u1', 'How is the weather?');

        expect(
          tracker.update(turn: turn, agentIsAudible: false, agentIsAnswering: false),
          const VoiceCaption(text: 'How is the weather?', isUser: true, isVisible: true),
        );
        expect(tracker.isVisible, isTrue);

        now = const Duration(milliseconds: 2499);
        expect(
          tracker.update(turn: turn, agentIsAudible: false, agentIsAnswering: false),
          const VoiceCaption(text: 'How is the weather?', isUser: true, isVisible: true),
        );

        now = const Duration(milliseconds: 2500);
        expect(
          tracker.update(turn: turn, agentIsAudible: false, agentIsAnswering: false),
          const VoiceCaption(text: 'How is the weather?', isUser: true, isVisible: false),
        );
        expect(tracker.isVisible, isFalse);

        now = const Duration(milliseconds: 2600);
        expect(
          tracker.update(turn: turn, agentIsAudible: false, agentIsAnswering: false),
          const VoiceCaption(text: 'How is the weather?', isUser: true, isVisible: false),
        );
      }

      // Resets pacing when a new agent turn begins while previous lingers, and reset() clears all.
      {
        var now = Duration.zero;
        final tracker = VoiceCaptionTracker(elapsed: () => now);

        now = const Duration(seconds: 2);
        tracker.update(
          turn: _agentTurn('t1', 'First reply here.'),
          agentIsAudible: true,
          agentIsAnswering: false,
        );

        now = const Duration(milliseconds: 2100);
        final lingering = tracker.update(
          turn: _agentTurn('t2', 'Second reply'),
          agentIsAudible: false,
          agentIsAnswering: true,
        );
        expect(lingering?.text, 'First reply here.');

        now = const Duration(milliseconds: 2600);
        expect(
          tracker.update(
            turn: _agentTurn('t2', 'Second reply'),
            agentIsAudible: true,
            agentIsAnswering: true,
          ),
          const VoiceCaption(text: 'Second', isUser: false, isVisible: true),
        );
        expect(tracker.current, isNotNull);

        tracker.reset();
        expect(tracker.current, isNull);
        expect(tracker.isVisible, isFalse);
      }
    });
  });
}
