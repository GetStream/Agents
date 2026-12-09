import 'package:test/test.dart';
import 'package:stream_agents_core/stream_agents_core.dart';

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

    test('assembles multi-turn replies in order and tracks generating state across lifecycle', () {
      // Between tool completion and next turn: still generating while connected.
      final betweenTurns = play(toolTurn, from: asked);
      expect(
        TurnMessage.messages(betweenTurns, userId: 'ada', isConnected: true).last.isGenerating,
        isTrue,
      );

      // While streaming the continuation turn: generating when connected, not when disconnected.
      final writing = play([...toolTurn, ...answerTurn], from: asked);
      expect(
        TurnMessage.messages(writing, userId: 'ada', isConnected: true).last.isGenerating,
        isTrue,
      );
      expect(
        TurnMessage.messages(writing, userId: 'ada', isConnected: false).last.isGenerating,
        isFalse,
      );

      // Complete reply merges both turns into one message with every step in order.
      final complete = play([...toolTurn, ...answerTurn, (3100, answered)], from: asked);
      final messages = TurnMessage.messages(complete, userId: 'ada', isConnected: true);
      expect(messages.map((message) => (message.isAgentReply, message.text)), [
        (false, 'Weather in Lisbon?'),
        (true, 'Let me look.\n\nSunny and 24°C.'),
      ]);
      final doneReply = messages.last;
      expect(doneReply.id, 't1');
      expect(doneReply.at, ms(10));
      expect(doneReply.isGenerating, isFalse);
      // Records compare their maps by identity, so each step is compared as a list.
      expect(doneReply.steps.map((step) => [step.type, step.payload]), [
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
      expect(doneReply.reasoning, {'r1': "They want Lisbon's weather.", 'r2': 'Sunny, 24.'});
      expect(doneReply.customData, isEmpty);

      // Asking over a reply mid-thought leaves it non-generating on its streaming round.
      final thinking = play([...toolTurn, ...answerTurn.take(2)], from: asked);
      final askedAgain = thinking.said('Never mind.', at: ms(4000));
      final interrupted = TurnMessage.messages(askedAgain, userId: 'ada', isConnected: true);
      expect(interrupted.map((message) => message.isGenerating), [false, false, false]);
      expect(
        interrupted[1].steps.last.payload['status'],
        'streaming',
        reason: 'the round it was left on',
      );
    });

    test('maps running, declined, failed, stopped, and unknown tool call step payloads', () {
      // Running call shows progress summary and omits duration_ms.
      final running = play(toolTurn.take(5).toList(), from: asked);
      expect(reply(running).steps.last.payload, {
        'id': 'call_1',
        'name': 'weather',
        'status': 'running',
        'display_title': 'Checking the weather',
        'summary': 'Reading the forecast',
      });

      // Declined call (rejected_at set) reports cancelled status, error summary, and duration.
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

      // Failed call reports failed status.
      final failed = play([
        ...toolTurn.take(4),
        (1700, callFrame('finished', 'failed', 200, extra: ',"error":"weather unreachable"')),
      ], from: asked);
      expect(reply(failed).steps.last.payload['status'], 'failed');

      // Stopped call (cancelled without rejected_at) omits summary.
      final stopped = play([
        ...toolTurn.take(4),
        (1700, callFrame('finished', 'cancelled', 200, extra: ',"error":"the reply was stopped"')),
      ], from: asked);
      expect(reply(stopped).steps.last.payload.containsKey('summary'), isFalse);

      // Unknown status is passed through verbatim.
      final paused = play([...toolTurn.take(4), (1700, callFrame('progress', 'paused', 200))]);
      expect(reply(paused).steps.last.payload['status'], 'paused');
    });

    test('carries latest UI card in customData and compares equality deeply', () {
      final withUi = play([
        (10, '{"type":"responding","turn_id":"t1"}'),
        (
          20,
          '{"type":"ui_completed","turn_id":"t1","format":"openui","mode":"replace",'
              r'"content":"root = Card([])"}',
        ),
      ], from: asked);
      expect(reply(withUi).customData, {
        'ai_ui': {'v': 1, 'format': 'openui', 'status': 'complete', 'content': 'root = Card([])'},
      });

      final running = play([
        ...toolTurn.take(4),
        (
          1700,
          '{"type":"ui_completed","turn_id":"t1","format":"openui","mode":"replace",'
              r'"content":"root = Card([])"}',
        ),
      ], from: asked);

      // Built twice from the same conversation with fresh maps compares equal with same hash.
      expect(reply(running), reply(running));
      expect(reply(running).hashCode, reply(running).hashCode);

      // Completing a tool call or changing the card produces an unequal message.
      final ran = play([(2000, callFrame('finished', 'success', 500))], from: running);
      expect(reply(ran), isNot(reply(running)));

      final recarded = play([
        (
          1800,
          '{"type":"ui_completed","turn_id":"t1","format":"openui","mode":"replace",'
              r'"content":"root = Card([Text(\"Sunny\")])"}',
        ),
      ], from: running);
      expect(reply(recarded), isNot(reply(running)));
    });
  });
}
