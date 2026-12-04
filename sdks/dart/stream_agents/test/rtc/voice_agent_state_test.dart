import 'package:flutter_test/flutter_test.dart';
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';
import 'package:stream_agents/src/core/core.dart';
import 'package:stream_agents/src/rtc/voice_agent_state.dart';

void main() {
  group('voiceAgentState', () {
    AIVoiceAgentState stateOf({
      bool over = false,
      bool joined = true,
      List<bool> speakers = const [],
      ConversationState state = ConversationState.idle,
    }) => voiceAgentState(over: over, joined: joined, speakers: speakers, state: state);

    test('is connecting before this device has joined', () {
      expect(stateOf(joined: false), AIVoiceAgentState.connecting);
    });

    test('is idle once the call is over, not connecting', () {
      expect(stateOf(over: true, joined: false), AIVoiceAgentState.idle);
    });

    test('is speaking while somebody other than this device speaks', () {
      expect(stateOf(speakers: [true, false]), AIVoiceAgentState.speaking);
    });

    test('is listening while only this device speaks', () {
      expect(
        stateOf(speakers: [true], state: ConversationState.responding),
        AIVoiceAgentState.listening,
      );
    });

    test('is thinking between turns while the session responds', () {
      expect(stateOf(state: ConversationState.responding), AIVoiceAgentState.thinking);
    });

    test('is thinking between turns while the session works on skills', () {
      expect(stateOf(state: const Working(['refund_decision'])), AIVoiceAgentState.thinking);
    });

    test('is listening between turns while the session listens', () {
      expect(stateOf(state: ConversationState.listening), AIVoiceAgentState.listening);
    });

    test('is idle between turns while the session rests', () {
      expect(stateOf(), AIVoiceAgentState.idle);
    });
  });
}
