import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_core/stream_agents_core.dart';
import 'package:stream_agents_voice/src/rtc/ai_voice_agent_state.dart';
import 'package:stream_agents_voice/src/rtc/call_phase.dart';
import 'package:stream_agents_voice/src/rtc/connect_options.dart';
import 'package:stream_agents_voice/src/rtc/voice_agent_state.dart';
import 'package:stream_agents_voice/src/rtc/voice_captions.dart';
import 'package:stream_agents_voice/src/rtc/voice_presence.dart';
import 'package:stream_agents_voice/src/rtc/voice_speaker.dart';
import 'package:stream_video_flutter/stream_video_flutter.dart' as video;

Turn _agentTurn(String id, String text) =>
    Turn(id: id, speaker: Speaker.agent, text: text, at: DateTime(2026));

Turn _userTurn(String id, String text) =>
    Turn(id: id, speaker: const ParticipantSpeaker(), text: text, at: DateTime(2026));

void main() {
  group('Voice RTC units', () {
    test('CallPhase enforces lifecycle transitions and generation staleness', () {
      for (final step in CallStep.values.where((step) => step != CallStep.idle)) {
        expect(CallPhase(step: step).join(), isNull, reason: 'no join starts while ${step.name}');
      }

      final joining = const CallPhase().join()!;
      expect(joining.step, CallStep.joining);
      expect(joining.isCurrent(joining.generation), isTrue);

      final joined = joining.joined(joining.generation)!;
      expect(joined.step, CallStep.joined);

      final retried = joining.failed(joining.generation)!;
      expect(retried.step, CallStep.idle);
      expect(retried.join(), isNotNull);

      final leaving = joining.leave();
      expect(leaving.step, CallStep.leaving);
      expect(leaving.isCurrent(joining.generation), isFalse);
      expect(leaving.joined(joining.generation), isNull);
      expect(leaving.failed(joining.generation), isNull);

      final ended = leaving.left();
      expect(ended.step, CallStep.ended);
      expect(ended.leave().step, CallStep.ended);
    });

    test('connectOptions configures microphone, loudspeaker, and CameraFacing lenses', () {
      final muted = connectOptions(muted: true, camera: false);
      expect(muted.microphone, isA<video.TrackDisabled>());
      expect(muted.camera, isA<video.TrackDisabled>());
      expect(muted.speakerDefaultOn, isTrue);

      final unmuted = connectOptions(muted: false, camera: false);
      expect(unmuted.microphone, isA<video.TrackEnabled>());
      expect(unmuted.camera, isA<video.TrackDisabled>());

      final defaultLens = connectOptions(muted: false, camera: true);
      expect(defaultLens.camera, isA<video.TrackEnabled>());
      expect(defaultLens.cameraFacingMode, video.FacingMode.environment);

      final front = connectOptions(muted: false, camera: true, facing: CameraFacing.front);
      expect(front.camera, isA<video.TrackEnabled>());
      expect(front.cameraFacingMode, video.FacingMode.user);
    });

    test('voiceAgentState maps lifecycle, active speakers, and conversation states', () {
      const cases = [
        (false, false, <bool>[], ConversationState.idle, AIVoiceAgentState.connecting),
        (true, false, <bool>[], ConversationState.idle, AIVoiceAgentState.idle),
        (false, true, [true, false], ConversationState.idle, AIVoiceAgentState.speaking),
        (false, true, [true], ConversationState.responding, AIVoiceAgentState.listening),
        (false, true, <bool>[], ConversationState.responding, AIVoiceAgentState.thinking),
        (false, true, <bool>[], Working(['refund_decision']), AIVoiceAgentState.thinking),
        (false, true, <bool>[], ConversationState.listening, AIVoiceAgentState.listening),
        (false, true, <bool>[], ConversationState.idle, AIVoiceAgentState.idle),
      ];
      for (final (over, joined, speakers, state, expected) in cases) {
        expect(
          voiceAgentState(over: over, joined: joined, speakers: speakers, state: state),
          expected,
        );
      }
    });

    test('computeVoicePresence and describeAgentWork derive state, labels, and speakers', () {
      expect(describeAgentWork(['refund_decision']), 'Working on refund decision');
      expect(
        describeAgentWork(['order_lookup', 'refund_decision']),
        'Working on order lookup and refund decision',
      );
      expect(describeAgentWork(const []), 'Thinking');

      expect(
        computeVoicePresence(over: true, joined: false, state: ConversationState.responding),
        const VoicePresence(agentState: AIVoiceAgentState.idle, statusLabel: ''),
      );
      expect(
        computeVoicePresence(over: false, joined: false, state: ConversationState.idle),
        const VoicePresence(agentState: AIVoiceAgentState.connecting, statusLabel: 'Connecting'),
      );

      final agentSpeaking = computeVoicePresence(
        over: false,
        joined: true,
        state: ConversationState.idle,
        speaker: const VoiceSpeaker(isUser: false, level: 0.9),
      );
      expect(agentSpeaking.agentState, AIVoiceAgentState.speaking);
      expect(agentSpeaking.statusLabel, 'Speaking');
      expect(agentSpeaking.audioLevel, 0.9);
      expect(agentSpeaking.isUserSpeaking, isFalse);

      final userSpeaking = computeVoicePresence(
        over: false,
        joined: true,
        state: const Working(['order_lookup']),
        speaker: const VoiceSpeaker(isUser: true, level: 0.45),
      );
      expect(userSpeaking.agentState, AIVoiceAgentState.listening);
      expect(userSpeaking.statusLabel, 'Listening');
      expect(userSpeaking.audioLevel, 0.45);
      expect(userSpeaking.isUserSpeaking, isTrue);
      expect(userSpeaking.activeSkills, ['order_lookup']);
      expect(userSpeaking.toString(), contains('order_lookup'));

      expect(
        computeVoicePresence(over: false, joined: true, state: ConversationState.listening),
        const VoicePresence(agentState: AIVoiceAgentState.listening, statusLabel: 'Listening'),
      );
      expect(
        computeVoicePresence(over: false, joined: true, state: ConversationState.responding),
        const VoicePresence(agentState: AIVoiceAgentState.thinking, statusLabel: 'Thinking'),
      );
      expect(
        computeVoicePresence(over: false, joined: true, state: const Working(['refund_decision'])),
        const VoicePresence(
          agentState: AIVoiceAgentState.thinking,
          statusLabel: 'Working on refund decision',
          activeSkills: ['refund_decision'],
        ),
      );
      final ready = computeVoicePresence(over: false, joined: true, state: ConversationState.idle);
      expect(ready, const VoicePresence(agentState: AIVoiceAgentState.idle, statusLabel: 'Ready'));
      expect(ready.audioLevel, isNull);
      expect(ready.isUserSpeaking, isFalse);
      expect(
        ready.hashCode,
        const VoicePresence(agentState: AIVoiceAgentState.idle, statusLabel: 'Ready').hashCode,
      );
    });

    test(
      'VoiceSpeakerTracker prioritizes agent, debounces user onset, and suppresses echo tail',
      () {
        // Silence returns null; simultaneous audio prioritizes the agent.
        {
          var now = Duration.zero;
          final tracker = VoiceSpeakerTracker(elapsed: () => now);
          expect(
            tracker.update(
              agentIsSpeaking: false,
              agentLevel: 0,
              userIsSpeaking: false,
              userLevel: 0,
            ),
            isNull,
          );
          now = const Duration(seconds: 1);
          final agent = tracker.update(
            agentIsSpeaking: true,
            agentLevel: 0.8,
            userIsSpeaking: true,
            userLevel: 0.6,
          );
          expect(agent, const VoiceSpeaker(isUser: false, level: 0.8));
          expect(agent.hashCode, const VoiceSpeaker(isUser: false, level: 0.8).hashCode);
          expect(agent.toString(), contains('level: 0.8'));
        }

        // User onset requires 120ms continuous speech; brief noise stops reset the timer.
        {
          var now = Duration.zero;
          final tracker = VoiceSpeakerTracker(elapsed: () => now);
          expect(
            tracker.update(
              agentIsSpeaking: false,
              agentLevel: 0,
              userIsSpeaking: true,
              userLevel: 0.4,
            ),
            isNull,
          );
          now = const Duration(milliseconds: 119);
          expect(
            tracker.update(
              agentIsSpeaking: false,
              agentLevel: 0,
              userIsSpeaking: true,
              userLevel: 0.5,
            ),
            isNull,
          );
          now = const Duration(milliseconds: 120);
          expect(
            tracker.update(
              agentIsSpeaking: false,
              agentLevel: 0,
              userIsSpeaking: true,
              userLevel: 0.6,
            ),
            const VoiceSpeaker(isUser: true, level: 0.6),
          );
        }

        {
          var now = Duration.zero;
          final tracker = VoiceSpeakerTracker(elapsed: () => now);
          tracker.update(
            agentIsSpeaking: false,
            agentLevel: 0,
            userIsSpeaking: true,
            userLevel: 0.3,
          );
          now = const Duration(milliseconds: 80);
          tracker.update(
            agentIsSpeaking: false,
            agentLevel: 0,
            userIsSpeaking: false,
            userLevel: 0,
          );
          now = const Duration(milliseconds: 100);
          expect(
            tracker.update(
              agentIsSpeaking: false,
              agentLevel: 0,
              userIsSpeaking: true,
              userLevel: 0.4,
            ),
            isNull,
          );
          now = const Duration(milliseconds: 219);
          expect(
            tracker.update(
              agentIsSpeaking: false,
              agentLevel: 0,
              userIsSpeaking: true,
              userLevel: 0.4,
            ),
            isNull,
          );
          now = const Duration(milliseconds: 220);
          expect(
            tracker.update(
              agentIsSpeaking: false,
              agentLevel: 0,
              userIsSpeaking: true,
              userLevel: 0.4,
            ),
            const VoiceSpeaker(isUser: true, level: 0.4),
          );
        }

        // Suppresses local mic echo for 300ms after agent stops speaking.
        {
          var now = const Duration(milliseconds: 100);
          final tracker = VoiceSpeakerTracker(elapsed: () => now);
          expect(
            tracker.update(
              agentIsSpeaking: true,
              agentLevel: 0.9,
              userIsSpeaking: true,
              userLevel: 0.5,
            ),
            const VoiceSpeaker(isUser: false, level: 0.9),
          );
          now = const Duration(milliseconds: 400);
          expect(
            tracker.update(
              agentIsSpeaking: false,
              agentLevel: 0,
              userIsSpeaking: true,
              userLevel: 0.5,
            ),
            isNull,
          );
          now = const Duration(milliseconds: 401);
          expect(
            tracker.update(
              agentIsSpeaking: false,
              agentLevel: 0,
              userIsSpeaking: true,
              userLevel: 0.5,
            ),
            const VoiceSpeaker(isUser: true, level: 0.5),
          );
        }

        // reset() clears echo-tail and onset history.
        {
          var now = Duration.zero;
          final tracker = VoiceSpeakerTracker(elapsed: () => now);
          tracker.update(
            agentIsSpeaking: true,
            agentLevel: 0.9,
            userIsSpeaking: false,
            userLevel: 0,
          );
          tracker.reset();
          now = const Duration(milliseconds: 10);
          tracker.update(
            agentIsSpeaking: false,
            agentLevel: 0,
            userIsSpeaking: true,
            userLevel: 0.4,
          );
          now = const Duration(milliseconds: 130);
          expect(
            tracker.update(
              agentIsSpeaking: false,
              agentLevel: 0,
              userIsSpeaking: true,
              userLevel: 0.4,
            ),
            const VoiceSpeaker(isUser: true, level: 0.4),
          );
        }
      },
    );

    test(
      'VoiceCaptionTracker slices sentences, paces agent speech, flushes, lingers, and resets',
      () {
        // Word/sentence boundary slicing and bounds clamping.
        expect(VoiceCaptionTracker.sentence('Hello world', 0), '');
        expect(VoiceCaptionTracker.sentence('Hello world', 3), '');
        expect(VoiceCaptionTracker.sentence('Hello world', 6), 'Hello');
        expect(VoiceCaptionTracker.sentence('Hello world', 10), 'Hello');
        expect(VoiceCaptionTracker.sentence('Hello world', 11), 'Hello world');
        const text = 'First sentence. Second! Third?\nFourth line';
        expect(VoiceCaptionTracker.sentence(text, text.length), 'Fourth line');
        expect(VoiceCaptionTracker.sentence('First sentence. Second word', 23), 'Second');
        expect(VoiceCaptionTracker.sentence('Hi', -5), '');
        expect(VoiceCaptionTracker.sentence('Hi', 99), 'Hi');

        // Reveals agent words at 15 chars/sec while audible and pauses during silence.
        {
          var now = Duration.zero;
          final tracker = VoiceCaptionTracker(elapsed: () => now);
          final turn = _agentTurn('t1', 'Hello there friend');

          expect(tracker.update(turn: turn, agentIsAudible: true, agentIsAnswering: true), isNull);

          now = const Duration(milliseconds: 400);
          final caption = tracker.update(turn: turn, agentIsAudible: true, agentIsAnswering: true);
          expect(caption, const VoiceCaption(text: 'Hello', isUser: false));
          expect(caption.hashCode, const VoiceCaption(text: 'Hello', isUser: false).hashCode);
          expect(caption.toString(), contains('Hello'));

          now = const Duration(milliseconds: 1000);
          expect(
            tracker.update(turn: turn, agentIsAudible: false, agentIsAnswering: true),
            const VoiceCaption(text: 'Hello', isUser: false),
          );

          now = const Duration(milliseconds: 1400);
          expect(
            tracker.update(turn: turn, agentIsAudible: true, agentIsAnswering: true),
            const VoiceCaption(text: 'Hello there', isUser: false),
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
            const VoiceCaption(text: 'Hello', isUser: false),
          );
          now = const Duration(milliseconds: 1900);
          expect(
            tracker.update(turn: turn, agentIsAudible: false, agentIsAnswering: false),
            const VoiceCaption(text: 'Hello', isUser: false),
          );
          now = const Duration(milliseconds: 1901);
          expect(
            tracker.update(turn: turn, agentIsAudible: false, agentIsAnswering: false),
            const VoiceCaption(text: 'Hello there friend', isUser: false),
          );
        }

        // Shows user turn immediately and hides after 2500ms linger without flickering.
        {
          var now = Duration.zero;
          final tracker = VoiceCaptionTracker(elapsed: () => now);
          final turn = _userTurn('u1', 'How is the weather?');

          expect(
            tracker.update(turn: turn, agentIsAudible: false, agentIsAnswering: false),
            const VoiceCaption(text: 'How is the weather?', isUser: true),
          );
          expect(tracker.isVisible, isTrue);

          now = const Duration(milliseconds: 2499);
          expect(
            tracker.update(turn: turn, agentIsAudible: false, agentIsAnswering: false),
            const VoiceCaption(text: 'How is the weather?', isUser: true),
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

        // Resets pacing on new agent turn while previous lingers, and reset() clears all.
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
            const VoiceCaption(text: 'Second', isUser: false),
          );
          expect(tracker.current, isNotNull);

          tracker.reset();
          expect(tracker.current, isNull);
          expect(tracker.isVisible, isFalse);
        }
      },
    );
  });
}
