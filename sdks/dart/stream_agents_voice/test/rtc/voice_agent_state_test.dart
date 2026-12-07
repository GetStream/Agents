import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_core/stream_agents_core.dart';
import 'package:stream_agents_voice/src/rtc/ai_voice_agent_state.dart';
import 'package:stream_agents_voice/src/rtc/voice_agent_state.dart';

void main() {
  group('voiceAgentState', () {
    test('maps call lifecycle, active speakers, and conversation state to indicator states', () {
      final cases = [
        (
          name: 'connecting before join',
          over: false,
          joined: false,
          speakers: const <bool>[],
          state: ConversationState.idle,
          expected: AIVoiceAgentState.connecting,
        ),
        (
          name: 'idle once call is over even if not joined',
          over: true,
          joined: false,
          speakers: const <bool>[],
          state: ConversationState.idle,
          expected: AIVoiceAgentState.idle,
        ),
        (
          name: 'speaking when remote speaker is active alongside local',
          over: false,
          joined: true,
          speakers: const [true, false],
          state: ConversationState.idle,
          expected: AIVoiceAgentState.speaking,
        ),
        (
          name: 'listening when only local device speaks even while responding',
          over: false,
          joined: true,
          speakers: const [true],
          state: ConversationState.responding,
          expected: AIVoiceAgentState.listening,
        ),
        (
          name: 'thinking while session responds between speakers',
          over: false,
          joined: true,
          speakers: const <bool>[],
          state: ConversationState.responding,
          expected: AIVoiceAgentState.thinking,
        ),
        (
          name: 'thinking while session works on skills',
          over: false,
          joined: true,
          speakers: const <bool>[],
          state: const Working(['refund_decision']),
          expected: AIVoiceAgentState.thinking,
        ),
        (
          name: 'listening while session listens between speakers',
          over: false,
          joined: true,
          speakers: const <bool>[],
          state: ConversationState.listening,
          expected: AIVoiceAgentState.listening,
        ),
        (
          name: 'idle while session rests',
          over: false,
          joined: true,
          speakers: const <bool>[],
          state: ConversationState.idle,
          expected: AIVoiceAgentState.idle,
        ),
      ];

      for (final c in cases) {
        expect(
          voiceAgentState(over: c.over, joined: c.joined, speakers: c.speakers, state: c.state),
          c.expected,
          reason: c.name,
        );
      }
    });
  });
}
