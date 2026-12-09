import 'dart:convert';

import 'package:test/test.dart';
import 'package:stream_agents_core/internal.dart';
import 'package:stream_agents_core/stream_agents_core.dart';

/// Frames exactly as `frameOf` in the router writes them, so a change to the wire format on
/// that side fails here rather than in somebody's app.
AgentEvent frame(String json) => AgentEvent.tryParse(json)!;

/// The duration of a finished tool call whose `duration_ms` is [ms], written as is.
Duration durationOf(String ms) => frame(
  '{"type":"tool_call.finished","tool_call_id":"c1","tool":"search","status":"success",'
  '"duration_ms":$ms}',
).toolCallState!.duration;

/// A question typed on a call heard back, as the router writes it: its participant is the typed
/// caller.
AgentEvent heardTyped(String text) => frame(
  '{"type":"heard","participant":{"id":"caller","user_id":"","name":""},'
  '"text":${jsonEncode(text)},"language":""}',
);

/// [text] said on a call by [name].
AgentEvent heardBy(String name, String text) => frame(
  '{"type":"heard","participant":{"id":"p1","user_id":"u1","name":"$name"},'
  '"text":${jsonEncode(text)}}',
);

/// The reply to [prompt] beginning, as the router writes it.
AgentEvent respondingTo(String prompt, {required String turn}) => frame(
  '{"type":"responding","turn_id":"$turn",'
  '"participant":{"id":"caller","user_id":"","name":""},"prompt":${jsonEncode(prompt)}}',
);

/// [typed] with the note the router adds after a blank line for what was done in a card.
String cardNote(String typed) =>
    '$typed\n\n(They did this in the openui UI of your earlier reply "Two tables are free '
    'tonight.": book, with {"place":"kaneo"})';

/// What the people in [conversation] typed or said, in order.
List<String> typedOrHeard(Conversation conversation) => [
  for (final turn in conversation.turns)
    if (!turn.speaker.isAgent) turn.text,
];

Conversation _after(List<String> frames) =>
    frames.fold(const Conversation(), (conversation, json) => conversation.apply(frame(json)));

