import 'package:test/test.dart';
import 'package:stream_agents/src/core/core.dart';

/// Frames exactly as `frameOf` in the router writes them.
AgentEvent frame(String json) => AgentEvent.tryParse(json)!;

void main() {
  group('TurnMessage', () {
    final start = DateTime.utc(2026, 11, 19, 9);
    DateTime ms(int milliseconds) => start.add(Duration(milliseconds: milliseconds));

    Conversation play(List<(int, String)> frames, {Conversation from = const Conversation()}) {
      var conversation = from;
      for (final (at, json) in frames) {
        conversation = conversation.apply(frame(json), at: ms(at));
      }
      return conversation;
    }

    /// `call_1`'s `tool_call.<phase>` frame on turn `t1`, as the router writes it.
    String callFrame(
      String phase,
      String status,
      int durationMs, {
      String progress = '',
      String extra = '',
    }) =>
        '{"type":"tool_call.$phase","tool_call_id":"call_1","tool":"weather","turn_id":"t1",'
        '"status":"$status","started_at":"2026-11-19T09:00:01.5Z","duration_ms":$durationMs,'
        '"display_title":"Checking the weather"'
        '${progress.isEmpty ? '' : ',"progress":"$progress"'}$extra}';

    TurnMessage reply(Conversation conversation) =>
        TurnMessage.messages(conversation, userId: 'ada', isConnected: true).last;

    // A question, and a reply that waits on a tool and carries on in a turn of its own.
    final asked = const Conversation().said('Weather in Lisbon?', at: ms(0));
    final toolTurn = [
      (10, '{"type":"responding","turn_id":"t1"}'),
      (1000, '{"type":"reasoning_delta","turn_id":"t1","text":"They want Lisbon\'s weather."}'),
      // As the router sends it: answered as waiting on its tool, which then runs.
      (
        1500,
        '{"pending_work":true,"type":"responded","turn_id":"t1","text":"Let me look.",'
            '"time_to_first_token_ms":90}',
      ),
      (1500, callFrame('started', 'in_progress', 0)),
      (1600, callFrame('progress', 'in_progress', 100, progress: 'Reading the forecast')),
      (2000, callFrame('finished', 'success', 500, progress: 'Reading the forecast')),
    ];
    final answerTurn = [
      (2200, '{"type":"responding","turn_id":"t2"}'),
      (2600, '{"type":"reasoning_delta","turn_id":"t2","text":"Sunny, 24."}'),
      (3000, '{"type":"response_delta","turn_id":"t2","text":"Sunny and 24°C."}'),
    ];
    const answered =
        '{"pending_work":false,"type":"responded","turn_id":"t2","text":"Sunny and 24°C.",'
        '"time_to_first_token_ms":90}';

    test('a reply is one message across its tools\' turns, with every step in order', () {
      final conversation = play([...toolTurn, ...answerTurn, (3100, answered)], from: asked);

      final messages = TurnMessage.messages(conversation, userId: 'ada', isConnected: true);

      expect(messages.map((message) => (message.isAgentReply, message.text)), [
        (false, 'Weather in Lisbon?'),
        (true, 'Let me look.\n\nSunny and 24°C.'),
      ]);
      final reply = messages.last;
      expect(reply.id, 't1');
      expect(reply.at, ms(10));
      expect(reply.isGenerating, isFalse);
      // Records compare their maps by identity, so each step is compared as a list.
      expect(reply.steps.map((step) => [step.type, step.payload]), [
        [
          'ai_reasoning',
          {'id': 'r1', 'status': 'completed', 'duration_ms': 1490},
        ],
        [
          'ai_tool_call',
          {
            'id': 'call_1',
            'name': 'weather',
            'status': 'completed',
            'display_title': 'Checking the weather',
            'duration_ms': 500,
          },
        ],
        // The second turn's round is its own r1, and the reply's r2.
        [
          'ai_reasoning',
          {'id': 'r2', 'status': 'completed', 'duration_ms': 800},
        ],
      ]);
      expect(reply.reasoning, {'r1': "They want Lisbon's weather.", 'r2': 'Sunny, 24.'});
      expect(reply.customData, isEmpty);
    });

    test('the latest reply is being written while the socket carries it', () {
      final writing = play([...toolTurn, ...answerTurn], from: asked);

      expect(
        TurnMessage.messages(writing, userId: 'ada', isConnected: true).last.isGenerating,
        isTrue,
      );
    });

    test('a reply whose tools are done is still being written until its next turn is', () {
      final betweenTurns = play(toolTurn, from: asked);

      expect(
        TurnMessage.messages(betweenTurns, userId: 'ada', isConnected: true).last.isGenerating,
        isTrue,
      );
    });

    test('a reply is not being written once the socket is gone', () {
      final writing = play([...toolTurn, ...answerTurn], from: asked);

      expect(
        TurnMessage.messages(writing, userId: 'ada', isConnected: false).last.isGenerating,
        isFalse,
      );
    });

    test('a reply asked over mid-thought is left as it was, no longer being written', () {
      final thinking = play([...toolTurn, ...answerTurn.take(2)], from: asked);
      final askedAgain = thinking.said('Never mind.', at: ms(4000));

      final messages = TurnMessage.messages(askedAgain, userId: 'ada', isConnected: true);

      expect(messages.map((message) => message.isGenerating), [false, false, false]);
      expect(
        messages[1].steps.last.payload['status'],
        'streaming',
        reason: 'the round it was left on',
      );
    });

    test('a message built again unchanged is equal', () {
      final running = play([
        ...toolTurn.take(4),
        (
          1700,
          '{"type":"ui_completed","turn_id":"t1","format":"openui","mode":"replace",'
              r'"content":"root = Card([])"}',
        ),
      ], from: asked);

      // Built twice from the same conversation, with maps that are not the same objects.
      expect(reply(running), reply(running));
      expect(reply(running).hashCode, reply(running).hashCode);
    });

    test('a message whose call completed is not equal to the one before', () {
      final running = play([
        ...toolTurn.take(4),
        (
          1700,
          '{"type":"ui_completed","turn_id":"t1","format":"openui","mode":"replace",'
              r'"content":"root = Card([])"}',
        ),
      ], from: asked);

      final ran = play([(2000, callFrame('finished', 'success', 500))], from: running);
      expect(reply(ran), isNot(reply(running)));
    });

    test('a message whose card changed is not equal to the one before', () {
      final running = play([
        ...toolTurn.take(4),
        (
          1700,
          '{"type":"ui_completed","turn_id":"t1","format":"openui","mode":"replace",'
              r'"content":"root = Card([])"}',
        ),
      ], from: asked);

      final recarded = play([
        (
          1800,
          '{"type":"ui_completed","turn_id":"t1","format":"openui","mode":"replace",'
              r'"content":"root = Card([Text(\"Sunny\")])"}',
        ),
      ], from: running);
      expect(reply(recarded), isNot(reply(running)));
    });

    test("a running call's step says how it is going, and nothing of how long", () {
      final running = play(toolTurn.take(5).toList(), from: asked);

      expect(reply(running).steps.last.payload, {
        'id': 'call_1',
        'name': 'weather',
        'status': 'running',
        'display_title': 'Checking the weather',
        'summary': 'Reading the forecast',
      });
    });

    test("a declined call's step says why it did not run", () {
      final declined = play([
        ...toolTurn.take(4),
        (
          1700,
          callFrame(
            'finished',
            'cancelled',
            200,
            extra: ',"rejected_at":"2026-11-19T09:00:01.7Z","error":"Not allowed in time"',
          ),
        ),
      ], from: asked);

      expect(reply(declined).steps.last.payload, {
        'id': 'call_1',
        'name': 'weather',
        'status': 'cancelled',
        'display_title': 'Checking the weather',
        'summary': 'Not allowed in time',
        'duration_ms': 200,
      });
    });

    test("a failed call's step shows it as failed", () {
      final failed = play([
        ...toolTurn.take(4),
        (1700, callFrame('finished', 'failed', 200, extra: ',"error":"weather unreachable"')),
      ], from: asked);

      expect(reply(failed).steps.last.payload['status'], 'failed');
    });

    test("a call stopped rather than declined says nothing of why on its step", () {
      final stopped = play([
        ...toolTurn.take(4),
        (1700, callFrame('finished', 'cancelled', 200, extra: ',"error":"the reply was stopped"')),
      ], from: asked);

      expect(reply(stopped).steps.last.payload.containsKey('summary'), isFalse);
    });

    test('a call status this SDK does not know is passed on as it came', () {
      final paused = play([...toolTurn.take(4), (1700, callFrame('progress', 'paused', 200))]);

      expect(reply(paused).steps.last.payload['status'], 'paused');
    });

    test('a reply with UI carries its latest card as a kept one does', () {
      final conversation = play([
        (10, '{"type":"responding","turn_id":"t1"}'),
        (
          20,
          '{"type":"ui_completed","turn_id":"t1","format":"openui","mode":"replace",'
              r'"content":"root = Card([])"}',
        ),
      ], from: asked);

      final reply = TurnMessage.messages(conversation, userId: 'ada', isConnected: true).last;

      expect(reply.customData, {
        'ai_ui': {'v': 1, 'format': 'openui', 'status': 'complete', 'content': 'root = Card([])'},
      });
    });
  });
}
