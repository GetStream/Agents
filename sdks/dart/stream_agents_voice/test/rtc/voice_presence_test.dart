import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_core/stream_agents_core.dart';
import 'package:stream_agents_voice/src/rtc/ai_voice_agent_state.dart';
import 'package:stream_agents_voice/src/rtc/voice_presence.dart';
import 'package:stream_agents_voice/src/rtc/voice_speaker.dart';

void main() {
  group('VoicePresence', () {
    test('formats skill labels and supports audioLevel, equality, hashCode, and toString', () {
      expect(describeAgentWork(['refund_decision']), 'Working on refund decision');
      expect(
        describeAgentWork(['order_lookup', 'refund_decision']),
        'Working on order lookup and refund decision',
      );
      expect(describeAgentWork(const []), 'Thinking');

      const user = VoiceSpeaker(isUser: true, level: 0.65);
      const a = VoicePresence(
        agentState: AIVoiceAgentState.listening,
        statusLabel: 'Listening',
        speaker: user,
        activeSkills: ['search_docs'],
      );
      const b = VoicePresence(
        agentState: AIVoiceAgentState.listening,
        statusLabel: 'Listening',
        speaker: VoiceSpeaker(isUser: true, level: 0.65),
        activeSkills: ['search_docs'],
      );
      const c = VoicePresence(agentState: AIVoiceAgentState.idle, statusLabel: 'Ready');

      expect(a.audioLevel, 0.65);
      expect(a.isUserSpeaking, isTrue);
      expect(c.audioLevel, isNull);
      expect(c.isUserSpeaking, isFalse);
      expect(a, equals(b));
      expect(a.hashCode, equals(b.hashCode));
      expect(a, isNot(equals(c)));
      expect(a.toString(), contains('Listening'));
      expect(a.toString(), contains('search_docs'));
    });

    test('computeVoicePresence derives state, status label, speaker, and active skills', () {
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
      expect(
        computeVoicePresence(over: false, joined: true, state: ConversationState.idle),
        const VoicePresence(agentState: AIVoiceAgentState.idle, statusLabel: 'Ready'),
      );
    });
  });
}