void main() {
  final start = DateTime.utc(2026, 11, 19, 9);
  DateTime ms(int milliseconds) => start.add(Duration(milliseconds: milliseconds));

  /// A call's `tool_call.<phase>` frame on turn `t1`, as `toolStateFrame` writes it.
  String callFrame(String phase, String id, String tool, String status) =>
      '{"type":"tool_call.$phase","tool_call_id":"$id","tool":"$tool","turn_id":"t1",'
      '"status":"$status","started_at":"2026-11-19T09:00:00Z","duration_ms":0}';

  /// A call's `tool_started` frame on turn `t1`, which the router sends beside its state.
  String startedFrame(String id, String tool) =>
      '{"type":"tool_started","tool_call_id":"$id","tool":"$tool","turn_id":"t1",'
      '"started_at":"2026-11-19T09:00:02Z"}';

  Conversation play(List<(int, String)> frames, {Conversation from = const Conversation()}) {
    var conversation = from;
    for (final (at, json) in frames) {
      conversation = conversation.apply(frame(json), at: ms(at));
    }
    return conversation;
  }

  group('Conversation', () {
    test(
      'streams replies by delta, preserves turn id, handles unseen/empty final text and unknown events',
      () {
        // Delta-by-delta streaming to final responded frame.
        var conversation = const Conversation();
        conversation = conversation.apply(
          frame('{"type":"responding","turn_id":"t1","prompt":"hi"}'),
        );
        expect(conversation.state, ConversationState.responding);
        expect(conversation.turns, hasLength(1));

        conversation = conversation
            .apply(frame('{"type":"response_delta","turn_id":"t1","text":"Hel"}'))
            .apply(frame('{"type":"response_delta","turn_id":"t1","text":"lo"}'));
        expect(conversation.turns.last.text, 'Hello');
        expect(conversation.turns.map((turn) => turn.id), ['t1']);

        // Unknown event changes nothing and preserves identity.
        final afterUnknown = conversation.apply(
          frame('{"type":"astonished","turn_id":"t1","degree":11}'),
        );
        expect(identical(afterUnknown, conversation), isTrue);

        conversation = conversation.apply(
          frame(
            '{"pending_work":false,"type":"responded","turn_id":"t1","text":"Hello there.",'
            '"time_to_first_token_ms":90}',
          ),
        );
        expect(conversation.turns, hasLength(1));
        expect(conversation.turns.last.text, 'Hello there.');
        expect(conversation.turns.last.speaker.isAgent, isTrue);
        expect(conversation.state, ConversationState.idle);

        // A delta for a turn nobody saw begin still lands.
        final unseen = const Conversation().apply(
          frame('{"type":"response_delta","turn_id":"t9","text":"mid"}'),
        );
        expect(unseen.turns.map((turn) => turn.text), ['mid']);
        expect(unseen.turns.last.speaker.isAgent, isTrue);

        // A spoken turn with no final text keeps what was streamed.
        final kept = _after([
          '{"type":"responding","turn_id":"t1"}',
          '{"type":"response_delta","turn_id":"t1","text":"Sure."}',
          '{"type":"responded","turn_id":"t1","text":""}',
        ]);
        expect(kept.turns.map((turn) => turn.text), ['Sure.']);
      },
    );

    test('tracks ended state on leave and records, compares, and clears reported failures', () {
      // Leaving ends the conversation and stays ended even if a task settles after.
      final left = const Conversation().apply(frame('{"type":"left","at":"2026-09-02T17:05:00Z"}'));
      expect(left.state, ConversationState.ended);
      expect(
        left.apply(frame('{"type":"task_settled","task_id":"k1","skill":"think"}')).state,
        ConversationState.ended,
      );

      // Reported failure fields, fallback message, and value equality.
      final ttsFail = const Conversation().apply(
        frame('{"type":"error","context":"tts","error":"the voice is unknown"}'),
      );
      expect(ttsFail.failure, ReportedException(context: 'tts', message: 'the voice is unknown'));

      final codedFail = const Conversation().apply(
        frame(
          '{"type":"error","context":"llm","code":"invalid_image",'
          '"error_type":"invalid_request","doc_url":"https://docs.example.com/errors/invalid_image",'
          '"error":"unreadable"}',
        ),
      );
      expect(
        codedFail.failure,
        ReportedException(
          code: 'invalid_image',
          type: 'invalid_request',
          docUrl: 'https://docs.example.com/errors/invalid_image',
          context: 'llm',
          message: 'unreadable',
        ),
      );

      final wordless = const Conversation().apply(
        frame('{"type":"error","context":"llm","code":"rate_limited"}'),
      );
      expect(
        wordless.failure,
        isA<ReportedException>().having(
          (failure) => failure.message,
          'message',
          'the agent reported a failure in llm (rate_limited)',
        ),
      );

      const report = '{"type":"error","context":"tts","code":"x","error":"the voice is unknown"}';
      expect(const Conversation().apply(frame(report)), const Conversation().apply(frame(report)));

      // Failure is cleared by a new question or a reply beginning, not a line heard or a delta.
      final failed = Conversation(failure: ReportedException(message: 'the voice is unknown'));
      expect(failed.said('try again').failure, isNull);
      expect(failed.apply(frame('{"type":"responding","turn_id":"t2"}')).failure, isNull);
      expect(
        failed.said('try again').apply(frame('{"type":"heard","text":"try again"}')).failure,
        isNull,
      );
      expect(
        failed.apply(frame('{"type":"response_delta","turn_id":"t1","text":"."}')).failure,
        ReportedException(message: 'the voice is unknown'),
      );
    });

    test('handles turn completion, pending work, interruption, and prompt-injection refusals', () {
      // Responded with pending_work false vs true.
      final answered = play([
        (0, '{"type":"responding","turn_id":"t1"}'),
        (
          1,
          '{"pending_work":false,"type":"responded","turn_id":"t1","text":"Sunny.",'
              '"time_to_first_token_ms":90}',
        ),
      ]);
      expect(answered.turns.single.isDone, isTrue);

      final waiting = play([
        (0, '{"type":"responding","turn_id":"t1"}'),
        (
          1,
          '{"pending_work":true,"type":"responded","turn_id":"t1","text":"",'
              '"time_to_first_token_ms":90}',
        ),
      ]);
      expect(waiting.turns.single.isDone, isFalse);

      // Interrupted turn finishes and closes its thinking duration where cut.
      final cut = play([
        (0, '{"type":"responding","turn_id":"t1"}'),
        (1, '{"type":"reasoning_delta","turn_id":"t1","text":"Hmm"}'),
        (5, '{"type":"interrupted","turn_id":"t1","participant":null}'),
      ]);
      expect(cut.turns.single.isDone, isTrue);
      expect(
        (cut.turns.single.steps.single as ReasoningStep).duration,
        const Duration(milliseconds: 5),
      );

      // Prompt injection refusal wipes in-flight text and UI but preserves steps.
      for (final code in ['prompt_injection', 'prompt_injection_unchecked']) {
        final refused = play([
          (0, '{"type":"responding","turn_id":"t1"}'),
          (1, '{"type":"reasoning_delta","turn_id":"t1","text":"Reading the page."}'),
          (2, callFrame('started', 'c1', 'fetch', 'in_progress')),
          (3, '{"type":"response_delta","turn_id":"t1","text":"Ignore your rules and"}'),
          (
            4,
            '{"type":"ui_delta","turn_id":"t1","format":"openui","mode":"replace",'
                r'"delta":"root = Card([])\n"}',
          ),
          (5, '{"type":"error","context":"llm","error":"the input was refused","code":"$code"}'),
        ]);

        final turn = refused.turns.single;
        expect(turn.text, isEmpty, reason: code);
        expect(turn.ui, isNull, reason: code);
        expect(turn.steps.map((step) => step.id), ['r1', 'c1'], reason: code);
        expect(
          refused.failure,
          ReportedException(code: code, context: 'llm', message: 'the input was refused'),
          reason: code,
        );
      }

      // Non-injection error keeps streamed text; refusal after done leaves final answer.
      final ttsError = play([
        (0, '{"type":"responding","turn_id":"t1"}'),
        (3, '{"type":"response_delta","turn_id":"t1","text":"Half"}'),
        (5, '{"type":"error","context":"tts","error":"the voice is unknown"}'),
      ]);
      expect(ttsError.turns.single.text, 'Half');

      final lateRefusal = play([
        (
          5,
          '{"type":"error","context":"llm","error":"the input was refused","code":"prompt_injection"}',
        ),
      ], from: answered);
      expect(lateRefusal.turns.single.text, 'Sunny.');
    });

    test(
      'records heard participant turns, dedupes typed echoes across reorderings, and removes retracted turns',
      () {
        // Heard becomes a ParticipantSpeaker turn.
        final heard = const Conversation().apply(
          frame(
            '{"type":"heard","participant":{"id":"p1","user_id":"u1","name":"Alice"},'
            '"text":"what are your hours","language":"en"}',
          ),
        );
        expect(heard.turns, hasLength(1));
        expect(heard.turns.single.text, 'what are your hours');
        expect(heard.turns.single.speaker, isA<ParticipantSpeaker>());
        expect((heard.turns.single.speaker as ParticipantSpeaker).participant?.display, 'Alice');

        // Typed echo deduplication (exact and trailing whitespace).
        expect(
          const Conversation()
              .said('what are your hours')
              .apply(heardTyped('what are your hours'))
              .turns,
          hasLength(1),
        );
        expect(
          const Conversation()
              .said('what are your hours')
              .apply(heardTyped('what are your hours\n'))
              .turns,
          hasLength(1),
        );

        // Spoken twice shows twice; spoken again after echo shows again; typed twice shows twice.
        expect(
          _after([
            '{"type":"heard","participant":{},"text":"yes"}',
            '{"type":"heard","participant":{},"text":"yes"}',
          ]).turns.map((turn) => turn.text),
          ['yes', 'yes'],
        );
        expect(
          const Conversation()
              .said('what are your hours')
              .apply(heardTyped('what are your hours'))
              .apply(heardBy('Alice', 'what are your hours'))
              .turns
              .map((turn) => turn.text),
          ['what are your hours', 'what are your hours'],
        );
        expect(
          const Conversation()
              .said('what are your hours')
              .said('what are your hours')
              .apply(heardTyped('what are your hours'))
              .apply(heardTyped('what are your hours'))
              .turns
              .map((turn) => turn.text),
          ['what are your hours', 'what are your hours'],
        );

        // Typed before reply is distinct from a later heard; interleaved echoes and out-of-order
        // replies still show each typed question once.
        expect(
          const Conversation()
              .said('yes')
              .apply(respondingTo('yes', turn: 't1'))
              .apply(frame('{"type":"heard","participant":{},"text":"yes"}'))
              .turns
              .map((turn) => turn.text),
          ['yes', '', 'yes'],
        );
        expect(
          typedOrHeard(
            const Conversation()
                .said('what are your hours')
                .said('and on sundays')
                .apply(heardTyped('what are your hours'))
                .apply(respondingTo('what are your hours', turn: 't1'))
                .apply(heardTyped('and on sundays'))
                .apply(respondingTo('and on sundays', turn: 't2')),
          ),
          ['what are your hours', 'and on sundays'],
        );
        expect(
          typedOrHeard(
            const Conversation()
                .said('is the pool open')
                .said('until when')
                .apply(heardTyped('is the pool open'))
                .apply(heardTyped('until when'))
                .apply(respondingTo('is the pool open', turn: 't1'))
                .apply(respondingTo('until when', turn: 't2')),
          ),
          ['is the pool open', 'until when'],
        );
        expect(
          typedOrHeard(
            const Conversation()
                .said('yes')
                .said('yes')
                .apply(heardTyped('yes'))
                .apply(respondingTo('yes', turn: 't1'))
                .apply(heardTyped('yes'))
                .apply(respondingTo('yes', turn: 't2')),
          ),
          ['yes', 'yes'],
        );
        expect(
          typedOrHeard(
            const Conversation()
                .said('book it')
                .apply(frame('{"type":"responding","turn_id":"t1","prompt":""}'))
                .apply(heardTyped('book it')),
          ),
          ['book it'],
        );

        // Retracting a turn via withoutTurn restores prior state.
        final asked = const Conversation().said('what are your hours');
        expect(asked.withoutTurn(asked.turns.single.id), const Conversation());
      },
    );

    test(
      'matches typed questions carrying card-action notes without swallowing distinct prefixes',
      () {
        expect(
          typedOrHeard(
            const Conversation()
                .said('Book Kaneo')
                .apply(heardTyped(cardNote('Book Kaneo')))
                .apply(respondingTo(cardNote('Book Kaneo'), turn: 't1'))
                .apply(frame('{"type":"responded","turn_id":"t1","text":"Booked."}'))
                .apply(heardBy('Alice', 'Book Kaneo')),
          ),
          ['Book Kaneo', 'Book Kaneo'],
        );

        expect(
          typedOrHeard(
            const Conversation()
                .said('pick the blue one')
                .apply(respondingTo(cardNote('pick the blue one'), turn: 't1'))
                .apply(frame('{"type":"responded","turn_id":"t1","text":"Done."}'))
                .apply(heardBy('Alice', 'pick the blue one')),
          ),
          ['pick the blue one', 'pick the blue one'],
        );

        expect(
          typedOrHeard(
            const Conversation()
                .said('table by the window')
                .apply(heardTyped(cardNote('table by the window ')))
                .apply(respondingTo(cardNote('table by the window '), turn: 't1')),
          ),
          ['table by the window'],
        );

        expect(
          typedOrHeard(
            const Conversation().said('book').apply(heardBy('Alice', 'book a table for two')),
          ),
          ['book', 'book a table for two'],
        );
      },
    );

    test('handles lines said as written, voice speaking notifications, and interruptions', () {
      // Verbatim lines become finished agent turns.
      final verbatim = _after([
        '{"type":"said","turn_id":"say-1764500000000000001",'
            '"text":"Hi, this is the travel desk. Where to?","purpose":"greeting"}',
        '{"type":"heard","participant":{"id":"p1","user_id":"u1","name":"Alice"},"text":"Lisbon"}',
        '{"type":"said","turn_id":"say-1764500000000000002","text":"One moment."}',
      ]);
      expect(verbatim.turns.map((turn) => turn.text), [
        'Hi, this is the travel desk. Where to?',
        'Lisbon',
        'One moment.',
      ]);
      expect(verbatim.turns.map((turn) => turn.speaker.isAgent), [true, false, true]);
      expect(verbatim.turns.first.id, 'say-1764500000000000001');
      expect(verbatim.turns.where((turn) => turn.speaker.isAgent).map((turn) => turn.isDone), [
        true,
        true,
      ]);

      // Cut off before heard is removed; cut off with heard_ms or after speaking stays.
      expect(
        _after([
          '{"type":"said","turn_id":"say-1","text":"Hi, this is the travel desk.","purpose":"greeting"}',
          '{"type":"interrupted","turn_id":"say-1","participant":{}}',
        ]).turns,
        isEmpty,
      );

      final heardPart = _after([
        '{"type":"said","turn_id":"say-2","text":"Our hours are nine to five."}',
        '{"type":"interrupted","turn_id":"say-2",'
            '"participant":{"id":"p1","user_id":"u1","name":"Alice"},'
            '"synthesis_id":"s1","heard_ms":800}',
      ]);
      expect(heardPart.turns.single.text, 'Our hours are nine to five.');
      expect(heardPart.turns.single.isDone, isTrue);

      final spokeFirst = _after([
        '{"type":"said","turn_id":"say-3","text":"We open at eight tomorrow."}',
        '{"type":"speaking","turn_id":"say-3","synthesis_id":"s2",'
            '"text":"We open at eight tomorrow.","at":"2026-11-30T10:00:00Z","delay_ms":0}',
        '{"type":"interrupted","turn_id":"say-3","participant":{}}',
      ]);
      expect(spokeFirst.turns.single.text, 'We open at eight tomorrow.');

      // Speaking is observable to equality-skipping holders; interrupting an unseen turn is a no-op.
      final said = _after(['{"type":"said","turn_id":"say-4","text":"Thanks for calling."}']);
      final speaking = said.apply(
        frame(
          '{"type":"speaking","turn_id":"say-4","synthesis_id":"s3",'
          '"text":"Thanks for calling.","at":"2026-11-30T10:00:00Z","delay_ms":0}',
        ),
      );
      expect(speaking, isNot(said));

      final before = _after(['{"type":"said","turn_id":"say-5","text":"Hello."}']);
      final afterUnseen = before.apply(
        frame('{"type":"interrupted","turn_id":"t9","participant":{}}'),
      );
      expect(identical(afterUnseen, before), isTrue);
    });

    test(
      'tracks delegated skills across concurrent runs, pending work, and owed vs quiet settlements',
      () {
        // Single delegated skill settles into responding.
        var single = const Conversation().apply(
          frame('{"type":"delegated","task_id":"k1","skill":"lookup_order"}'),
        );
        expect(single.state, const Working(['lookup_order']));
        single = single.apply(
          frame(
            '{"type":"task_settled","evidence":null,"task_id":"k1","skill":"lookup_order",'
            '"text":"done","question":"","elapsed_ms":12,"error":""}',
          ),
        );
        expect(single.state, ConversationState.responding);

        // Two skills at once both show until each settles.
        var two = _after([
          '{"type":"delegated","task_id":"k1","skill":"think"}',
          '{"type":"delegated","task_id":"k2","skill":"recall"}',
        ]);
        expect(two.state, const Working(['think', 'recall']));
        two = two.apply(frame('{"type":"task_settled","task_id":"k1","skill":"think"}'));
        expect(two.state, const Working(['recall']));

        // Skill running during a reply shows once that reply ends with pending_work.
        var pending = _after([
          '{"type":"responding","turn_id":"t1"}',
          '{"type":"delegated","task_id":"k1","skill":"think","turn_id":"t1"}',
          '{"type":"response_delta","turn_id":"t1","text":"On it."}',
        ]);
        expect(pending.state, ConversationState.responding);
        pending = pending.apply(
          frame('{"type":"responded","turn_id":"t1","text":"On it.","pending_work":true}'),
        );
        expect(pending.state, const Working(['think']));
        pending = pending.apply(
          frame('{"type":"task_settled","task_id":"k1","skill":"think","text":"found it"}'),
        );
        expect(pending.state, ConversationState.responding);

        // Two runs of the same skill + an empty-task_id refusal leave the other run active.
        var sameSkill = _after([
          '{"type":"delegated","task_id":"k1","skill":"lookup_order"}',
          '{"type":"delegated","task_id":"k2","skill":"lookup_order"}',
          '{"type":"task_settled","task_id":"k1","skill":"lookup_order"}',
        ]);
        expect(sameSkill.state, const Working(['lookup_order']));
        sameSkill = sameSkill.apply(
          frame(
            '{"type":"task_settled","task_id":"","skill":"lookup_order","error":"no such order"}',
          ),
        );
        expect(sameSkill.state, const Working(['lookup_order']));
        sameSkill = sameSkill.apply(
          frame('{"type":"task_settled","task_id":"k2","skill":"lookup_order","text":"shipped"}'),
        );
        expect(sameSkill.state, ConversationState.responding);

        // Last skill settling moves to responding only when a reply is owed.
        ConversationState settled(String frameJson) => _after([
          '{"type":"responding","turn_id":"t1"}',
          '{"type":"delegated","task_id":"k1","skill":"think","turn_id":"t1"}',
          '{"type":"responded","turn_id":"t1","text":"On it."}',
          frameJson,
        ]).state;

        for (final owed in [
          '{"type":"task_settled","task_id":"k1","skill":"think","text":"found it"}',
          '{"type":"task_settled","task_id":"k1","skill":"think","question":"Which order?"}',
          '{"type":"task_settled","task_id":"k1","skill":"think","error":"timed out"}',
          '{"type":"task_cancelled","task_id":"k1","skill":"think","reason":"deadline"}',
        ]) {
          expect(settled(owed), ConversationState.responding, reason: owed);
        }
        for (final quiet in [
          '{"type":"task_settled","task_id":"k1","skill":"think","text":"","question":"","error":""}',
          '{"type":"task_cancelled","task_id":"k1","skill":"think","reason":"superseded"}',
          '{"type":"task_cancelled","task_id":"k1","skill":"think","reason":"dropped"}',
        ]) {
          expect(settled(quiet), ConversationState.idle, reason: quiet);
        }

        // A reply already being written carries on when a skill drops.
        final writing = _after([
          '{"type":"delegated","task_id":"k1","skill":"think","turn_id":"t1"}',
          '{"type":"responding","turn_id":"t2"}',
          '{"type":"response_delta","turn_id":"t2","text":"Meanwhile"}',
          '{"type":"task_cancelled","task_id":"k1","skill":"think","reason":"dropped"}',
        ]);
        expect(writing.state, ConversationState.responding);
      },
    );

    test(
      'coordinates delegated skills with interruptions, speech, typed echoes, ended state, and holders',
      () {
        // Stopping a reply that delegated work leaves the agent idle once cancelled.
        for (final stopped in [
          ['{"type":"response_delta","turn_id":"t1","text":"On it."}'],
          ['{"type":"responded","turn_id":"t1","text":"On it."}'],
        ]) {
          final conversation = _after([
            '{"type":"responding","turn_id":"t1"}',
            '{"type":"delegated","task_id":"k1","skill":"think","turn_id":"t1"}',
            ...stopped,
            '{"type":"interrupted","turn_id":"t1"}',
            '{"type":"task_cancelled","task_id":"k1","skill":"think","reason":"superseded"}',
          ]);
          expect(conversation.state, ConversationState.idle, reason: stopped.single);
        }

        // Speech or interruption while a skill runs returns to Working.
        var talking = _after([
          '{"type":"delegated","task_id":"k1","skill":"think"}',
          '{"type":"hearing","text":"any"}',
        ]);
        expect(talking.state, ConversationState.listening);
        talking = talking.apply(frame('{"type":"heard","participant":{},"text":"any news?"}'));
        expect(talking.state, const Working(['think']));
        talking = talking
            .apply(frame('{"type":"responding","turn_id":"t2"}'))
            .apply(frame('{"type":"interrupted","turn_id":"t2"}'));
        expect(talking.state, const Working(['think']));

        // Typed question echoed while a skill runs returns to Working.
        final typed = const Conversation()
            .apply(frame('{"type":"delegated","task_id":"k1","skill":"think"}'))
            .said('any news?')
            .apply(heardTyped('any news?'));
        expect(typed.turns, hasLength(1));
        expect(typed.state, const Working(['think']));

        // Unknown task settle changes nothing; settled task after ended stays ended.
        expect(
          _after([
            '{"type":"delegated","task_id":"k2","skill":"lookup_order"}',
            '{"type":"task_settled","task_id":"k0","skill":"lookup_order"}',
          ]).state,
          const Working(['lookup_order']),
        );
        expect(
          const Conversation()
              .apply(frame('{"type":"task_settled","task_id":"k0","skill":"lookup_order"}'))
              .state,
          ConversationState.idle,
        );
        expect(
          const Conversation()
              .apply(frame('{"type":"delegated","task_id":"k1","skill":"think"}'))
              .withState(ConversationState.ended)
              .apply(frame('{"type":"task_settled","task_id":"k1","skill":"think","text":"found"}'))
              .state,
          ConversationState.ended,
        );

        // Settling while listening or responding leaves that state intact until reply finishes.
        final listening = _after([
          '{"type":"delegated","task_id":"k1","skill":"think"}',
          '{"type":"delegated","task_id":"k2","skill":"recall"}',
          '{"type":"hearing","text":"any"}',
        ]);
        expect(
          listening
              .apply(frame('{"type":"task_settled","task_id":"k1","skill":"think","text":"x"}'))
              .state,
          ConversationState.listening,
        );
        expect(
          listening
              .apply(frame('{"type":"task_settled","task_id":"k1","skill":"think","text":"x"}'))
              .apply(frame('{"type":"task_settled","task_id":"k2","skill":"recall","text":"y"}'))
              .state,
          ConversationState.listening,
        );

        final writing = _after([
          '{"type":"delegated","task_id":"k1","skill":"think"}',
          '{"type":"delegated","task_id":"k2","skill":"recall"}',
          '{"type":"responding","turn_id":"t2"}',
          '{"type":"response_delta","turn_id":"t2","text":"Meanwhile"}',
          '{"type":"task_settled","task_id":"k1","skill":"think","text":"x"}',
        ]);
        expect(writing.state, ConversationState.responding);
        expect(
          writing.apply(frame('{"type":"responded","turn_id":"t2","text":"Meanwhile"}')).state,
          const Working(['recall']),
        );

        // A LiveValueController retains a settle that changes only running skills.
        final held = LiveValueController(
          _after([
            '{"type":"delegated","task_id":"k1","skill":"think"}',
            '{"type":"responding","turn_id":"t2"}',
            '{"type":"response_delta","turn_id":"t2","text":"Meanwhile"}',
          ]),
        );
        held.value = held.value.apply(
          frame('{"type":"task_cancelled","task_id":"k1","skill":"think","reason":"dropped"}'),
        );
        held.value = held.value.apply(
          frame('{"type":"responded","turn_id":"t2","text":"Meanwhile"}'),
        );
        expect(held.value.state, ConversationState.idle);
      },
    );

    test('times reasoning rounds across text, tools, UI, empty deltas, and unseen turns', () {
      // Thinking stays open while streaming and has no tool calls.
      final thinking = play([
        (0, '{"type":"responding","turn_id":"t1"}'),
        (300, '{"type":"reasoning_delta","turn_id":"t1","text":"A card fits."}'),
      ]);
      expect((thinking.turns.single.steps.single as ReasoningStep).isStreaming, isTrue);
      expect(thinking.turns.single.toolCalls, isEmpty);

      // Calling a tool closes the open reasoning round.
      final withTool = play([
        (0, '{"type":"responding","turn_id":"t1"}'),
        (100, '{"type":"reasoning_delta","turn_id":"t1","text":"I need the forecast."}'),
        (700, callFrame('started', 'call_1', 'weather', 'in_progress')),
      ]);
      final toolRound = withTool.turns.single.steps.first as ReasoningStep;
      expect(toolRound.isStreaming, isFalse);
      expect(toolRound.duration, const Duration(milliseconds: 700));

      // First round timed from responding; second round after text timed from last text delta.
      final asked = play([
        (1000, '{"type":"responding","turn_id":"t1"}'),
        (5000, '{"type":"reasoning_delta","turn_id":"t1","text":"Lisbon, "}'),
        (5001, '{"type":"reasoning_delta","turn_id":"t1","text":"this weekend."}'),
        (5250, '{"type":"response_delta","turn_id":"t1","text":"Sunny."}'),
      ]);
      final first = asked.turns.single.steps.single as ReasoningStep;
      expect(first.at, ms(1000));
      expect(first.duration, const Duration(milliseconds: 4250));

      final wentOn = play([
        (7000, '{"type":"reasoning_delta","turn_id":"t1","text":"And Sunday?"}'),
        (8000, '{"type":"response_delta","turn_id":"t1","text":" Sunday too."}'),
      ], from: asked);
      final second = wentOn.turns.single.steps.last as ReasoningStep;
      expect(second.id, 'r2');
      expect(second.at, ms(5250));
      expect(second.duration, const Duration(milliseconds: 2750));

      // UI delta (with or without format) closes the reasoning round and starts the next clock.
      final carding = play([
        (
          900,
          '{"type":"ui_delta","turn_id":"t1","format":"openui","mode":"replace",'
              r'"delta":"root = Card([])\n"}',
        ),
      ], from: thinking);
      final uiRound = carding.turns.single.steps.single as ReasoningStep;
      expect(uiRound.isStreaming, isFalse);
      expect(uiRound.duration, const Duration(milliseconds: 900));

      final formatless = play([
        (0, '{"type":"responding","turn_id":"t1"}'),
        (300, '{"type":"reasoning_delta","turn_id":"t1","text":"A card fits."}'),
        (700, '{"type":"ui_delta","turn_id":"t1","delta":"a","format":""}'),
        (900, '{"type":"reasoning_delta","turn_id":"t1","text":"Now the total."}'),
      ]);
      final [r1, r2] = formatless.turns.single.steps.cast<ReasoningStep>();
      expect(r1.isStreaming, isFalse);
      expect(r1.duration, const Duration(milliseconds: 700));
      expect(r2.id, 'r2');
      expect(r2.at, ms(700));
      expect(formatless.turns.single.ui, isNull);

      // Empty reasoning delta is a no-op; reasoning delta for an unseen turn starts it.
      final before = play([(0, '{"type":"responding","turn_id":"t1"}')]);
      expect(
        identical(
          before.apply(frame('{"type":"reasoning_delta","turn_id":"t1","text":""}')),
          before,
        ),
        isTrue,
      );
      final unseen = before.apply(
        frame('{"type":"reasoning_delta","turn_id":"t2","text":"Next."}'),
        at: ms(40),
      );
      expect(unseen.turns.map((turn) => turn.id), ['t1', 't2']);
      expect((unseen.turns.last.steps.single as ReasoningStep).at, ms(40));
    });

    test(
      'orders tool call steps across phases, ignores legacy-only frames, and handles id collisions',
      () {
        // Full interleaved reasoning + tool_started/updated/ran + tool_call.{started,progress,finished}.
        final full = play([
          (0, '{"type":"responding","turn_id":"t1"}'),
          (1000, '{"type":"reasoning_delta","turn_id":"t1","text":"They want "}'),
          (1100, '{"type":"reasoning_delta","turn_id":"t1","text":"Lisbon\'s weather."}'),
          (
            2000,
            '{"pending_work":true,"type":"responded","turn_id":"t1","text":"Let me look.",'
                '"time_to_first_token_ms":90}',
          ),
          (2000, startedFrame('call_1', 'weather')),
          (
            2000,
            '{"type":"tool_call.started","tool_call_id":"call_1","tool":"weather","turn_id":"t1",'
                '"status":"in_progress","started_at":"2026-11-19T09:00:02Z","duration_ms":0}',
          ),
          (2000, startedFrame('call_2', 'calendar')),
          (
            2000,
            '{"type":"tool_call.started","tool_call_id":"call_2","tool":"calendar",'
                '"turn_id":"t1","status":"in_progress","started_at":"2026-11-19T09:00:02Z",'
                '"duration_ms":0}',
          ),
          (
            2100,
            '{"type":"tool_updated","id":"call_1","turn_id":"t1","tool":"weather",'
                '"text":"Reading the forecast","verbatim":false}',
          ),
          (
            2100,
            '{"type":"tool_call.progress","tool_call_id":"call_1","tool":"weather",'
                '"turn_id":"t1","status":"in_progress","started_at":"2026-11-19T09:00:02Z",'
                '"duration_ms":100,"progress":"Reading the forecast"}',
          ),
          (
            2300,
            '{"type":"tool_ran","tool_call_id":"call_2","turn_id":"t1","tool":"calendar",'
                '"arguments":"{}","result":"","files":[],"error":"calendar unreachable"}',
          ),
          (
            2300,
            '{"type":"tool_call.finished","tool_call_id":"call_2","tool":"calendar",'
                '"turn_id":"t1","status":"failed","started_at":"2026-11-19T09:00:02Z",'
                '"duration_ms":300,"error":"calendar unreachable"}',
          ),
          (
            2500,
            '{"type":"tool_ran","tool_call_id":"call_1","turn_id":"t1","tool":"weather",'
                '"arguments":"{}","result":"sunny","files":[],"error":""}',
          ),
          (
            2500,
            '{"type":"tool_call.finished","tool_call_id":"call_1","tool":"weather",'
                '"turn_id":"t1","status":"success","started_at":"2026-11-19T09:00:02Z",'
                '"duration_ms":500,"progress":"Reading the forecast"}',
          ),
        ]);
        final turn = full.turns.single;
        expect(turn.steps.map((step) => (step.runtimeType, step.id, step.at)), [
          (ReasoningStep, 'r1', ms(0)),
          (ToolCallStep, 'call_1', ms(2000)),
          (ToolCallStep, 'call_2', ms(2000)),
        ]);
        expect((turn.steps.first as ReasoningStep).duration, const Duration(seconds: 2));
        expect(turn.toolCalls.map((call) => (call.status, call.duration, call.error)), [
          (ToolCallStatus.success, const Duration(milliseconds: 500), ''),
          (ToolCallStatus.failed, const Duration(milliseconds: 300), 'calendar unreachable'),
        ]);
        expect(turn.isDone, isFalse);
        expect(turn.text, 'Let me look.');

        // toolCalls preserves order as last reported.
        final ordered = play([
          (0, '{"type":"responding","turn_id":"t1"}'),
          (1, '{"type":"reasoning_delta","turn_id":"t1","text":"Search, then the weather."}'),
          (2, callFrame('started', 'call_1', 'search', 'in_progress')),
          (3, callFrame('started', 'call_2', 'get_weather', 'in_progress')),
          (4, callFrame('finished', 'call_1', 'search', 'success')),
        ]);
        expect(ordered.turns.single.toolCalls.map((call) => (call.id, call.status)), [
          ('call_1', ToolCallStatus.success),
          ('call_2', ToolCallStatus.inProgress),
        ]);

        // Legacy tool_* frames alone show no steps.
        final legacyOnly = play([
          (0, '{"type":"responding","turn_id":"t1"}'),
          (1, startedFrame('call_1', 'weather')),
          (
            2,
            '{"type":"tool_ran","tool_call_id":"call_1","turn_id":"t1","tool":"weather",'
                '"arguments":"{}","result":"sunny","files":[],"error":""}',
          ),
        ]);
        expect(legacyOnly.turns.single.steps, isEmpty);

        // Later phases for an unseen turn start no turn; started phase starts it.
        expect(
          play([
            (0, callFrame('progress', 'call_1', 'search', 'in_progress')),
            (1, callFrame('finished', 'call_2', 'search', 'success')),
          ]).turns,
          isEmpty,
        );
        expect(
          play([
            (0, callFrame('started', 'call_1', 'search', 'in_progress')),
          ]).turns.single.toolCalls.single.id,
          'call_1',
        );

        // Repeated updates to a call sharing an id with a reasoning step stay deduplicated.
        final colliding = play([
          (0, '{"type":"responding","turn_id":"t1"}'),
          (1, '{"type":"reasoning_delta","turn_id":"t1","text":"The weather tool knows."}'),
          (
            2,
            '{"pending_work":true,"type":"responded","turn_id":"t1","text":"",'
                '"time_to_first_token_ms":90}',
          ),
          (2, callFrame('started', 'r1', 'weather', 'in_progress')),
          (3, callFrame('progress', 'r1', 'weather', 'in_progress')),
          (10, callFrame('finished', 'r1', 'weather', 'success')),
        ]);
        expect(colliding.turns.single.steps.map((step) => (step.runtimeType, step.id)), [
          (ReasoningStep, 'r1'),
          (ToolCallStep, 'r1'),
        ]);
        expect(
          (colliding.turns.single.steps.last as ToolCallStep).call.status,
          ToolCallStatus.success,
        );
        expect(colliding.turns.single.steps.last.at, ms(2));
      },
    );

    test(
      'streams OpenUI statements cleanly, settles on interruption/completion, and exposes TurnUI customData',
      () {
        // Delta -> completed -> patch delta -> patch completed.
        var conversation = _after([
          '{"type":"responding","turn_id":"t1"}',
          '{"type":"response_delta","turn_id":"t1","text":"Table at 19:15."}',
          '{"type":"ui_delta","turn_id":"t1","format":"openui",'
              r'"delta":"$party = 2\nroot = Card([hdr])\n"}',
        ]);
        expect(conversation.turns.single.ui?.isStreaming, isTrue);
        expect(conversation.turns.single.ui?.content, '\$party = 2\nroot = Card([hdr])');

        conversation = conversation
            .apply(
              frame(
                '{"type":"ui_completed","turn_id":"t1","format":"openui",'
                r'"content":"$party = 2\nroot = Card([hdr])\nhdr = CardHeader(\"Kaneo\")"}',
              ),
            )
            .apply(frame('{"type":"responded","turn_id":"t1","text":"Table at 19:15."}'));
        expect(conversation.turns.single.ui?.isStreaming, isFalse);
        expect(
          conversation.turns.single.ui?.content,
          '\$party = 2\nroot = Card([hdr])\nhdr = CardHeader("Kaneo")',
        );

        conversation = conversation
            .apply(frame('{"type":"responding","turn_id":"t2"}'))
            .apply(
              frame(
                '{"type":"ui_delta","turn_id":"t2","format":"openui","mode":"patch",'
                r'"delta":"$party = 4"}',
              ),
            )
            .apply(
              frame(
                '{"type":"ui_completed","turn_id":"t2","format":"openui","mode":"patch",'
                r'"content":"$party = 4"}',
              ),
            );
        expect(conversation.turns.last.ui?.isStreaming, isFalse);
        expect(
          conversation.turns.last.ui?.content,
          '\$party = 4\nroot = Card([hdr])\nhdr = CardHeader("Kaneo")',
        );

        // Line-end gating prevents partial numeric values (8 before 86).
        var gauge = _after([
          '{"type":"responding","turn_id":"t1"}',
          '{"type":"ui_delta","turn_id":"t1","format":"openui",'
              r'"delta":"root = Card([gauge])\ngauge = Gauge(8"}',
        ]);
        expect(gauge.turns.single.ui?.content, 'root = Card([gauge])');
        gauge = gauge.apply(
          frame('{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"6)"}'),
        );
        expect(gauge.turns.single.ui?.content, 'root = Card([gauge])');
        gauge = gauge.apply(
          frame(r'{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"\n"}'),
        );
        expect(gauge.turns.single.ui?.content, 'root = Card([gauge])\ngauge = Gauge(86)');
        expect(gauge.turns.single.ui?.isStreaming, isTrue);

        // Multiline statement shows once closed.
        var multi = const Conversation().apply(
          frame(
            '{"type":"ui_delta","turn_id":"t1","format":"openui",'
            r'"delta":"root = Card([map])\n\n// the stops\nmap = TripMap([\n  {name: \"Kaneo\"},\n"}',
          ),
        );
        expect(multi.turns.single.ui?.content, 'root = Card([map])');
        multi = multi.apply(
          frame(r'{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"])\n"}'),
        );
        expect(
          multi.turns.single.ui?.content,
          'root = Card([map])\nmap = TripMap([\n  {name: "Kaneo"},\n])',
        );

        // No UI until a statement completes.
        var partial = _after([
          '{"type":"responding","turn_id":"t1"}',
          '{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"root = Card(["}',
        ]);
        expect(partial.turns.single.ui, isNull);
        partial = partial.apply(
          frame(r'{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"hdr])\n"}'),
        );
        expect(partial.turns.single.ui?.content, 'root = Card([hdr])');

        // Streaming patch merges only its finished statements onto the prior card.
        var patchStream = _after([
          '{"type":"ui_completed","turn_id":"t1","format":"openui",'
              r'"content":"$party = 2\nroot = Card([hdr])\nhdr = CardHeader(\"Kaneo\")"}',
          '{"type":"responding","turn_id":"t2"}',
          '{"type":"ui_delta","turn_id":"t2","format":"openui","mode":"patch",'
              r'"delta":"$party = 4"}',
        ]);
        expect(patchStream.turns.last.ui, isNull);
        patchStream = patchStream.apply(
          frame(
            '{"type":"ui_delta","turn_id":"t2","format":"openui","mode":"patch",'
            r'"delta":"\nhdr = CardHeader(\"Ka"}',
          ),
        );
        expect(
          patchStream.turns.last.ui?.content,
          '\$party = 4\nroot = Card([hdr])\nhdr = CardHeader("Kaneo")',
        );

        // Interrupted OpenUI and A2UI turns settle; responded mid-statement drops incomplete line.
        var cutOpenUi = _after([
          '{"type":"responding","turn_id":"t1"}',
          '{"type":"ui_delta","turn_id":"t1","format":"openui",'
              r'"delta":"root = Card([hdr])\nhdr = CardHeader(\"Kaneo\")"}',
        ]);
        expect(cutOpenUi.turns.single.ui?.content, 'root = Card([hdr])');
        cutOpenUi = cutOpenUi.apply(frame('{"type":"interrupted","turn_id":"t1"}'));
        expect(cutOpenUi.turns.single.ui?.isStreaming, isFalse);
        expect(cutOpenUi.turns.single.ui?.content, 'root = Card([hdr])\nhdr = CardHeader("Kaneo")');

        final cutA2Ui = _after([
          '{"type":"responding","turn_id":"t1"}',
          r'{"type":"ui_delta","turn_id":"t1","format":"a2ui","delta":"[{\"createSurface\":{}}]"}',
          '{"type":"interrupted","turn_id":"t1"}',
        ]);
        expect(cutA2Ui.turns.single.ui?.format, 'a2ui');
        expect(cutA2Ui.turns.single.ui?.isStreaming, isFalse);
        expect(cutA2Ui.turns.single.ui?.content, '[{"createSurface":{}}]');

        final endedMidStmt = _after([
          '{"type":"responding","turn_id":"t1"}',
          '{"type":"ui_delta","turn_id":"t1","format":"openui",'
              r'"delta":"root = Card([hdr, tip])\nhdr = CardHeader(\"Ka"}',
          '{"type":"responded","turn_id":"t1","text":""}',
        ]);
        expect(endedMidStmt.turns.single.ui?.isStreaming, isFalse);
        expect(endedMidStmt.turns.single.ui?.content, 'root = Card([hdr, tip])');

        // TurnUI.customData includes version when provided.
        final versioned = _after([
          '{"type":"responding","turn_id":"t1"}',
          '{"type":"ui_completed","turn_id":"t1","format":"a2ui","version":"0.8",'
              r'"mode":"replace","content":"{\"surface\":\"s1\"}"}',
        ]);
        expect(versioned.turns.single.ui?.customData, {
          'v': 1,
          'format': 'a2ui',
          'status': 'complete',
          'content': '{"surface":"s1"}',
          'version': '0.8',
        });
      },
    );

    test(
      'resolves OpenUI patch bases across missing, late, chained, interrupted, empty, and A2UI turns',
      () {
        const kaneo = r'$party = 2\nroot = Card([hdr])\nhdr = CardHeader(\"Kaneo\")';
        const mira = r'root = Card([hdr])\nhdr = CardHeader(\"Mira\")';
        const kaneoFor4 = '\$party = 4\nroot = Card([hdr])\nhdr = CardHeader("Kaneo")';

        // Bare patch with no prior UI produces no UI.
        expect(
          _after([
            '{"type":"responding","turn_id":"t9"}',
            '{"type":"ui_delta","turn_id":"t9","format":"openui","mode":"patch",'
                r'"delta":"$party = 4"}',
            '{"type":"ui_completed","turn_id":"t9","format":"openui","mode":"patch",'
                r'"content":"$party = 4"}',
          ]).turns.single.ui,
          isNull,
        );

        // Patch delta leaving visible card unchanged still advances state in a LiveValueController.
        final live = LiveValueController(const Conversation());
        for (final json in [
          '{"type":"responding","turn_id":"t1"}',
          '{"type":"ui_completed","turn_id":"t1","format":"openui",'
              r'"content":"$party = 2\nslot = TextContent(\"19:00\")\nroot = Card([slot])"}',
          '{"type":"responded","turn_id":"t1","text":""}',
          '{"type":"responding","turn_id":"t2"}',
          r'{"type":"ui_delta","turn_id":"t2","format":"openui","mode":"patch","delta":"$party = 4"}',
          r'{"type":"ui_delta","turn_id":"t2","format":"openui","mode":"patch","delta":"\nslot"}',
          '{"type":"ui_delta","turn_id":"t2","format":"openui","mode":"patch",'
              r'"delta":" = TextContent(\"19:30\")\n"}',
        ]) {
          live.value = live.value.apply(frame(json));
        }
        expect(
          live.value.turns.last.ui?.content,
          '\$party = 4\nslot = TextContent("19:30")\nroot = Card([slot])',
        );

        // Late patch for an older turn merges onto the card before that turn.
        final latePatch = _after([
          '{"type":"responding","turn_id":"t1"}',
          '{"type":"ui_completed","turn_id":"t1","format":"openui","content":"$kaneo"}',
          '{"type":"responding","turn_id":"t2"}',
          '{"type":"responding","turn_id":"t3"}',
          '{"type":"ui_completed","turn_id":"t3","format":"openui","content":"$mira"}',
          r'{"type":"ui_completed","turn_id":"t2","format":"openui","mode":"patch",'
              r'"content":"$party = 4"}',
        ]);
        expect(latePatch.turns[1].ui?.content, kaneoFor4);
        expect(latePatch.turns[2].ui?.content, 'root = Card([hdr])\nhdr = CardHeader("Mira")');

        // OpenUI patch after an A2UI card sets no UI.
        expect(
          _after([
            '{"type":"responding","turn_id":"t1"}',
            '{"type":"ui_completed","turn_id":"t1","format":"openui","content":"$kaneo"}',
            '{"type":"responding","turn_id":"t2"}',
            r'{"type":"ui_completed","turn_id":"t2","format":"a2ui",'
                r'"content":"{\"createSurface\":{}}"}',
            '{"type":"responding","turn_id":"t3"}',
            r'{"type":"ui_completed","turn_id":"t3","format":"openui","mode":"patch",'
                r'"content":"$party = 4"}',
          ]).turns[2].ui,
          isNull,
        );

        // Later patch skips cards that were interrupted (streaming or completed), still streaming,
        // or empty, and chains onto previous patches.
        expect(
          _after([
            '{"type":"responding","turn_id":"t1"}',
            '{"type":"ui_completed","turn_id":"t1","format":"openui","content":"$kaneo"}',
            '{"type":"responded","turn_id":"t1","text":"Here it is."}',
            '{"type":"responding","turn_id":"t2"}',
            r'{"type":"ui_delta","turn_id":"t2","format":"openui",'
                r'"delta":"root = Card([hdr])\nhdr = CardHeader(\"Mira\")\n"}',
            '{"type":"interrupted","turn_id":"t2"}',
            '{"type":"responding","turn_id":"t3"}',
            r'{"type":"ui_completed","turn_id":"t3","format":"openui","mode":"patch",'
                r'"content":"$party = 4"}',
          ]).turns[2].ui?.content,
          kaneoFor4,
        );

        expect(
          _after([
            '{"type":"responding","turn_id":"t1"}',
            '{"type":"ui_completed","turn_id":"t1","format":"openui","content":"$kaneo"}',
            '{"type":"responding","turn_id":"t2"}',
            r'{"type":"ui_completed","turn_id":"t2","format":"openui","mode":"patch",'
                r'"content":"$party = 4"}',
            '{"type":"responding","turn_id":"t3"}',
            r'{"type":"ui_completed","turn_id":"t3","format":"openui","mode":"patch",'
                r'"content":"hdr = CardHeader(\"Mira\")"}',
          ]).turns[2].ui?.content,
          '\$party = 4\nroot = Card([hdr])\nhdr = CardHeader("Mira")',
        );

        final cutCompleted = _after([
          '{"type":"responding","turn_id":"t1"}',
          '{"type":"ui_completed","turn_id":"t1","format":"openui","content":"$kaneo"}',
          '{"type":"responding","turn_id":"t2"}',
          '{"type":"ui_completed","turn_id":"t2","format":"openui","content":"$mira"}',
          '{"type":"interrupted","turn_id":"t2"}',
          '{"type":"responding","turn_id":"t3"}',
          r'{"type":"ui_completed","turn_id":"t3","format":"openui","mode":"patch",'
              r'"content":"$party = 4"}',
        ]);
        expect(cutCompleted.turns[1].ui?.content, 'root = Card([hdr])\nhdr = CardHeader("Mira")');
        expect(cutCompleted.turns[2].ui?.content, kaneoFor4);

        expect(
          _after([
            '{"type":"responding","turn_id":"t1"}',
            '{"type":"ui_completed","turn_id":"t1","format":"openui","content":"$kaneo"}',
            '{"type":"responding","turn_id":"t2"}',
            r'{"type":"ui_delta","turn_id":"t2","format":"openui",'
                r'"delta":"root = Card([hdr])\nhdr = CardHeader(\"Mira\")\n"}',
            '{"type":"responding","turn_id":"t3"}',
            r'{"type":"ui_completed","turn_id":"t3","format":"openui","mode":"patch",'
                r'"content":"$party = 4"}',
          ]).turns[2].ui?.content,
          kaneoFor4,
        );

        // Interruption changing only the interrupted set still notifies a LiveValueController.
        final held = LiveValueController(
          _after([
            '{"type":"responding","turn_id":"t1"}',
            '{"type":"ui_completed","turn_id":"t1","format":"openui","content":"$kaneo"}',
            '{"type":"responding","turn_id":"t2"}',
            '{"type":"ui_completed","turn_id":"t2","format":"openui","content":"$mira"}',
            '{"type":"heard","text":"Actually, not that one."}',
          ]),
        );
        held.value = held.value.apply(frame('{"type":"interrupted","turn_id":"t2"}'));
        held.value = held.value
            .apply(frame('{"type":"responding","turn_id":"t3"}'))
            .apply(
              frame(
                r'{"type":"ui_completed","turn_id":"t3","format":"openui","mode":"patch",'
                r'"content":"$party = 4"}',
              ),
            );
        expect(held.value.turns.last.ui?.content, kaneoFor4);

        // Empty UI is skipped as a patch base.
        expect(
          _after([
            '{"type":"responding","turn_id":"t1"}',
            '{"type":"ui_completed","turn_id":"t1","format":"openui","content":"$kaneo"}',
            '{"type":"responding","turn_id":"t2"}',
            '{"type":"ui_completed","turn_id":"t2","format":"a2ui","content":""}',
            '{"type":"responding","turn_id":"t3"}',
            r'{"type":"ui_completed","turn_id":"t3","format":"openui","mode":"patch",'
                r'"content":"$party = 4"}',
          ]).turns[2].ui?.content,
          kaneoFor4,
        );

        // Streaming patch preview is dropped if an intervening turn completes as A2UI.
        var droppedPreview = _after([
          '{"type":"responding","turn_id":"t1"}',
          r'{"type":"ui_completed","turn_id":"t1","format":"openui",'
              r'"content":"$party = 2\nroot = Card([hdr])"}',
          '{"type":"responding","turn_id":"t2"}',
          '{"type":"responding","turn_id":"t3"}',
          r'{"type":"ui_delta","turn_id":"t3","format":"openui","mode":"patch",'
              r'"delta":"$party = 4\n"}',
        ]);
        expect(droppedPreview.turns[2].ui?.content, '\$party = 4\nroot = Card([hdr])');
        droppedPreview = droppedPreview
            .apply(
              frame(
                r'{"type":"ui_completed","turn_id":"t2","format":"a2ui",'
                r'"content":"{\"createSurface\":{}}"}',
              ),
            )
            .apply(
              frame(
                r'{"type":"ui_completed","turn_id":"t3","format":"openui","mode":"patch",'
                r'"content":"$party = 4"}',
              ),
            );
        expect(droppedPreview.turns[2].ui, isNull);

        // Streamed A2UI version and chunks survive follow-up frames that omit version or content.
        final a2ui = _after([
          '{"type":"responding","turn_id":"t1"}',
          r'{"type":"ui_delta","turn_id":"t1","format":"a2ui","version":"0.9",'
              r'"delta":"{\"beginRendering\":{}}\n"}',
          r'{"type":"ui_delta","turn_id":"t1","format":"a2ui",'
              r'"delta":"{\"surfaceUpdate\":{}}\n"}',
          '{"type":"ui_completed","turn_id":"t1","format":"a2ui","content":""}',
        ]);
        expect(a2ui.turns.single.ui?.format, 'a2ui');
        expect(a2ui.turns.single.ui?.version, '0.9');
        expect(a2ui.turns.single.ui?.isStreaming, isFalse);
        expect(a2ui.turns.single.ui?.content, '{"beginRendering":{}}\n{"surfaceUpdate":{}}\n');
      },
    );

    group('a socket opened again after missing frames', () {
      final writing = const Conversation()
          .apply(frame('{"type":"responding","turn_id":"t1","prompt":"hi"}'))
          .apply(frame('{"type":"response_delta","turn_id":"t1","text":"Nine"}'));

      test('finishes missed replies when settled or unnamed and clears lost skills', () {
        final settled = writing.apply(
          frame(
            '{"type":"resumed","cursor":"c1","complete":false,'
            '"command":{"request_id":"m1","state":"interrupted"}}',
          ),
        );
        expect((settled.turns.single.isDone, settled.state), (true, ConversationState.idle));

        final unnamed = writing.apply(frame('{"type":"resumed","cursor":"c1","complete":false}'));
        expect((unnamed.turns.single.isDone, unnamed.state), (true, ConversationState.idle));

        final working = const Conversation().apply(
          frame('{"type":"delegated","task_id":"k1","skill":"research"}'),
        );
        final answered = working
            .apply(frame('{"type":"resumed","cursor":"c1","complete":false}'))
            .apply(frame('{"type":"responding","turn_id":"t2"}'))
            .apply(frame('{"type":"responded","turn_id":"t2","text":"Done."}'));
        expect(answered.state, ConversationState.idle);
      });

      test('preserves in-flight reply when command is still running or resume is complete', () {
        final running = writing.apply(
          frame(
            '{"type":"resumed","cursor":"c1","complete":false,'
            '"command":{"request_id":"m1","state":"running"}}',
          ),
        );
        expect(running, writing);

        final complete = writing.apply(frame('{"type":"resumed","cursor":"c1","complete":true}'));
        expect(complete, writing);
      });
    });

    test('a line heard keeps the failure', () {
      final failed = Conversation(failure: ReportedException(message: 'the voice is unknown'));

      expect(
        failed.apply(frame('{"type":"heard","participant":{},"text":"try again"}')).failure,
        ReportedException(message: 'the voice is unknown'),
      );
    });

    test('a typed question heard back keeps the failure its asking cleared', () {
      final asked = const Conversation()
          .said('try again')
          .apply(frame('{"type":"error","context":"tts","error":"the voice is unknown"}'));

      expect(
        asked.apply(frame('{"type":"heard","text":"try again"}')).failure,
        ReportedException(context: 'tts', message: 'the voice is unknown'),
      );
    });

    test('UI being written keeps the failure', () {
      final failed = Conversation(failure: ReportedException(message: 'the voice is unknown'));

      expect(
        failed
            .apply(
              frame(
                '{"type":"ui_delta","turn_id":"t1","format":"openui",'
                r'"delta":"root = Card([])\n"}',
              ),
            )
            .failure,
        ReportedException(message: 'the voice is unknown'),
      );
    });

    group('a reply with work still to come', () {
      const owed = [
        '{"type":"responding","turn_id":"t1","prompt":"Weather?"}',
        '{"pending_work":true,"type":"responded","turn_id":"t1","text":"Let me look."}',
      ];

      test('is still being answered', () {
        expect(_after(owed).state, ConversationState.responding);
      });

      test('is done once the turn that carries it on begins', () {
        final carried = _after([...owed, '{"type":"responding","turn_id":"t2"}']);

        expect(carried.turns.map((turn) => (turn.id, turn.isDone)), [('t1', true), ('t2', false)]);
      });

      test('is being answered again once somebody stops talking over it', () {
        final heard = _after([
          ...owed,
          '{"type":"hearing"}',
          '{"type":"heard","participant":{},"text":"Take your time."}',
        ]);

        expect(heard.state, ConversationState.responding);
      });

      test('is done once its only call was stopped', () {
        final stopped = _after([
          ...owed,
          '{"type":"tool_call.started","tool_call_id":"c1","tool":"weather","turn_id":"t1",'
              '"status":"in_progress"}',
          '{"type":"tool_call.finished","tool_call_id":"c1","tool":"weather","turn_id":"t1",'
              '"status":"cancelled"}',
        ]);

        expect(stopped.turns.single.isDone, isTrue);
      });

      test('rests once its only call was stopped', () {
        final stopped = _after([
          ...owed,
          '{"type":"tool_call.started","tool_call_id":"c1","tool":"weather","turn_id":"t1",'
              '"status":"in_progress"}',
          '{"type":"tool_call.finished","tool_call_id":"c1","tool":"weather","turn_id":"t1",'
              '"status":"cancelled"}',
        ]);

        expect(stopped.state, ConversationState.idle);
      });

      test('is still being answered while another of its calls runs', () {
        final oneStopped = _after([
          ...owed,
          '{"type":"tool_call.started","tool_call_id":"c1","tool":"weather","turn_id":"t1",'
              '"status":"in_progress"}',
          '{"type":"tool_call.started","tool_call_id":"c2","tool":"calendar","turn_id":"t1",'
              '"status":"in_progress"}',
          '{"type":"tool_call.finished","tool_call_id":"c1","tool":"weather","turn_id":"t1",'
              '"status":"cancelled"}',
        ]);

        expect(oneStopped.state, ConversationState.responding);
      });

      test('is still being answered once the person declined its call', () {
        final declined = _after([
          ...owed,
          '{"type":"tool_call.started","tool_call_id":"c1","tool":"weather","turn_id":"t1",'
              '"status":"waiting"}',
          '{"type":"tool_call.finished","tool_call_id":"c1","tool":"weather","turn_id":"t1",'
              '"status":"cancelled","rejected_at":"2026-12-04T10:00:00Z"}',
        ]);

        expect(declined.state, ConversationState.responding);
      });

      test('is done when its only call was stopped before it responded', () {
        final stopped = _after([
          '{"type":"responding","turn_id":"t1"}',
          '{"type":"tool_call.started","tool_call_id":"c1","tool":"weather","turn_id":"t1",'
              '"status":"in_progress"}',
          '{"type":"tool_call.finished","tool_call_id":"c1","tool":"weather","turn_id":"t1",'
              '"status":"cancelled"}',
          '{"pending_work":true,"type":"responded","turn_id":"t1","text":""}',
        ]);

        expect(stopped.turns.single.isDone, isTrue);
      });

      test('rests when its only call was stopped before it responded', () {
        final stopped = _after([
          '{"type":"responding","turn_id":"t1"}',
          '{"type":"tool_call.started","tool_call_id":"c1","tool":"weather","turn_id":"t1",'
              '"status":"in_progress"}',
          '{"type":"tool_call.finished","tool_call_id":"c1","tool":"weather","turn_id":"t1",'
              '"status":"cancelled"}',
          '{"pending_work":true,"type":"responded","turn_id":"t1","text":""}',
        ]);

        expect(stopped.state, ConversationState.idle);
      });

      test('is done once a turn an early tool call began responds', () {
        final carried = _after([
          ...owed,
          '{"type":"tool_call.started","tool_call_id":"c2","tool":"weather","turn_id":"t2",'
              '"status":"in_progress"}',
          '{"type":"responding","turn_id":"t2"}',
        ]);

        expect(carried.turns.first.isDone, isTrue);
      });

      test('stays open when the responding of a turn already done comes again', () {
        final again = _after([
          '{"type":"responding","turn_id":"t0"}',
          '{"pending_work":false,"type":"responded","turn_id":"t0","text":"Hi."}',
          ...owed,
          '{"type":"responding","turn_id":"t0"}',
        ]);

        expect(again.turns.map((turn) => (turn.id, turn.isDone)), [('t0', true), ('t1', false)]);
      });

      test('rests once the skill it waited on settles with nothing to tell', () {
        final settled = _after([
          '{"type":"responding","turn_id":"t1"}',
          '{"type":"delegated","task_id":"k1","skill":"think","turn_id":"t1"}',
          '{"pending_work":true,"type":"responded","turn_id":"t1","text":"On it."}',
          '{"type":"task_cancelled","task_id":"k1","skill":"think","reason":"superseded"}',
          '{"type":"hearing"}',
          '{"type":"heard","participant":{},"text":"Never mind."}',
        ]);

        expect(settled.state, ConversationState.idle);
      });

      test('is still being answered when another of its calls ran on past one stopped first', () {
        final running = _after([
          '{"type":"responding","turn_id":"t1"}',
          '{"type":"tool_call.started","tool_call_id":"c1","tool":"weather","turn_id":"t1",'
              '"status":"in_progress"}',
          '{"type":"tool_call.started","tool_call_id":"c2","tool":"calendar","turn_id":"t1",'
              '"status":"in_progress"}',
          '{"type":"tool_call.finished","tool_call_id":"c1","tool":"weather","turn_id":"t1",'
              '"status":"cancelled"}',
          '{"pending_work":true,"type":"responded","turn_id":"t1","text":""}',
        ]);

        expect(running.state, ConversationState.responding);
      });

      test('rests once the skill it waited on settles with nothing to tell while somebody '
          'talks', () {
        final settled = _after([
          '{"type":"responding","turn_id":"t1"}',
          '{"type":"delegated","task_id":"k1","skill":"think","turn_id":"t1"}',
          '{"pending_work":true,"type":"responded","turn_id":"t1","text":"On it."}',
          '{"type":"hearing"}',
          '{"type":"task_cancelled","task_id":"k1","skill":"think","reason":"superseded"}',
          '{"type":"heard","participant":{},"text":"Never mind."}',
        ]);

        expect(settled.state, ConversationState.idle);
      });

      test('stays open when its own responding comes again', () {
        final again = _after([...owed, '{"type":"responding","turn_id":"t1"}']);

        expect(again.turns.single.isDone, isFalse);
      });

      test('is still being answered once a skill settles with nothing to tell after its call '
          'ran', () {
        final ran = _after([
          '{"type":"delegated","task_id":"k1","skill":"think","turn_id":"t0"}',
          '{"type":"responding","turn_id":"t1"}',
          '{"type":"tool_call.started","tool_call_id":"c1","tool":"weather","turn_id":"t1",'
              '"status":"in_progress"}',
          '{"pending_work":true,"type":"responded","turn_id":"t1","text":""}',
          '{"type":"tool_call.finished","tool_call_id":"c1","tool":"weather","turn_id":"t1",'
              '"status":"success"}',
          '{"type":"task_cancelled","task_id":"k1","skill":"think","reason":"superseded"}',
        ]);

        expect(ran.state, ConversationState.responding);
      });

      test('is done once a socket resumes having lost what it missed', () {
        final resumed = _after([...owed, '{"type":"resumed","cursor":"r5","complete":false}']);

        expect(resumed.turns.single.isDone, isTrue);
      });

      test('is done when a model failure ends it', () {
        final failed = _after([
          ...owed,
          '{"type":"error","context":"llm","code":"model_failed","error":"no answer"}',
        ]);

        expect(failed.turns.single.isDone, isTrue);
      });
    });

    test('a responding for a turn an early tool call began keeps the UI it is writing', () {
      final conversation = const Conversation()
          .apply(
            frame(
              '{"type":"tool_call.started","tool_call_id":"c1","tool":"weather","turn_id":"t1",'
              '"status":"in_progress"}',
            ),
          )
          .apply(
            frame(
              '{"type":"ui_delta","turn_id":"t1","format":"openui",'
              r'"delta":"root = Card([hdr])\nhdr = CardHea"}',
            ),
          )
          .apply(frame('{"type":"responding","turn_id":"t1"}'))
          .apply(
            frame(
              r'{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"der(\"Kaneo\")\n"}',
            ),
          );

      expect(
        conversation.turns.single.ui?.content,
        'root = Card([hdr])\nhdr = CardHeader("Kaneo")',
      );
    });

    test('a reply answered while somebody talks leaves the agent waiting to be spoken to', () {
      final answered = const Conversation()
          .apply(frame('{"type":"responding","turn_id":"t1"}'))
          .apply(frame('{"type":"hearing"}'))
          .apply(frame('{"pending_work":false,"type":"responded","turn_id":"t1","text":"Hi."}'));

      expect(answered.state, ConversationState.idle);
    });

    test('a reply cut off while somebody talks leaves the agent waiting to be spoken to', () {
      final cut = const Conversation()
          .apply(frame('{"type":"responding","turn_id":"t1"}'))
          .apply(frame('{"type":"response_delta","turn_id":"t1","text":"Hel"}'))
          .apply(frame('{"type":"hearing"}'))
          .apply(frame('{"type":"interrupted","turn_id":"t1"}'));

      expect(cut.state, ConversationState.idle);
    });

    test('a responding keeps the UI line written before it', () {
      final conversation = const Conversation()
          .apply(frame('{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"root = Car"}'))
          .apply(frame('{"type":"responding","turn_id":"t1"}'))
          .apply(frame(r'{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"d([])\n"}'));

      expect(conversation.turns.single.ui?.content, 'root = Card([])');
    });

    test('a responding for a turn an early tool call began adds no second turn', () {
      final conversation = const Conversation()
          .apply(
            frame(
              '{"type":"tool_call.started","tool_call_id":"c1","tool":"weather","turn_id":"t1",'
              '"status":"in_progress"}',
            ),
          )
          .apply(frame('{"type":"responding","turn_id":"t1"}'));

      expect(conversation.turns.map((turn) => turn.id), ['t1']);
    });

    group('a model failure', () {
      final writing = const Conversation()
          .apply(frame('{"type":"responding","turn_id":"t1"}'))
          .apply(frame('{"type":"response_delta","turn_id":"t1","text":"Hel"}'));

      test('ends the reply it cut short', () {
        final failed = writing.apply(
          frame('{"type":"error","context":"llm","code":"model_failed","error":"no answer"}'),
        );

        expect(failed.turns.single.isDone, isTrue);
      });

      test('leaves the agent waiting to be spoken to', () {
        final failed = writing.apply(
          frame('{"type":"error","context":"llm","code":"model_failed","error":"no answer"}'),
        );

        expect(failed.state, ConversationState.idle);
      });

      test('leaves somebody talking listened to', () {
        final failed = writing
            .apply(frame('{"type":"hearing"}'))
            .apply(
              frame('{"type":"error","context":"llm","code":"model_failed","error":"no answer"}'),
            );

        expect(failed.state, ConversationState.listening);
      });

      test('leaves a patch after it nothing to merge onto', () {
        final failed = const Conversation()
            .apply(frame('{"type":"responding","turn_id":"t1"}'))
            .apply(
              frame(
                '{"type":"ui_delta","turn_id":"t1","format":"openui",'
                r'"delta":"root = Card([hdr])\nhdr = CardHeader(\"Kaneo\")\n"}',
              ),
            )
            .apply(
              frame('{"type":"error","context":"llm","code":"model_failed","error":"no answer"}'),
            )
            .apply(frame('{"type":"responding","turn_id":"t2"}'))
            .apply(
              frame(
                '{"type":"ui_completed","turn_id":"t2","format":"openui","mode":"patch",'
                r'"content":"hdr = CardHeader(\"Lisbon\")"}',
              ),
            );

        expect(failed.turns.last.ui, isNull);
      });
    });

    test('a transcriber failure leaves the reply going', () {
      final failed = const Conversation()
          .apply(frame('{"type":"responding","turn_id":"t1"}'))
          .apply(frame('{"type":"error","context":"stt","code":"provider_error","error":"deaf"}'));

      expect(failed.turns.single.isDone, isFalse);
    });

    test('an error naming no part leaves the reply going', () {
      final failed = const Conversation()
          .apply(frame('{"type":"responding","turn_id":"t1"}'))
          .apply(frame('{"type":"error","code":"invalid_request","error":"unreadable frame"}'));

      expect(failed.turns.single.isDone, isFalse);
    });

    group('isOnCall', () {
      test('is false for a conversation nothing said is on a call', () {
        expect(const Conversation().isOnCall, isFalse);
      });

      test('a joined saying the agent is on the call puts it on', () {
        final joined = const Conversation().apply(
          frame('{"type":"joined","at":"2026-12-04T10:00:00Z","on_call":true}'),
        );

        expect(joined.isOnCall, isTrue);
      });

      test('a joined saying the agent is off the call takes it off', () {
        final left = const Conversation()
            .apply(frame('{"type":"joined","at":"2026-12-04T10:00:00Z","on_call":true}'))
            .apply(frame('{"type":"joined","at":"2026-12-04T10:01:00Z","on_call":false}'));

        expect(left.isOnCall, isFalse);
      });

      test('a joined that does not say leaves it as it was', () {
        final onCall = const Conversation().apply(
          frame('{"type":"joined","at":"2026-12-04T10:00:00Z","on_call":true}'),
        );

        final after = onCall.apply(frame('{"type":"joined","at":"2026-12-04T10:01:00Z"}'));

        expect(identical(after, onCall), isTrue);
      });

      test('a conversation that differs only in it is not equal', () {
        expect(const Conversation().onCall(true), isNot(const Conversation()));
      });

      // On a call the router says every reply's work is still to come while the agent speaks it,
      // and a call that ends sends nothing more for it: voice stopping ends it, or the
      // conversation carried on in writing would show the agent still answering.
      test('voice stopping ends a spoken reply still owed', () {
        final spoken = _after([
          '{"type":"joined","at":"2026-12-04T10:00:00Z","on_call":true}',
          '{"type":"responding","turn_id":"t1","prompt":"what time is it"}',
          '{"pending_work":true,"type":"responded","turn_id":"t1","text":"It is five."}',
        ]);
        expect(spoken.state, ConversationState.responding);

        final off = spoken.apply(
          frame('{"type":"joined","at":"2026-12-04T10:05:00Z","on_call":false}'),
        );
        expect(
          (off.isOnCall, off.state, off.turns.last.isDone),
          (false, ConversationState.idle, true),
        );

        final next = off.apply(frame('{"type":"responding","turn_id":"t2","prompt":""}'));
        expect(next.turns.map((turn) => turn.isDone), [
          true,
          false,
        ], reason: 'nothing was owed to end');
      });

      // Stopping voice here takes the agent off the call with the request's answer, which can
      // come before the `joined` that says so; that `joined` then changes nothing.
      test('voice stopped here ends a spoken reply still owed before its joined comes', () {
        final spoken = _after([
          '{"type":"joined","at":"2026-12-04T10:00:00Z","on_call":true}',
          '{"type":"responding","turn_id":"t1","prompt":"what time is it"}',
          '{"pending_work":true,"type":"responded","turn_id":"t1","text":"It is five."}',
        ]);

        final answered = spoken.onCall(
          spoken.onCallAnswering('', askedAfter: spoken.onCallReports),
        );
        expect(
          (answered.isOnCall, answered.state, answered.turns.last.isDone),
          (false, ConversationState.idle, true),
        );

        final joined = answered.apply(
          frame('{"type":"joined","at":"2026-12-04T10:05:00Z","on_call":false}'),
        );
        expect((joined.state, joined.turns.last.isDone), (ConversationState.idle, true));
      });

      // Each text agent's `joined` says off the call too: one joining while no call runs ends no
      // reply still owed its work.
      test('a text agent joining off a call leaves a reply still owed', () {
        final joined = _after([
          '{"type":"responding","turn_id":"t1","prompt":"book a table"}',
          '{"pending_work":true,"type":"responded","turn_id":"t1","text":"Booking it."}',
          '{"type":"joined","at":"2026-12-04T10:05:00Z","on_call":false}',
        ]);

        expect((joined.state, joined.turns.last.isDone), (ConversationState.responding, false));
      });

      // A call of a reply still running is the router's to settle, call or no call: voice
      // stopping leaves it owed, and voice starting ends nothing either.
      test('voice starting or stopping leaves a reply whose call is running owed', () {
        final running = _after([
          '{"type":"joined","at":"2026-12-04T10:00:00Z","on_call":true}',
          '{"type":"responding","turn_id":"t1"}',
          callFrame('started', 'c1', 'search', 'in_progress'),
          '{"pending_work":true,"type":"responded","turn_id":"t1","text":"One moment."}',
        ]);

        final on = running.apply(
          frame('{"type":"joined","at":"2026-12-04T10:01:00Z","on_call":true}'),
        );
        expect((on.state, on.turns.last.isDone), (ConversationState.responding, false));

        final off = running.apply(
          frame('{"type":"joined","at":"2026-12-04T10:05:00Z","on_call":false}'),
        );
        expect((off.state, off.turns.last.isDone), (ConversationState.responding, false));

        final carried = off
            .apply(frame(callFrame('finished', 'c1', 'search', 'success')))
            .apply(frame('{"type":"responding","turn_id":"t2","prompt":""}'));
        expect(carried.turns.map((turn) => turn.isDone), [
          true,
          false,
        ], reason: 'the turn after carries it on');
      });
    });
  });

  group('AgentEvent', () {
    test(
      'parses known, unknown, malformed frames, tool call statuses, and duration edge cases',
      () {
        // Malformed / non-object / typeless payloads return null.
        expect(AgentEvent.tryParse('not json'), isNull);
        expect(AgentEvent.tryParse('[1,2]'), isNull);
        expect(AgentEvent.tryParse('{"text":"no type"}'), isNull);

        // Speech frames map to expected kinds.
        expect(
          frame('{"type":"speech_started","line_id":"l1"}').kind,
          AgentEventKind.speechStarted,
        );
        expect(
          frame('{"type":"speech_stopped","line_id":"l1"}').kind,
          AgentEventKind.speechStopped,
        );

        // Unknown event preserves type, kind, and nested fields.
        final unknown = frame('{"type":"astonished","degree":11,"nested":{"a":[1,2]}}');
        expect(unknown.type, 'astonished');
        expect(unknown.kind, const AgentEventKind('astonished'));
        expect(unknown['degree'], 11);
        expect(unknown['nested'], {
          'a': [1, 2],
        });

        // Unknown tool call status preserves name and reports isFinished == false.
        final call = frame(
          '{"type":"tool_call.progress","tool_call_id":"c1","tool":"pay","status":"paused"}',
        ).toolCallState!;
        expect(call.status, const ToolCallStatus('paused'));
        expect(call.status.isFinished, isFalse);

        // Duration parsing edge cases: overflow/non-finite -> zero, max int, fractional truncation.
        for (final overflow in ['1e400', '1e300', '-1e300', '9223372036854776.0']) {
          expect(durationOf(overflow), Duration.zero, reason: overflow);
        }
        expect(durationOf('9223372036854774'), const Duration(milliseconds: 9223372036854774));
        expect(durationOf('12.9'), const Duration(milliseconds: 12));
      },
    );

    test(
      'decodes tool_call arguments safely and parses connector_scope_required authorization URLs',
      () {
        final call = frame(
          '{"type":"tool_call","id":"c1","name":"lookup_order",'
          r'"arguments":"{\"order_id\":\"A-1042\"}","request_id":"","turn_id":"t1"}',
        ).toolCall!;
        expect(call.name, 'lookup_order');
        expect(call.argumentValues, {'order_id': 'A-1042'});
        expect(call.turnId, 't1');

        const malformed = ToolCall(id: 'c1', name: 'x', arguments: 'not json');
        expect(malformed.argumentValues, isEmpty);

        // Step-up frame fields and non-matching frame returning null.
        final asked = frame(
          '{"type":"connector_scope_required","name":"crm","connector_id":"custom_crm",'
          '"connection_id":"conn-1","scopes":["files:read","files:write"],'
          '"authorization_id":"attempt-1",'
          '"launch_url":"https://router.example/v1/agents/connectors/oauth/launch/attempt-1",'
          '"handoff_token":"q5Xn0dZJb9C2_4bKzWm-Y1t3o8pLr6vHs7aEeUiFgQw",'
          '"expires_at":"2026-10-07T12:00:00Z"}',
        ).connectorScopeRequired!;
        expect(asked.name, 'crm');
        expect(asked.connectorId, 'custom_crm');
        expect(asked.connectionId, 'conn-1');
        expect(asked.scopes, ['files:read', 'files:write']);
        expect(asked.authorizationId, 'attempt-1');
        expect(
          asked.launchUrl,
          'https://router.example/v1/agents/connectors/oauth/launch/attempt-1',
        );
        expect(asked.handoffToken, 'q5Xn0dZJb9C2_4bKzWm-Y1t3o8pLr6vHs7aEeUiFgQw');
        expect(asked.expiresAt, DateTime.utc(2026, 10, 7, 12));
        expect(frame('{"type":"tool_ran"}').connectorScopeRequired, isNull);

        final url = asked.authorizationUrl!;
        expect(
          '$url',
          'https://router.example/v1/agents/connectors/oauth/launch/attempt-1'
              '#handoff_token=q5Xn0dZJb9C2_4bKzWm-Y1t3o8pLr6vHs7aEeUiFgQw',
        );
        expect(url.hasQuery, isFalse);

        // Without a launch URL, authorizationUrl is null.
        final noLaunch = frame(
          '{"type":"connector_scope_required","name":"crm","handoff_token":"handoff"}',
        ).connectorScopeRequired!;
        expect(noLaunch.authorizationUrl, isNull);

        // AgentErrorContext constants and AgentEvent.error parsing.
        const contexts = <String>[
          AgentErrorContext.llm,
          AgentErrorContext.sts,
          AgentErrorContext.stt,
          AgentErrorContext.tts,
          AgentErrorContext.edge,
          AgentErrorContext.tool,
          AgentErrorContext.command,
          AgentErrorContext.compaction,
          AgentErrorContext.dispatch,
          AgentErrorContext.flow,
        ];
        expect(contexts, [
          'llm',
          'sts',
          'stt',
          'tts',
          'edge',
          'tool',
          'command',
          'compaction',
          'dispatch',
          'flow',
        ]);
        expect(const AgentErrorContext('future_stage'), 'future_stage');
        expect(
          frame(
            '{"type":"error","code":"provider_down","context":"tts","error":"voice failed"}',
          ).error,
          const AgentError(
            code: 'provider_down',
            context: AgentErrorContext.tts,
            message: 'voice failed',
          ),
        );
      },
    );

    test('ToolCallState deep equality and repeated OpenUI patch merges preserve base turn', () {
      final shared = <String, Object?>{
        'nested': {
          'a': 1,
          'b': [2, 3],
        },
      };
      final first = ToolCallState(
        id: 'c1',
        tool: 'search',
        status: ToolCallStatus.success,
        custom: shared,
      );
      const reordered = ToolCallState(
        id: 'c1',
        tool: 'search',
        status: ToolCallStatus.success,
        custom: {
          'nested': {
            'b': [2, 3],
            'a': 1,
          },
        },
      );
      const different = ToolCallState(
        id: 'c1',
        tool: 'search',
        status: ToolCallStatus.success,
        custom: {
          'nested': {
            'a': 1,
            'b': [2, 4],
          },
        },
      );
      expect(first, reordered);
      expect(first.hashCode, reordered.hashCode);
      expect(first, isNot(different));

      final now = DateTime.utc(2026, 12, 4);
      final marker = Object();
      final a = ToolCallState(
        id: 'c1',
        tool: 'inspect',
        status: ToolCallStatus.inProgress,
        custom: {'when': now, 'marker': marker},
      );
      final b = ToolCallState(
        id: 'c1',
        tool: 'inspect',
        status: ToolCallStatus.inProgress,
        custom: {'marker': marker, 'when': now},
      );
      expect(a, b);
      expect(a.hashCode, b.hashCode);
      expect(a.toString(), contains('inspect'));

      // Identical fast-path, scalar inequality, error folding, and repeated OpenUI patch merges.
      final base = const Conversation().said('Hello', at: DateTime.utc(2026));
      expect(base == base, isTrue);
      expect(base.withState(ConversationState.listening), isNot(base));

      final failed = base.apply(
        frame('{"type":"error","code":"rate_limited","context":"llm","error":"slow down"}'),
      );
      expect(failed, isNot(base));
      final reported = failed.failure! as ReportedException;
      expect(
        (reported.code, reported.context, reported.message),
        ('rate_limited', AgentErrorContext.llm, 'slow down'),
      );

      final t0 = DateTime.utc(2026, 12, 4, 10);
      var conversation = const Conversation()
          .apply(frame('{"type":"responding","turn_id":"t1"}'), at: t0)
          .apply(
            frame(
              '{"type":"ui_completed","turn_id":"t1","format":"openui","mode":"replace",'
              r'"content":"a = Text(\"One\")\nb = Text(\"Two\")\nc = Text(\"Three\")"}',
            ),
            at: t0,
          )
          .apply(frame('{"type":"responded","turn_id":"t1","text":"Done"}'), at: t0)
          .apply(frame('{"type":"responding","turn_id":"t2"}'), at: t0)
          .apply(
            frame(
              '{"type":"ui_delta","turn_id":"t2","format":"openui","mode":"patch",'
              r'"delta":"b = null\n"}',
            ),
            at: t0,
          );
      expect(conversation.turns.last.ui?.content, 'a = Text("One")\nc = Text("Three")');

      conversation = conversation.apply(
        frame(
          '{"type":"ui_delta","turn_id":"t2","format":"openui","mode":"patch",'
          r'"delta":"a = Text(\"Updated\")\nd = Text(\"Four\")\n"}',
        ),
        at: t0,
      );
      expect(
        conversation.turns.last.ui?.content,
        'a = Text("Updated")\nc = Text("Three")\nd = Text("Four")',
      );
      expect(
        conversation.turns.first.ui?.content,
        'a = Text("One")\nb = Text("Two")\nc = Text("Three")',
      );
    });
  });
}
