import 'dart:convert';

import 'package:test/test.dart';
import 'package:stream_agents/src/core/core.dart';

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

void main() {
  group('Conversation', () {
    test('a reply arrives one delta at a time', () {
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
    });

    test('keeps the turn id while the turn grows, so a list keyed by it keeps the row', () {
      final conversation = const Conversation()
          .apply(frame('{"type":"responding","turn_id":"t1"}'))
          .apply(frame('{"type":"response_delta","turn_id":"t1","text":"a"}'))
          .apply(frame('{"type":"response_delta","turn_id":"t1","text":"b"}'));

      expect(conversation.turns.map((turn) => turn.id), ['t1']);
    });

    test('a delta for a turn nobody saw begin still lands', () {
      final conversation = const Conversation().apply(
        frame('{"type":"response_delta","turn_id":"t9","text":"mid"}'),
      );

      expect(conversation.turns.map((turn) => turn.text), ['mid']);
      expect(conversation.turns.last.speaker.isAgent, isTrue);
    });

    test('a spoken turn with no final text keeps what was streamed', () {
      final conversation = const Conversation()
          .apply(frame('{"type":"responding","turn_id":"t1"}'))
          .apply(frame('{"type":"response_delta","turn_id":"t1","text":"Sure."}'))
          .apply(frame('{"type":"responded","turn_id":"t1","text":""}'));

      expect(conversation.turns.map((turn) => turn.text), ['Sure.']);
    });

    test('what was heard on a call becomes a participant turn', () {
      final conversation = const Conversation().apply(
        frame(
          '{"type":"heard","participant":{"id":"p1","user_id":"u1","name":"Alice"},'
          '"text":"what are your hours","language":"en"}',
        ),
      );

      expect(conversation.turns, hasLength(1));
      expect(conversation.turns.single.text, 'what are your hours');
      final speaker = conversation.turns.single.speaker;
      expect(speaker, isA<ParticipantSpeaker>());
      expect((speaker as ParticipantSpeaker).participant?.display, 'Alice');
    });

    test('typing something is not shown twice when the router echoes it', () {
      final conversation = const Conversation()
          .said('what are your hours')
          .apply(heardTyped('what are your hours'));

      expect(conversation.turns, hasLength(1));
    });

    test('a line said twice on a call is shown twice', () {
      final conversation = const Conversation()
          .apply(frame('{"type":"heard","participant":{},"text":"yes"}'))
          .apply(frame('{"type":"heard","participant":{},"text":"yes"}'));

      expect(conversation.turns.map((turn) => turn.text), ['yes', 'yes']);
    });

    test('a typed question said again after its echo is shown again', () {
      final conversation = const Conversation()
          .said('what are your hours')
          .apply(heardTyped('what are your hours'))
          .apply(heardBy('Alice', 'what are your hours'));

      expect(conversation.turns.map((turn) => turn.text), [
        'what are your hours',
        'what are your hours',
      ]);
    });

    test('a question typed twice before its echo is shown twice', () {
      final conversation = const Conversation()
          .said('what are your hours')
          .said('what are your hours')
          .apply(heardTyped('what are your hours'))
          .apply(heardTyped('what are your hours'));

      expect(conversation.turns.map((turn) => turn.text), [
        'what are your hours',
        'what are your hours',
      ]);
    });

    test('a question typed before the agent answered is not what is heard after it', () {
      final conversation = const Conversation()
          .said('yes')
          .apply(respondingTo('yes', turn: 't1'))
          .apply(frame('{"type":"heard","participant":{},"text":"yes"}'));

      expect(conversation.turns.map((turn) => turn.text), ['yes', '', 'yes']);
    });

    test('a question typed on a call shows once when the reply begins before its echo', () {
      final conversation = const Conversation()
          .said('what are your hours')
          .said('and on sundays')
          .apply(heardTyped('what are your hours'))
          .apply(respondingTo('what are your hours', turn: 't1'))
          .apply(heardTyped('and on sundays'))
          .apply(respondingTo('and on sundays', turn: 't2'));

      expect(typedOrHeard(conversation), ['what are your hours', 'and on sundays']);
    });

    test('a question typed on a call shows once when a second is echoed first', () {
      final conversation = const Conversation()
          .said('is the pool open')
          .said('until when')
          .apply(heardTyped('is the pool open'))
          .apply(heardTyped('until when'))
          .apply(respondingTo('is the pool open', turn: 't1'))
          .apply(respondingTo('until when', turn: 't2'));

      expect(typedOrHeard(conversation), ['is the pool open', 'until when']);
    });

    test('the same words typed twice on a call show twice', () {
      final conversation = const Conversation()
          .said('yes')
          .said('yes')
          .apply(heardTyped('yes'))
          .apply(respondingTo('yes', turn: 't1'))
          .apply(heardTyped('yes'))
          .apply(respondingTo('yes', turn: 't2'));

      expect(typedOrHeard(conversation), ['yes', 'yes']);
    });

    test(
      'a question typed on a call shows once when a reply carrying on comes before its echo',
      () {
        final conversation = const Conversation()
            .said('book it')
            .apply(frame('{"type":"responding","turn_id":"t1","prompt":""}'))
            .apply(heardTyped('book it'));

        expect(typedOrHeard(conversation), ['book it']);
      },
    );

    test('a question carrying what was done in a card is echoed once on a call', () {
      final conversation = const Conversation()
          .said('Book Kaneo')
          .apply(heardTyped(cardNote('Book Kaneo')))
          .apply(respondingTo(cardNote('Book Kaneo'), turn: 't1'))
          .apply(frame('{"type":"responded","turn_id":"t1","text":"Booked."}'))
          .apply(heardBy('Alice', 'Book Kaneo'));

      expect(typedOrHeard(conversation), ['Book Kaneo', 'Book Kaneo']);
    });

    test('a question carrying what was done in a card is answered in writing', () {
      final conversation = const Conversation()
          .said('pick the blue one')
          .apply(respondingTo(cardNote('pick the blue one'), turn: 't1'))
          .apply(frame('{"type":"responded","turn_id":"t1","text":"Done."}'))
          .apply(heardBy('Alice', 'pick the blue one'));

      expect(typedOrHeard(conversation), ['pick the blue one', 'pick the blue one']);
    });

    test('a question typed with a space after it is still the one a card note follows', () {
      final conversation = const Conversation()
          .said('table by the window')
          .apply(heardTyped(cardNote('table by the window ')))
          .apply(respondingTo(cardNote('table by the window '), turn: 't1'));

      expect(typedOrHeard(conversation), ['table by the window']);
    });

    test('words that only begin like a typed question are a line of their own', () {
      final conversation = const Conversation()
          .said('book')
          .apply(heardBy('Alice', 'book a table for two'));

      expect(typedOrHeard(conversation), ['book', 'book a table for two']);
    });

    test('a question taken back leaves the conversation as it was', () {
      final asked = const Conversation().said('what are your hours');

      expect(asked.withoutTurn(asked.turns.single.id), const Conversation());
    });

    test('a delegated skill is named while it runs', () {
      var conversation = const Conversation().apply(
        frame('{"type":"delegated","task_id":"k1","skill":"lookup_order"}'),
      );
      expect(conversation.state, const Working(['lookup_order']));

      conversation = conversation.apply(
        frame(
          '{"type":"task_settled","evidence":null,"task_id":"k1","skill":"lookup_order",'
          '"text":"done","question":"","elapsed_ms":12,"error":""}',
        ),
      );
      expect(conversation.state, ConversationState.responding);
    });

    test('two skills at once both show until both settle', () {
      var conversation = const Conversation()
          .apply(frame('{"type":"delegated","task_id":"k1","skill":"think"}'))
          .apply(frame('{"type":"delegated","task_id":"k2","skill":"recall"}'));
      expect(conversation.state, const Working(['think', 'recall']));

      conversation = conversation.apply(
        frame('{"type":"task_settled","task_id":"k1","skill":"think"}'),
      );
      expect(conversation.state, const Working(['recall']));
    });

    test('a skill still running shows once the reply about it ends, until it settles', () {
      var conversation = const Conversation()
          .apply(frame('{"type":"responding","turn_id":"t1"}'))
          .apply(frame('{"type":"delegated","task_id":"k1","skill":"think","turn_id":"t1"}'))
          .apply(frame('{"type":"response_delta","turn_id":"t1","text":"On it."}'));
      expect(conversation.state, ConversationState.responding);

      conversation = conversation.apply(
        frame('{"type":"responded","turn_id":"t1","text":"On it.","pending_work":true}'),
      );
      expect(conversation.state, const Working(['think']));

      conversation = conversation.apply(
        frame('{"type":"task_settled","task_id":"k1","skill":"think","text":"found it"}'),
      );
      expect(conversation.state, ConversationState.responding);
    });

    test('settling one of two runs of a skill leaves the other running', () {
      var conversation = const Conversation()
          .apply(frame('{"type":"delegated","task_id":"k1","skill":"lookup_order"}'))
          .apply(frame('{"type":"delegated","task_id":"k2","skill":"lookup_order"}'))
          .apply(frame('{"type":"task_settled","task_id":"k1","skill":"lookup_order"}'));
      expect(conversation.state, const Working(['lookup_order']));

      // A third request, refused before it was handed over, settles with no task.
      conversation = conversation.apply(
        frame(
          '{"type":"task_settled","task_id":"","skill":"lookup_order","error":"no such order"}',
        ),
      );
      expect(conversation.state, const Working(['lookup_order']));

      conversation = conversation.apply(
        frame('{"type":"task_settled","task_id":"k2","skill":"lookup_order","text":"shipped"}'),
      );
      expect(conversation.state, ConversationState.responding);
    });

    test('the last skill settling waits for a reply only when the agent owes one', () {
      ConversationState settled(String frameJson) => const Conversation()
          .apply(frame('{"type":"responding","turn_id":"t1"}'))
          .apply(frame('{"type":"delegated","task_id":"k1","skill":"think","turn_id":"t1"}'))
          .apply(frame('{"type":"responded","turn_id":"t1","text":"On it."}'))
          .apply(frame(frameJson))
          .state;

      // An answer, a question or the news that none is coming is told in a reply.
      for (final owed in [
        '{"type":"task_settled","task_id":"k1","skill":"think","text":"found it"}',
        '{"type":"task_settled","task_id":"k1","skill":"think","question":"Which order?"}',
        '{"type":"task_settled","task_id":"k1","skill":"think","error":"timed out"}',
        '{"type":"task_cancelled","task_id":"k1","skill":"think","reason":"deadline"}',
      ]) {
        expect(settled(owed), ConversationState.responding, reason: owed);
      }
      // Nothing to tell, or the premise gone: no reply follows.
      for (final quiet in [
        '{"type":"task_settled","task_id":"k1","skill":"think","text":"","question":"","error":""}',
        '{"type":"task_cancelled","task_id":"k1","skill":"think","reason":"superseded"}',
        '{"type":"task_cancelled","task_id":"k1","skill":"think","reason":"dropped"}',
      ]) {
        expect(settled(quiet), ConversationState.idle, reason: quiet);
      }

      // A reply being written when it settles carries on.
      final writing = const Conversation()
          .apply(frame('{"type":"delegated","task_id":"k1","skill":"think","turn_id":"t1"}'))
          .apply(frame('{"type":"responding","turn_id":"t2"}'))
          .apply(frame('{"type":"response_delta","turn_id":"t2","text":"Meanwhile"}'))
          .apply(
            frame('{"type":"task_cancelled","task_id":"k1","skill":"think","reason":"dropped"}'),
          );
      expect(writing.state, ConversationState.responding);
    });

    test('stopping a reply that handed work to a skill leaves the agent idle', () {
      // Stopping cuts the reply and cancels the work it handed over, which settles after.
      for (final stopped in [
        ['{"type":"response_delta","turn_id":"t1","text":"On it."}'],
        ['{"type":"responded","turn_id":"t1","text":"On it."}'],
      ]) {
        final conversation = [
          '{"type":"responding","turn_id":"t1"}',
          '{"type":"delegated","task_id":"k1","skill":"think","turn_id":"t1"}',
          ...stopped,
          '{"type":"interrupted","turn_id":"t1"}',
          '{"type":"task_cancelled","task_id":"k1","skill":"think","reason":"superseded"}',
        ].fold(const Conversation(), (conversation, json) => conversation.apply(frame(json)));

        expect(conversation.state, ConversationState.idle, reason: stopped.single);
      }
    });

    test('somebody talking while a skill runs goes back to it once heard or cut off', () {
      var conversation = const Conversation()
          .apply(frame('{"type":"delegated","task_id":"k1","skill":"think"}'))
          .apply(frame('{"type":"hearing","text":"any"}'));
      expect(conversation.state, ConversationState.listening);

      conversation = conversation.apply(
        frame('{"type":"heard","participant":{},"text":"any news?"}'),
      );
      expect(conversation.state, const Working(['think']));

      conversation = conversation
          .apply(frame('{"type":"responding","turn_id":"t2"}'))
          .apply(frame('{"type":"interrupted","turn_id":"t2"}'));
      expect(conversation.state, const Working(['think']));
    });

    test('a question typed while a skill runs goes back to it once the router echoes it', () {
      final conversation = const Conversation()
          .apply(frame('{"type":"delegated","task_id":"k1","skill":"think"}'))
          .said('any news?')
          .apply(heardTyped('any news?'));

      expect(conversation.turns, hasLength(1));
      expect(conversation.state, const Working(['think']));
    });

    test('a settle for a task never handed over here changes nothing', () {
      // Handed over before this screen attached, while another run of the same skill goes on.
      final running = const Conversation()
          .apply(frame('{"type":"delegated","task_id":"k2","skill":"lookup_order"}'))
          .apply(frame('{"type":"task_settled","task_id":"k0","skill":"lookup_order"}'));
      expect(running.state, const Working(['lookup_order']));

      final idle = const Conversation().apply(
        frame('{"type":"task_settled","task_id":"k0","skill":"lookup_order"}'),
      );
      expect(idle.state, ConversationState.idle);
    });

    test('a task settling once the conversation was ended here keeps it over', () {
      final conversation = const Conversation()
          .apply(frame('{"type":"delegated","task_id":"k1","skill":"think"}'))
          .withState(ConversationState.ended)
          .apply(frame('{"type":"task_settled","task_id":"k1","skill":"think","text":"found"}'));

      expect(conversation.state, ConversationState.ended);
    });

    test('a skill settling while somebody talks or a reply is written leaves that be', () {
      final talking = const Conversation()
          .apply(frame('{"type":"delegated","task_id":"k1","skill":"think"}'))
          .apply(frame('{"type":"delegated","task_id":"k2","skill":"recall"}'))
          .apply(frame('{"type":"hearing","text":"any"}'));
      expect(
        talking
            .apply(frame('{"type":"task_settled","task_id":"k1","skill":"think","text":"x"}'))
            .state,
        ConversationState.listening,
      );
      expect(
        talking
            .apply(frame('{"type":"task_settled","task_id":"k1","skill":"think","text":"x"}'))
            .apply(frame('{"type":"task_settled","task_id":"k2","skill":"recall","text":"y"}'))
            .state,
        ConversationState.listening,
      );

      final writing = const Conversation()
          .apply(frame('{"type":"delegated","task_id":"k1","skill":"think"}'))
          .apply(frame('{"type":"delegated","task_id":"k2","skill":"recall"}'))
          .apply(frame('{"type":"responding","turn_id":"t2"}'))
          .apply(frame('{"type":"response_delta","turn_id":"t2","text":"Meanwhile"}'))
          .apply(frame('{"type":"task_settled","task_id":"k1","skill":"think","text":"x"}'));
      expect(writing.state, ConversationState.responding);
      expect(
        writing.apply(frame('{"type":"responded","turn_id":"t2","text":"Meanwhile"}')).state,
        const Working(['recall']),
      );
    });

    test('a holder keeps a settle that changes only what is running', () {
      final held = LiveValueController(
        const Conversation()
            .apply(frame('{"type":"delegated","task_id":"k1","skill":"think"}'))
            .apply(frame('{"type":"responding","turn_id":"t2"}'))
            .apply(frame('{"type":"response_delta","turn_id":"t2","text":"Meanwhile"}')),
      );

      held.value = held.value.apply(
        frame('{"type":"task_cancelled","task_id":"k1","skill":"think","reason":"dropped"}'),
      );
      held.value = held.value.apply(
        frame('{"type":"responded","turn_id":"t2","text":"Meanwhile"}'),
      );

      expect(held.value.state, ConversationState.idle);
    });

    test('ui_delta and ui_completed fold onto the turn and merge openui patches', () {
      var conversation = const Conversation()
          .apply(frame('{"type":"responding","turn_id":"t1"}'))
          .apply(frame('{"type":"response_delta","turn_id":"t1","text":"Table at 19:15."}'))
          .apply(
            frame(
              '{"type":"ui_delta","turn_id":"t1","format":"openui",'
              r'"delta":"$party = 2\nroot = Card([hdr])\n"}',
            ),
          );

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
    });

    test('a patch with no UI before it in this transcript is left to Chat\'s merged copy', () {
      // After a reload the socket's transcript starts empty, while the router merged the patch
      // onto the card it remembers: the bare patch has no root and would blank the card.
      final conversation = const Conversation()
          .apply(frame('{"type":"responding","turn_id":"t9"}'))
          .apply(
            frame(
              '{"type":"ui_delta","turn_id":"t9","format":"openui","mode":"patch",'
              r'"delta":"$party = 4"}',
            ),
          )
          .apply(
            frame(
              '{"type":"ui_completed","turn_id":"t9","format":"openui","mode":"patch",'
              r'"content":"$party = 4"}',
            ),
          );

      expect(conversation.turns.single.ui, isNull);
    });

    test('a patch delta that leaves the card as it was is still kept, so the next one lands', () {
      // Folded the way AgentSession folds the socket: a controller that skips equal values. The
      // router can send an identifier before its `=`, which merges to the same card.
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
    });

    test('a value shows once its line ends, never a gauge reading 8 before 86', () {
      var conversation = const Conversation()
          .apply(frame('{"type":"responding","turn_id":"t1"}'))
          .apply(
            frame(
              '{"type":"ui_delta","turn_id":"t1","format":"openui",'
              r'"delta":"root = Card([gauge])\ngauge = Gauge(8"}',
            ),
          );
      expect(conversation.turns.single.ui?.content, 'root = Card([gauge])');

      conversation = conversation.apply(
        frame('{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"6)"}'),
      );
      expect(conversation.turns.single.ui?.content, 'root = Card([gauge])');

      conversation = conversation.apply(
        frame(r'{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"\n"}'),
      );
      expect(conversation.turns.single.ui?.content, 'root = Card([gauge])\ngauge = Gauge(86)');
      expect(conversation.turns.single.ui?.isStreaming, isTrue);
    });

    test('a statement over several lines shows once it closes', () {
      var conversation = const Conversation().apply(
        frame(
          '{"type":"ui_delta","turn_id":"t1","format":"openui",'
          r'"delta":"root = Card([map])\n\n// the stops\nmap = TripMap([\n  {name: \"Kaneo\"},\n"}',
        ),
      );
      expect(conversation.turns.single.ui?.content, 'root = Card([map])');

      conversation = conversation.apply(
        frame(r'{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"])\n"}'),
      );
      expect(
        conversation.turns.single.ui?.content,
        'root = Card([map])\nmap = TripMap([\n  {name: "Kaneo"},\n])',
      );
    });

    test('a turn has no UI until one of its statements is finished', () {
      var conversation = const Conversation()
          .apply(frame('{"type":"responding","turn_id":"t1"}'))
          .apply(
            frame('{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"root = Card(["}'),
          );
      expect(conversation.turns.single.ui, isNull);

      conversation = conversation.apply(
        frame(r'{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"hdr])\n"}'),
      );
      expect(conversation.turns.single.ui?.content, 'root = Card([hdr])');
    });

    test('a streaming patch merges only its finished statements onto the card before it', () {
      var conversation = const Conversation()
          .apply(
            frame(
              '{"type":"ui_completed","turn_id":"t1","format":"openui",'
              r'"content":"$party = 2\nroot = Card([hdr])\nhdr = CardHeader(\"Kaneo\")"}',
            ),
          )
          .apply(frame('{"type":"responding","turn_id":"t2"}'))
          .apply(
            frame(
              '{"type":"ui_delta","turn_id":"t2","format":"openui","mode":"patch",'
              r'"delta":"$party = 4"}',
            ),
          );
      // Nothing of the patch is finished: the new turn shows no UI, not the card before it.
      expect(conversation.turns.last.ui, isNull);

      conversation = conversation.apply(
        frame(
          '{"type":"ui_delta","turn_id":"t2","format":"openui","mode":"patch",'
          r'"delta":"\nhdr = CardHeader(\"Ka"}',
        ),
      );
      expect(
        conversation.turns.last.ui?.content,
        '\$party = 4\nroot = Card([hdr])\nhdr = CardHeader("Kaneo")',
      );
    });

    test('an interrupted turn settles its UI, its last statement shown once it closed', () {
      // An interrupted reply never gets ui_completed: the router drops the block with the turn.
      var conversation = const Conversation()
          .apply(frame('{"type":"responding","turn_id":"t1"}'))
          .apply(
            frame(
              '{"type":"ui_delta","turn_id":"t1","format":"openui",'
              r'"delta":"root = Card([hdr])\nhdr = CardHeader(\"Kaneo\")"}',
            ),
          );
      expect(conversation.turns.single.ui?.content, 'root = Card([hdr])');

      conversation = conversation.apply(frame('{"type":"interrupted","turn_id":"t1"}'));
      expect(conversation.turns.single.ui?.isStreaming, isFalse);
      expect(
        conversation.turns.single.ui?.content,
        'root = Card([hdr])\nhdr = CardHeader("Kaneo")',
      );
    });

    Conversation after(List<String> frames) =>
        frames.fold(const Conversation(), (conversation, json) => conversation.apply(frame(json)));
    const kaneo = r'$party = 2\nroot = Card([hdr])\nhdr = CardHeader(\"Kaneo\")';
    const mira = r'root = Card([hdr])\nhdr = CardHeader(\"Mira\")';
    const kaneoFor4 = '\$party = 4\nroot = Card([hdr])\nhdr = CardHeader("Kaneo")';

    test('a late patch for an older turn merges onto the card before that turn', () {
      // The router can send an older turn's UI after a newer turn has its own card.
      final conversation = after([
        '{"type":"responding","turn_id":"t1"}',
        '{"type":"ui_completed","turn_id":"t1","format":"openui","content":"$kaneo"}',
        '{"type":"responding","turn_id":"t2"}',
        '{"type":"responding","turn_id":"t3"}',
        '{"type":"ui_completed","turn_id":"t3","format":"openui","content":"$mira"}',
        r'{"type":"ui_completed","turn_id":"t2","format":"openui","mode":"patch",'
            r'"content":"$party = 4"}',
      ]);

      expect(conversation.turns[1].ui?.content, kaneoFor4);
      expect(conversation.turns[2].ui?.content, 'root = Card([hdr])\nhdr = CardHeader("Mira")');
    });

    test('an OpenUI patch after an A2UI card sets no UI', () {
      // The router's base is the A2UI card, which takes no patch, not the OpenUI one before it.
      final conversation = after([
        '{"type":"responding","turn_id":"t1"}',
        '{"type":"ui_completed","turn_id":"t1","format":"openui","content":"$kaneo"}',
        '{"type":"responding","turn_id":"t2"}',
        r'{"type":"ui_completed","turn_id":"t2","format":"a2ui",'
            r'"content":"{\"createSurface\":{}}"}',
        '{"type":"responding","turn_id":"t3"}',
        r'{"type":"ui_completed","turn_id":"t3","format":"openui","mode":"patch",'
            r'"content":"$party = 4"}',
      ]);

      expect(conversation.turns[2].ui, isNull);
    });

    test('an interrupted card settles and still shows', () {
      final conversation = after([
        '{"type":"responding","turn_id":"t1"}',
        r'{"type":"ui_delta","turn_id":"t1","format":"a2ui","delta":"[{\"createSurface\":{}}]"}',
        '{"type":"interrupted","turn_id":"t1"}',
      ]);

      expect(conversation.turns.single.ui?.format, 'a2ui');
      expect(conversation.turns.single.ui?.isStreaming, isFalse);
      expect(conversation.turns.single.ui?.content, '[{"createSurface":{}}]');
    });

    test('a later patch skips a card that was interrupted while it streamed', () {
      // The router never takes a reply it cut off as the base of a patch.
      final conversation = after([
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
      ]);

      expect(conversation.turns[2].ui?.content, kaneoFor4);
    });

    test('a second patch merges onto the card the first patch made', () {
      final conversation = after([
        '{"type":"responding","turn_id":"t1"}',
        '{"type":"ui_completed","turn_id":"t1","format":"openui","content":"$kaneo"}',
        '{"type":"responding","turn_id":"t2"}',
        r'{"type":"ui_completed","turn_id":"t2","format":"openui","mode":"patch",'
            r'"content":"$party = 4"}',
        '{"type":"responding","turn_id":"t3"}',
        r'{"type":"ui_completed","turn_id":"t3","format":"openui","mode":"patch",'
            r'"content":"hdr = CardHeader(\"Mira\")"}',
      ]);

      expect(
        conversation.turns[2].ui?.content,
        '\$party = 4\nroot = Card([hdr])\nhdr = CardHeader("Mira")',
      );
    });

    test('a card completed before its reply was cut off is not the base of a later patch', () {
      final conversation = after([
        '{"type":"responding","turn_id":"t1"}',
        '{"type":"ui_completed","turn_id":"t1","format":"openui","content":"$kaneo"}',
        '{"type":"responding","turn_id":"t2"}',
        '{"type":"ui_completed","turn_id":"t2","format":"openui","content":"$mira"}',
        '{"type":"interrupted","turn_id":"t2"}',
        '{"type":"responding","turn_id":"t3"}',
        r'{"type":"ui_completed","turn_id":"t3","format":"openui","mode":"patch",'
            r'"content":"$party = 4"}',
      ]);

      expect(conversation.turns[1].ui?.content, 'root = Card([hdr])\nhdr = CardHeader("Mira")');
      expect(conversation.turns[2].ui?.content, kaneoFor4);
    });

    test('a card still streaming is not the base of a patch', () {
      final conversation = after([
        '{"type":"responding","turn_id":"t1"}',
        '{"type":"ui_completed","turn_id":"t1","format":"openui","content":"$kaneo"}',
        '{"type":"responding","turn_id":"t2"}',
        r'{"type":"ui_delta","turn_id":"t2","format":"openui",'
            r'"delta":"root = Card([hdr])\nhdr = CardHeader(\"Mira\")\n"}',
        '{"type":"responding","turn_id":"t3"}',
        r'{"type":"ui_completed","turn_id":"t3","format":"openui","mode":"patch",'
            r'"content":"$party = 4"}',
      ]);

      expect(conversation.turns[2].ui?.content, kaneoFor4);
    });

    test('an interruption that changes only what is cut off still reaches a holder', () {
      // A holder skips a value equal to the one it has, as AgentSession's does, so an
      // interruption arriving once the person already spoke must not compare equal.
      final held = LiveValueController(
        after([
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
    });

    test('a card with nothing in it is not the base of a patch', () {
      // The router takes only a UI with content as the base.
      final conversation = after([
        '{"type":"responding","turn_id":"t1"}',
        '{"type":"ui_completed","turn_id":"t1","format":"openui","content":"$kaneo"}',
        '{"type":"responding","turn_id":"t2"}',
        '{"type":"ui_completed","turn_id":"t2","format":"a2ui","content":""}',
        '{"type":"responding","turn_id":"t3"}',
        r'{"type":"ui_completed","turn_id":"t3","format":"openui","mode":"patch",'
            r'"content":"$party = 4"}',
      ]);

      expect(conversation.turns[2].ui?.content, kaneoFor4);
    });

    test('a patch whose base turns out to take no patch drops the preview it merged', () {
      // The router merged nothing, so Stream Chat's copy is the one to show.
      var conversation = after([
        '{"type":"responding","turn_id":"t1"}',
        r'{"type":"ui_completed","turn_id":"t1","format":"openui",'
            r'"content":"$party = 2\nroot = Card([hdr])"}',
        '{"type":"responding","turn_id":"t2"}',
        '{"type":"responding","turn_id":"t3"}',
        r'{"type":"ui_delta","turn_id":"t3","format":"openui","mode":"patch",'
            r'"delta":"$party = 4\n"}',
      ]);
      expect(conversation.turns[2].ui?.content, '\$party = 4\nroot = Card([hdr])');

      conversation = conversation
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

      expect(conversation.turns[2].ui, isNull);
    });

    test('a turn that ends in the middle of a statement settles without it', () {
      final conversation = const Conversation()
          .apply(frame('{"type":"responding","turn_id":"t1"}'))
          .apply(
            frame(
              '{"type":"ui_delta","turn_id":"t1","format":"openui",'
              r'"delta":"root = Card([hdr, tip])\nhdr = CardHeader(\"Ka"}',
            ),
          )
          .apply(frame('{"type":"responded","turn_id":"t1","text":""}'));

      expect(conversation.turns.single.ui?.isStreaming, isFalse);
      expect(conversation.turns.single.ui?.content, 'root = Card([hdr, tip])');
    });

    test('a task settling after the agent left keeps the conversation over', () {
      final conversation = const Conversation()
          .apply(frame('{"type":"left","at":"2026-09-02T17:05:00Z"}'))
          .apply(frame('{"type":"task_settled","task_id":"k1","skill":"think"}'));

      expect(conversation.state, ConversationState.ended);
    });

    test('typing with spaces around it is not shown twice when the router echoes it', () {
      final conversation = const Conversation()
          .said('what are your hours')
          .apply(heardTyped('what are your hours\n'));

      expect(conversation.turns, hasLength(1));
    });

    test('the conversation ends when the agent leaves', () {
      final conversation = const Conversation().apply(
        frame('{"type":"left","at":"2026-09-02T17:05:00Z"}'),
      );

      expect(conversation.state, ConversationState.ended);
    });

    test('a reported failure is kept rather than thrown', () {
      final conversation = const Conversation().apply(
        frame('{"type":"error","context":"tts","error":"the voice is unknown"}'),
      );

      expect(
        conversation.failure,
        ReportedException(context: 'tts', message: 'the voice is unknown'),
      );
    });

    test('a reported failure keeps the code a program branches on', () {
      final conversation = const Conversation().apply(
        frame('{"type":"error","context":"llm","code":"invalid_image","error":"unreadable"}'),
      );

      expect(
        conversation.failure,
        isA<ReportedException>().having((failure) => failure.code, 'code', 'invalid_image'),
      );
    });

    test('a reported failure with no words says what the report names', () {
      final conversation = const Conversation().apply(
        frame('{"type":"error","context":"llm","code":"rate_limited"}'),
      );

      expect(
        conversation.failure,
        isA<ReportedException>().having(
          (failure) => failure.message,
          'message',
          'the agent reported a failure in llm (rate_limited)',
        ),
      );
    });

    test('the same failure reported twice is equal', () {
      const report = '{"type":"error","context":"tts","code":"x","error":"the voice is unknown"}';

      expect(const Conversation().apply(frame(report)), const Conversation().apply(frame(report)));
    });

    test('a new question clears the failure', () {
      final failed = Conversation(failure: ReportedException(message: 'the voice is unknown'));

      expect(failed.said('try again').failure, isNull);
    });

    test('a reply beginning clears the failure', () {
      final failed = Conversation(failure: ReportedException(message: 'the voice is unknown'));

      expect(failed.apply(frame('{"type":"responding","turn_id":"t2"}')).failure, isNull);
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

    test('text being written keeps the failure', () {
      final failed = Conversation(failure: ReportedException(message: 'the voice is unknown'));

      expect(
        failed.apply(frame('{"type":"response_delta","turn_id":"t1","text":"."}')).failure,
        ReportedException(message: 'the voice is unknown'),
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

      Conversation play(List<String> frames, {Conversation from = const Conversation()}) =>
          frames.fold(from, (conversation, json) => conversation.apply(frame(json)));

      test('is still being answered', () {
        expect(play(owed).state, ConversationState.responding);
      });

      test('is done once the turn that carries it on begins', () {
        final carried = play([...owed, '{"type":"responding","turn_id":"t2"}']);

        expect(carried.turns.map((turn) => (turn.id, turn.isDone)), [('t1', true), ('t2', false)]);
      });

      test('is being answered again once somebody stops talking over it', () {
        final heard = play([
          ...owed,
          '{"type":"hearing"}',
          '{"type":"heard","participant":{},"text":"Take your time."}',
        ]);

        expect(heard.state, ConversationState.responding);
      });

      test('is done once its only call was stopped', () {
        final stopped = play([
          ...owed,
          '{"type":"tool_call.started","tool_call_id":"c1","tool":"weather","turn_id":"t1",'
              '"status":"in_progress"}',
          '{"type":"tool_call.finished","tool_call_id":"c1","tool":"weather","turn_id":"t1",'
              '"status":"cancelled"}',
        ]);

        expect(stopped.turns.single.isDone, isTrue);
      });

      test('rests once its only call was stopped', () {
        final stopped = play([
          ...owed,
          '{"type":"tool_call.started","tool_call_id":"c1","tool":"weather","turn_id":"t1",'
              '"status":"in_progress"}',
          '{"type":"tool_call.finished","tool_call_id":"c1","tool":"weather","turn_id":"t1",'
              '"status":"cancelled"}',
        ]);

        expect(stopped.state, ConversationState.idle);
      });

      test('is still being answered while another of its calls runs', () {
        final oneStopped = play([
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
        final declined = play([
          ...owed,
          '{"type":"tool_call.started","tool_call_id":"c1","tool":"weather","turn_id":"t1",'
              '"status":"waiting"}',
          '{"type":"tool_call.finished","tool_call_id":"c1","tool":"weather","turn_id":"t1",'
              '"status":"cancelled","rejected_at":"2026-12-04T10:00:00Z"}',
        ]);

        expect(declined.state, ConversationState.responding);
      });

      test('is done when its only call was stopped before it responded', () {
        final stopped = play([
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
        final stopped = play([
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
        final carried = play([
          ...owed,
          '{"type":"tool_call.started","tool_call_id":"c2","tool":"weather","turn_id":"t2",'
              '"status":"in_progress"}',
          '{"type":"responding","turn_id":"t2"}',
        ]);

        expect(carried.turns.first.isDone, isTrue);
      });

      test('stays open when the responding of a turn already done comes again', () {
        final again = play([
          '{"type":"responding","turn_id":"t0"}',
          '{"pending_work":false,"type":"responded","turn_id":"t0","text":"Hi."}',
          ...owed,
          '{"type":"responding","turn_id":"t0"}',
        ]);

        expect(again.turns.map((turn) => (turn.id, turn.isDone)), [('t0', true), ('t1', false)]);
      });

      test('rests once the skill it waited on settles with nothing to tell', () {
        final settled = play([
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
        final running = play([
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
        final settled = play([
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
        final again = play([...owed, '{"type":"responding","turn_id":"t1"}']);

        expect(again.turns.single.isDone, isFalse);
      });

      test('is still being answered once a skill settles with nothing to tell after its call '
          'ran', () {
        final ran = play([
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
        final resumed = play([...owed, '{"type":"resumed","cursor":"r5","complete":false}']);

        expect(resumed.turns.single.isDone, isTrue);
      });

      test('is done when a model failure ends it', () {
        final failed = play([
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
    });

    test('an event this SDK has never heard of changes nothing', () {
      final before = const Conversation().apply(frame('{"type":"responding","turn_id":"t1"}'));

      final after = before.apply(frame('{"type":"astonished","turn_id":"t1","degree":11}'));

      expect(identical(after, before), isTrue);
    });

    group('lines said as written', () {
      Conversation fold(List<String> frames) => frames.fold(
        const Conversation(),
        (conversation, json) => conversation.apply(frame(json)),
      );

      test('a line the agent says as written is its finished turn', () {
        final conversation = fold([
          '{"type":"said","turn_id":"say-1764500000000000001",'
              '"text":"Hi, this is the travel desk. Where to?","purpose":"greeting"}',
          '{"type":"heard","participant":{"id":"p1","user_id":"u1","name":"Alice"},'
              '"text":"Lisbon"}',
          '{"type":"said","turn_id":"say-1764500000000000002","text":"One moment."}',
        ]);

        expect(conversation.turns.map((turn) => turn.text), [
          'Hi, this is the travel desk. Where to?',
          'Lisbon',
          'One moment.',
        ]);
        expect(conversation.turns.map((turn) => turn.speaker.isAgent), [true, false, true]);
        expect(conversation.turns.first.id, 'say-1764500000000000001');
        expect(
          conversation.turns.where((turn) => turn.speaker.isAgent).map((turn) => turn.isDone),
          [true, true],
        );
      });

      test('a line cut off before any of it was heard is taken back', () {
        final conversation = fold([
          '{"type":"said","turn_id":"say-1","text":"Hi, this is the travel desk.",'
              '"purpose":"greeting"}',
          '{"type":"interrupted","turn_id":"say-1","participant":{}}',
        ]);

        expect(conversation.turns, isEmpty);
      });

      test('a line cut off while it was heard stays, finished', () {
        final conversation = fold([
          '{"type":"said","turn_id":"say-2","text":"Our hours are nine to five."}',
          '{"type":"interrupted","turn_id":"say-2",'
              '"participant":{"id":"p1","user_id":"u1","name":"Alice"},'
              '"synthesis_id":"s1","heard_ms":800}',
        ]);

        expect(conversation.turns.single.text, 'Our hours are nine to five.');
        expect(conversation.turns.single.isDone, isTrue);
      });

      test('a line cut off once the voice was speaking it stays', () {
        final conversation = fold([
          '{"type":"said","turn_id":"say-3","text":"We open at eight tomorrow."}',
          '{"type":"speaking","turn_id":"say-3","synthesis_id":"s2",'
              '"text":"We open at eight tomorrow.","at":"2026-11-30T10:00:00Z","delay_ms":0}',
          '{"type":"interrupted","turn_id":"say-3","participant":{}}',
        ]);

        expect(conversation.turns.single.text, 'We open at eight tomorrow.');
      });

      test('the voice beginning a line is a change a holder of the conversation sees', () {
        // A holder that skips equal values would otherwise miss it, and a later interruption
        // would take back a line the caller heard.
        final said = fold(['{"type":"said","turn_id":"say-4","text":"Thanks for calling."}']);

        final speaking = said.apply(
          frame(
            '{"type":"speaking","turn_id":"say-4","synthesis_id":"s3",'
            '"text":"Thanks for calling.","at":"2026-11-30T10:00:00Z","delay_ms":0}',
          ),
        );

        expect(speaking, isNot(said));
      });

      test('an interruption of a turn never seen changes nothing', () {
        final before = fold(['{"type":"said","turn_id":"say-5","text":"Hello."}']);

        final after = before.apply(frame('{"type":"interrupted","turn_id":"t9","participant":{}}'));

        expect(identical(after, before), isTrue);
      });
    });

    group('steps', () {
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

      test('a written reply keeps its thinking and tool calls in the order they happened', () {
        // The router's order: the reply is answered as waiting on its tools, which then run, and
        // their results carry it on in a turn of its own. Each call's state comes beside the
        // older tool_* frames, as the router sends both.
        final conversation = play([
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

        final turn = conversation.turns.single;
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
        // Its tools' results are still to come, in a turn of its own.
        expect(turn.isDone, isFalse);
        expect(turn.text, 'Let me look.');
      });

      test("a turn's tool calls are its call steps in order, each as last reported", () {
        final conversation = play([
          (0, '{"type":"responding","turn_id":"t1"}'),
          (1, '{"type":"reasoning_delta","turn_id":"t1","text":"Search, then the weather."}'),
          (2, callFrame('started', 'call_1', 'search', 'in_progress')),
          (3, callFrame('started', 'call_2', 'get_weather', 'in_progress')),
          (4, callFrame('finished', 'call_1', 'search', 'success')),
        ]);

        expect(conversation.turns.single.toolCalls.map((call) => (call.id, call.status)), [
          ('call_1', ToolCallStatus.success),
          ('call_2', ToolCallStatus.inProgress),
        ]);
      });

      test('calling a tool ends the round of thinking under way', () {
        final conversation = play([
          (0, '{"type":"responding","turn_id":"t1"}'),
          (100, '{"type":"reasoning_delta","turn_id":"t1","text":"I need the forecast."}'),
          (700, callFrame('started', 'call_1', 'weather', 'in_progress')),
        ]);

        final round = conversation.turns.single.steps.first as ReasoningStep;
        expect(round.isStreaming, isFalse);
        expect(round.duration, const Duration(milliseconds: 700));
      });

      test('a turn that only thought has no tool calls', () {
        final conversation = play([
          (0, '{"type":"responding","turn_id":"t1"}'),
          (1, '{"type":"reasoning_delta","turn_id":"t1","text":"Nothing to look up."}'),
        ]);

        expect(conversation.turns.single.toolCalls, isEmpty);
      });

      test('the older tool frames alone show no call', () {
        final conversation = play([
          (0, '{"type":"responding","turn_id":"t1"}'),
          (1, startedFrame('call_1', 'weather')),
          (
            2,
            '{"type":"tool_ran","tool_call_id":"call_1","turn_id":"t1","tool":"weather",'
                '"arguments":"{}","result":"sunny","files":[],"error":""}',
          ),
        ]);

        expect(conversation.turns.single.steps, isEmpty);
      });

      test("a call's later frame for a turn never seen starts no turn", () {
        // As when watching starts partway through a call.
        final conversation = play([
          (0, callFrame('progress', 'call_1', 'search', 'in_progress')),
          (1, callFrame('finished', 'call_2', 'search', 'success')),
        ]);

        expect(conversation.turns, isEmpty);
      });

      test("a call's first frame for a turn never seen starts it", () {
        final conversation = play([(0, callFrame('started', 'call_1', 'search', 'in_progress'))]);

        expect(conversation.turns.single.toolCalls.single.id, 'call_1');
      });

      test('times a round of thinking from when the model was asked, not its first words', () {
        // A model that sends its thinking in one burst, just before it writes.
        final asked = play([
          (1000, '{"type":"responding","turn_id":"t1"}'),
          (5000, '{"type":"reasoning_delta","turn_id":"t1","text":"Lisbon, "}'),
          (5001, '{"type":"reasoning_delta","turn_id":"t1","text":"this weekend."}'),
          (5250, '{"type":"response_delta","turn_id":"t1","text":"Sunny."}'),
        ]);
        final first = asked.turns.single.steps.single as ReasoningStep;
        expect(first.at, ms(1000));
        expect(first.duration, const Duration(milliseconds: 4250));
      });

      test('times a round after writing from when the model went on', () {
        // A model that sends its thinking in one burst, just before it writes.
        final asked = play([
          (1000, '{"type":"responding","turn_id":"t1"}'),
          (5000, '{"type":"reasoning_delta","turn_id":"t1","text":"Lisbon, "}'),
          (5001, '{"type":"reasoning_delta","turn_id":"t1","text":"this weekend."}'),
          (5250, '{"type":"response_delta","turn_id":"t1","text":"Sunny."}'),
        ]);

        final wentOn = play([
          (7000, '{"type":"reasoning_delta","turn_id":"t1","text":"And Sunday?"}'),
          (8000, '{"type":"response_delta","turn_id":"t1","text":" Sunday too."}'),
        ], from: asked);
        final second = wentOn.turns.single.steps.last as ReasoningStep;
        expect(second.id, 'r2');
        expect(second.at, ms(5250));
        expect(second.duration, const Duration(milliseconds: 2750));
      });

      test('a round stays open while the model thinks', () {
        final thinking = play([
          (0, '{"type":"responding","turn_id":"t1"}'),
          (300, '{"type":"reasoning_delta","turn_id":"t1","text":"A card fits."}'),
        ]);

        expect((thinking.turns.single.steps.single as ReasoningStep).isStreaming, isTrue);
      });

      test('UI being written closes the round', () {
        final thinking = play([
          (0, '{"type":"responding","turn_id":"t1"}'),
          (300, '{"type":"reasoning_delta","turn_id":"t1","text":"A card fits."}'),
        ]);

        final carding = play([
          (
            900,
            '{"type":"ui_delta","turn_id":"t1","format":"openui","mode":"replace",'
                r'"delta":"root = Card([])\n"}',
          ),
        ], from: thinking);
        final round = carding.turns.single.steps.single as ReasoningStep;
        expect(round.isStreaming, isFalse);
        expect(round.duration, const Duration(milliseconds: 900));
      });

      test('UI being written closes the round even when it names no format', () {
        final carding = play([
          (0, '{"type":"responding","turn_id":"t1"}'),
          (300, '{"type":"reasoning_delta","turn_id":"t1","text":"A card fits."}'),
          (700, '{"type":"ui_delta","turn_id":"t1","delta":"a","format":""}'),
          // The next round is timed from the UI, not from when the turn was asked.
          (900, '{"type":"reasoning_delta","turn_id":"t1","text":"Now the total."}'),
        ]);

        final [first, second] = carding.turns.single.steps.cast<ReasoningStep>();
        expect(first.isStreaming, isFalse);
        expect(first.duration, const Duration(milliseconds: 700));
        expect(second.id, 'r2');
        expect(second.at, ms(700));
        expect(carding.turns.single.ui, isNull);
      });

      test('a call shows once, even when reported again or sharing an id with a round', () {
        final conversation = play([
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

        final steps = conversation.turns.single.steps;
        expect(steps.map((step) => (step.runtimeType, step.id)), [
          (ReasoningStep, 'r1'),
          (ToolCallStep, 'r1'),
        ]);
        expect((steps.last as ToolCallStep).call.status, ToolCallStatus.success);
        expect(steps.last.at, ms(2));
      });

      test('a turn is done once it answered with nothing left to come', () {
        final answered = play([
          (0, '{"type":"responding","turn_id":"t1"}'),
          (
            1,
            '{"pending_work":false,"type":"responded","turn_id":"t1","text":"Sunny.",'
                '"time_to_first_token_ms":90}',
          ),
        ]);

        expect(answered.turns.single.isDone, isTrue);
      });

      test('a turn that answered with work still to come is not done', () {
        final waiting = play([
          (0, '{"type":"responding","turn_id":"t1"}'),
          (
            1,
            '{"pending_work":true,"type":"responded","turn_id":"t1","text":"",'
                '"time_to_first_token_ms":90}',
          ),
        ]);

        expect(waiting.turns.single.isDone, isFalse);
      });

      test('a turn cut off is done, its thinking ended where it was cut', () {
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
      });

      test('thinking with no text changes nothing', () {
        final before = play([(0, '{"type":"responding","turn_id":"t1"}')]);

        final after = before.apply(frame('{"type":"reasoning_delta","turn_id":"t1","text":""}'));

        expect(identical(after, before), isTrue);
      });

      test('thinking for a turn never seen starts it', () {
        final before = play([(0, '{"type":"responding","turn_id":"t1"}')]);

        final unseen = before.apply(
          frame('{"type":"reasoning_delta","turn_id":"t2","text":"Next."}'),
          at: ms(40),
        );

        expect(unseen.turns.map((turn) => turn.id), ['t1', 't2']);
        expect((unseen.turns.last.steps.single as ReasoningStep).at, ms(40));
      });

      test('a reply the prompt injection screen refused loses its text and UI, not its steps', () {
        // Flagged, or held because the screen could not check it in time.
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
            (
              5,
              '{"type":"error","context":"llm","error":"the input was refused",'
                  '"code":"$code"}',
            ),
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
      });

      test('a reply that failed for another reason keeps what it wrote', () {
        final failed = play([
          (0, '{"type":"responding","turn_id":"t1"}'),
          (3, '{"type":"response_delta","turn_id":"t1","text":"Half"}'),
          (5, '{"type":"error","context":"tts","error":"the voice is unknown"}'),
        ]);
        expect(failed.turns.single.text, 'Half');
      });

      test('a refusal after the reply is done leaves the answer that was given', () {
        final answered = play([
          (0, '{"type":"responding","turn_id":"t1"}'),
          (
            1,
            '{"pending_work":false,"type":"responded","turn_id":"t1","text":"Sunny.",'
                '"time_to_first_token_ms":90}',
          ),
          (
            5,
            '{"type":"error","context":"llm","error":"the input was refused",'
                '"code":"prompt_injection"}',
          ),
        ]);

        expect(answered.turns.single.text, 'Sunny.');
      });
    });
  });

  group('TurnUI', () {
    test("a card's custom data names the version the model wrote it in", () {
      final conversation = const Conversation()
          .apply(frame('{"type":"responding","turn_id":"t1"}'))
          .apply(
            frame(
              '{"type":"ui_completed","turn_id":"t1","format":"a2ui","version":"0.8",'
              r'"mode":"replace","content":"{\"surface\":\"s1\"}"}',
            ),
          );

      expect(conversation.turns.single.ui?.customData, {
        'v': 1,
        'format': 'a2ui',
        'status': 'complete',
        'content': '{"surface":"s1"}',
        'version': '0.8',
      });
    });
  });

  group('AgentEvent', () {
    test('keeps an unknown event whole, with every field', () {
      final event = frame('{"type":"astonished","degree":11,"nested":{"a":[1,2]}}');

      expect(event.type, 'astonished');
      expect(event['degree'], 11);
      expect(event['nested'], {
        'a': [1, 2],
      });
    });

    test('a speech_started frame is speechStarted', () {
      expect(frame('{"type":"speech_started","line_id":"l1"}').kind, AgentEventKind.speechStarted);
    });

    test('a speech_stopped frame is speechStopped', () {
      expect(frame('{"type":"speech_stopped","line_id":"l1"}').kind, AgentEventKind.speechStopped);
    });

    test('an event the router added later keeps its name as its kind', () {
      final event = frame('{"type":"astonished"}');

      expect(event.kind, const AgentEventKind('astonished'));
    });

    test('a tool call status the router added later keeps its name', () {
      final call = frame(
        '{"type":"tool_call.progress","tool_call_id":"c1","tool":"pay","status":"paused"}',
      ).toolCallState!;

      expect(call.status, const ToolCallStatus('paused'));
    });

    test('a tool call status the router added later is not finished', () {
      final call = frame(
        '{"type":"tool_call.progress","tool_call_id":"c1","tool":"pay","status":"paused"}',
      ).toolCallState!;

      expect(call.status.isFinished, isFalse);
    });

    test('reads a tool call duration no Duration holds as none', () {
      for (final ms in ['1e400', '1e300', '-1e300', '9223372036854776.0']) {
        expect(durationOf(ms), Duration.zero, reason: ms);
      }
    });

    test('reads the longest tool call duration a Duration holds', () {
      expect(durationOf('9223372036854774'), const Duration(milliseconds: 9223372036854774));
    });

    test('reads a tool call duration in part milliseconds as whole ones', () {
      expect(durationOf('12.9'), const Duration(milliseconds: 12));
    });

    test('reads nothing out of a frame that is not an object with a type', () {
      expect(AgentEvent.tryParse('not json'), isNull);
      expect(AgentEvent.tryParse('[1,2]'), isNull);
      expect(AgentEvent.tryParse('{"text":"no type"}'), isNull);
    });

    test('a tool call decodes its arguments, which arrive as a JSON string', () {
      final call = frame(
        '{"type":"tool_call","id":"c1","name":"lookup_order",'
        r'"arguments":"{\"order_id\":\"A-1042\"}","request_id":"","turn_id":"t1"}',
      ).toolCall!;

      expect(call.name, 'lookup_order');
      expect(call.argumentValues, {'order_id': 'A-1042'});
      expect(call.turnId, 't1');
    });

    test('a step-up frame reads as the step-up', () {
      final asked = frame(
        '{"type":"connector_scope_required","name":"crm","connector_id":"custom_crm",'
        '"connection_id":"conn-1","scopes":["files:read","files:write"],'
        '"authorization_id":"attempt-1",'
        '"launch_url":"https://router.example/v1/agents/connectors/oauth/launch/attempt-1",'
        '"handoff_token":"handoff","expires_at":"2026-10-07T12:00:00Z"}',
      ).connectorScopeRequired!;

      expect(asked.name, 'crm');
      expect(asked.connectorId, 'custom_crm');
      expect(asked.connectionId, 'conn-1');
      expect(asked.scopes, ['files:read', 'files:write']);
      expect(asked.authorizationId, 'attempt-1');
      expect(asked.launchUrl, 'https://router.example/v1/agents/connectors/oauth/launch/attempt-1');
      expect(asked.handoffToken, 'handoff');
      expect(asked.expiresAt, DateTime.utc(2026, 10, 7, 12));
      expect(frame('{"type":"tool_ran"}').connectorScopeRequired, isNull);
    });

    test('a step-up is opened with its handoff token in the fragment', () {
      final asked = frame(
        '{"type":"connector_scope_required","name":"crm","connector_id":"custom_crm",'
        '"connection_id":"conn-1","scopes":[],"authorization_id":"attempt-1",'
        '"launch_url":"https://router.example/v1/agents/connectors/oauth/launch/attempt-1",'
        '"handoff_token":"q5Xn0dZJb9C2_4bKzWm-Y1t3o8pLr6vHs7aEeUiFgQw",'
        '"expires_at":"2026-10-07T12:00:00Z"}',
      ).connectorScopeRequired!;

      final url = asked.authorizationUrl!;

      expect(
        '$url',
        'https://router.example/v1/agents/connectors/oauth/launch/attempt-1'
            '#handoff_token=q5Xn0dZJb9C2_4bKzWm-Y1t3o8pLr6vHs7aEeUiFgQw',
      );
      expect(url.hasQuery, isFalse);
    });

    test('a step-up without a launch URL has no authorization URL', () {
      final asked = frame(
        '{"type":"connector_scope_required","name":"crm","handoff_token":"handoff"}',
      ).connectorScopeRequired!;

      expect(asked.authorizationUrl, isNull);
    });

    test('arguments that are not an object decode to nothing rather than throwing', () {
      const call = ToolCall(id: 'c1', name: 'x', arguments: 'not json');

      expect(call.argumentValues, isEmpty);
    });
    group('a socket opened again after missing frames', () {
      final writing = const Conversation()
          .apply(frame('{"type":"responding","turn_id":"t1","prompt":"hi"}'))
          .apply(frame('{"type":"response_delta","turn_id":"t1","text":"Nine"}'));

      test('finishes the reply it missed the end of once its question is settled', () {
        final resumed = writing.apply(
          frame(
            '{"type":"resumed","cursor":"c1","complete":false,'
            '"command":{"request_id":"m1","state":"interrupted"}}',
          ),
        );

        expect((resumed.turns.single.isDone, resumed.state), (true, ConversationState.idle));
      });

      test('finishes the reply it missed the end of when no question is named', () {
        final resumed = writing.apply(frame('{"type":"resumed","cursor":"c1","complete":false}'));

        expect((resumed.turns.single.isDone, resumed.state), (true, ConversationState.idle));
      });

      test('leaves a reply whose question is still being answered to carry on', () {
        final resumed = writing.apply(
          frame(
            '{"type":"resumed","cursor":"c1","complete":false,'
            '"command":{"request_id":"m1","state":"running"}}',
          ),
        );

        expect(resumed, writing);
      });

      test('leaves the reply as it was when nothing was missed', () {
        final resumed = writing.apply(frame('{"type":"resumed","cursor":"c1","complete":true}'));

        expect(resumed, writing);
      });

      test('lets go of the skills a restarted router lost', () {
        final working = const Conversation().apply(
          frame('{"type":"delegated","task_id":"k1","skill":"research"}'),
        );

        final resumed = working.apply(frame('{"type":"resumed","cursor":"c1","complete":false}'));
        final answered = resumed
            .apply(frame('{"type":"responding","turn_id":"t2"}'))
            .apply(frame('{"type":"responded","turn_id":"t2","text":"Done."}'));

        // Between replies, a skill still running would show.
        expect(answered.state, ConversationState.idle);
      });
    });
  });
}
