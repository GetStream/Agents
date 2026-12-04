import 'dart:convert';

import 'package:stream_chat/stream_chat.dart' as stream;
import 'package:test/test.dart';
import 'package:stream_agents/src/chat/chat.dart';
import 'package:stream_agents/src/core/core.dart';

void main() {
  late StreamAgents agents;

  AgentSession sessionOf(StreamAgents agents, {String conversationId = 'messaging:s1'}) =>
      AgentSession(
        Session(
          id: 's1',
          createdAt: DateTime.utc(2026),
          modality: SessionModality.text,
          conversationId: conversationId,
        ),
        backend: agents.backend,
        sessions: agents.sessions,
      );

  setUp(() {
    agents = StreamAgents(url: Uri.parse('http://127.0.0.1:9'), apiKey: 'stream-key')
      ..setUser(StreamUser(id: 'ada'), token: () async => 't');
  });

  tearDown(() => agents.close());

  group('chat', () {
    test('opens the channel the conversation is kept in, on the app\'s own client', () async {
      final client = stream.StreamChatClient('stream-key');
      agents.useChat(client);

      final channel = await sessionOf(agents).chat();

      expect(channel.type, 'messaging');
      expect(channel.id, 's1');
      expect(channel.client, same(client));
      await agents.disconnect();
      expect(await sessionOf(agents).chat().then((channel) => channel.client), same(client));
      await client.dispose();
    });

    test('every session shares the one client', () async {
      final client = stream.StreamChatClient('stream-key');
      agents.useChat(client);

      final first = await sessionOf(agents).chat();
      final second = await sessionOf(agents, conversationId: 'messaging:s2').chat();

      expect(second.client, same(first.client));
      await client.dispose();
    });

    test('a client connected as somebody else opens no conversation of theirs', () async {
      final client = stream.StreamChatClient('stream-key');
      // What connecting as bob leaves, without reaching Stream.
      // ignore: invalid_use_of_internal_member
      client.state.currentUser = stream.OwnUser(id: 'bob');
      agents.useChat(client);

      await expectLater(sessionOf(agents).chat(), throwsA(isA<ConfigurationException>()));
      await client.dispose();
    });

    test('a client still connected once the user signed out opens no conversation', () async {
      final client = stream.StreamChatClient('stream-key');
      // What connecting as ada leaves, without reaching Stream.
      // ignore: invalid_use_of_internal_member
      client.state.currentUser = stream.OwnUser(id: 'ada');
      agents.useChat(client);
      agents.clearUser();

      await expectLater(sessionOf(agents).chat(), throwsA(isA<ConfigurationException>()));
      await client.dispose();
    });

    test('a client handed over before setUser names its user opens their conversation', () async {
      final client = stream.StreamChatClient('stream-key');
      // What connecting as bob leaves, without reaching Stream.
      // ignore: invalid_use_of_internal_member
      client.state.currentUser = stream.OwnUser(id: 'bob');
      agents.useChat(client);

      agents.setUser(const StreamUser(id: 'bob'), token: () async => 't');
      final channel = await sessionOf(agents).chat();

      expect(channel.client, same(client));
      await client.dispose();
    });

    test('a session that keeps no transcript has no channel', () async {
      expect(sessionOf(agents, conversationId: '').chat(), throwsA(isA<ConfigurationException>()));
    });

    test('needs the Stream app\'s key, which a customer id alone is not', () async {
      final byCustomer = StreamAgents(url: Uri.parse('http://127.0.0.1:9'), customerId: 'acme');

      expect(sessionOf(byCustomer).chat(), throwsA(isA<ConfigurationException>()));
      byCustomer.close();
    });
  });

  group('shownToolCall', () {
    // Agent `a1`, the author of the agent's own replies, talking to `ada`.
    late AgentSession session;

    setUp(() {
      session = AgentSession(
        Session(
          id: 's1',
          createdAt: DateTime.utc(2026),
          modality: SessionModality.text,
          agentId: 'a1',
        ),
        backend: agents.backend,
        sessions: agents.sessions,
      );
    });

    // A reply carrying one tool call step, as the router writes it and Stream Chat reads it.
    stream.Message reply(
      String author, {
      String id = 'm1',
      String name = '"name":"send_money",',
      String status = 'awaiting_approval',
      String target = '"target_user_id":"ada",',
      String arguments = '"arguments":{"amount":5,"memo":"rent"},',
    }) => stream.Message.fromJson(
      jsonDecode(
            '{"id":"$id","text":"","user":{"id":"$author"},'
            '"support_runtime":{"command_id":"r1","turn_id":"t1"},'
            '"attachments":[{"type":"ai_tool_call","id":"c1",'
            '$name$target$arguments"status":"$status"}]}',
          )
          as Map<String, Object?>,
    );

    test('reads the agent\'s own reply: its tool, arguments, request and turn', () {
      final shown = session.shownToolCall([reply('a1')], 'c1')!;

      expect(shown.id, 'c1');
      expect(shown.name, 'send_money');
      expect(jsonDecode(shown.arguments!), {'amount': 5, 'memo': 'rent'});
      expect(shown.requestId, 'r1');
      expect(shown.turnId, 't1');
    });

    test('says the agent wrote the call and whom it waits for', () {
      final shown = session.shownToolCall([reply('a1')], 'c1')!;

      expect((shown.writtenBy, shown.targetUserId), ('a1', 'ada'));
    });

    test('never takes the arguments from a newer card another member posted', () {
      final messages = [
        reply('a1'),
        reply('mallory', id: 'm2', arguments: '"arguments":{"amount":5000},'),
      ];

      expect(jsonDecode(session.shownToolCall(messages, 'c1')!.arguments!), {
        'amount': 5,
        'memo': 'rent',
      });
    });

    test('reads the arguments of the agent\'s newest reply that shows the call', () {
      final messages = [
        reply('a1', arguments: '"arguments":{"amount":5},'),
        reply('a1', id: 'm2', arguments: '"arguments":{"amount":7},'),
      ];

      expect(jsonDecode(session.shownToolCall(messages, 'c1')!.arguments!), {'amount': 7});
    });

    test('finds nothing when only another member shows the call', () {
      expect(session.shownToolCall([reply('mallory')], 'c1'), isNull);
    });

    test('leaves alone a step that asks another user', () {
      final shown = session.shownToolCall([reply('a1', target: '"target_user_id":"bob",')], 'c1');

      expect(shown, isNull);
    });

    test('takes a step that asks nobody in particular as this user\'s', () {
      final shown = session.shownToolCall([reply('a1', target: '"target_user_id":"",')], 'c1');

      expect(shown, isNotNull);
    });

    test('finds nothing for a step no longer waiting', () {
      expect(session.shownToolCall([reply('a1', status: 'completed')], 'c1'), isNull);
    });

    test('finds nothing for a step that names no tool', () {
      expect(session.shownToolCall([reply('a1', name: '"name":"",')], 'c1'), isNull);
    });

    test('finds nothing while no user is signed in', () {
      agents.clearUser();

      expect(session.shownToolCall([reply('a1', target: '')], 'c1'), isNull);
    });

    test('finds nothing for another call', () {
      expect(session.shownToolCall([reply('a1')], 'c2'), isNull);
    });

    test('reads arguments written as a string as null', () {
      final shown = session.shownToolCall([
        reply('a1', arguments: r'"arguments":"{\"amount\":5000}",'),
      ], 'c1')!;

      expect(shown.arguments, isNull);
    });

    test('reads arguments too long for the step to keep as null', () {
      final shown = session.shownToolCall([reply('a1', arguments: '')], 'c1')!;

      expect(shown.arguments, isNull);
    });
  });

  // The windows of thinking the router puts on a reply's live updates, as `reasoningWindow` in
  // `acceleration/internal/conversation/reasoning.go` writes them.
  group('LiveReasoning', () {
    late LiveReasoning reasoning;

    void window(String text, num offset, [String id = 'r1', String message = 'reply']) =>
        reasoning.read(
          stream.Message(
            id: message,
            text: 'ignored',
            extraData: {
              'reasoning': {
                'id': id,
                'offset': offset,
                'text': text,
                'length': offset + text.length,
              },
            },
          ),
        );

    setUp(() => reasoning = LiveReasoning());

    test('windows in order make the whole thinking', () {
      window('The order was ', 0);
      window('delivered unopened.', 14);

      expect(reasoning[(message: 'reply', step: 'r1')], 'The order was delivered unopened.');
    });

    test('ignores a window at an offset no thinking could reach', () {
      // Any member of the channel can write their own message's extra data.
      for (final offset in [double.infinity, -5, 2.5, 0x80000000, 1e12]) {
        window('nonsense', offset);
      }
      window('The order was delivered.', 0);

      expect(reasoning[(message: 'reply', step: 'r1')], 'The order was delivered.');
    });

    test('reads a window at the furthest offset thinking could reach', () {
      window('Much later.', 0x7fffffff);

      expect(reasoning[(message: 'reply', step: 'r1')], 'Much later.');
    });

    test('a repeat of recent thinking adds only what is new', () {
      window('Checking the policy', 0);

      window('the policy, which allows 30 days', 9);
      window('policy', 13);

      expect(
        reasoning[(message: 'reply', step: 'r1')],
        'Checking the policy, which allows 30 days',
      );
    });

    test('a missed window leaves a paragraph break rather than running on', () {
      window('First thought.', 0);

      window('Much later.', 40);

      expect(reasoning[(message: 'reply', step: 'r1')], 'First thought.\n\nMuch later.');
    });

    test('somebody joining midway starts from the window they get', () {
      window('the rest of it', 300, 'r2');

      expect(reasoning[(message: 'reply', step: 'r2')], 'the rest of it');
      expect(reasoning[(message: 'reply', step: 'r1')], isNull);
    });

    test('positions count code points as the router does', () {
      window('café ', 0);

      window(' 🌸 bloom', 4);

      expect(reasoning[(message: 'reply', step: 'r1')], 'café 🌸 bloom');
    });

    test('a window repeating thinking with emoji in it adds only what follows', () {
      window('🌸 one 🌼', 0);

      window('🌼 two', 6);

      expect(reasoning[(message: 'reply', step: 'r1')], '🌸 one 🌼 two');
    });

    // Every reply numbers its steps from `r1`, so a later reply's first round is not the
    // earlier one's, whether it thinks for less or for more.
    test('each reply keeps the thinking of its own steps', () {
      window('Looking up the order history and the return policy.', 0, 'r1', 'first');

      window('Refund it.', 0, 'r1', 'second');
      window(
        'Checking which of the two orders arrived damaged, then the refund window.',
        0,
        'r1',
        'third',
      );

      expect(
        reasoning[(message: 'first', step: 'r1')],
        'Looking up the order history and the return policy.',
      );
      expect(reasoning[(message: 'second', step: 'r1')], 'Refund it.');
      expect(
        reasoning[(message: 'third', step: 'r1')],
        'Checking which of the two orders arrived damaged, then the refund window.',
      );
    });

    test('a message with no window changes nothing', () {
      reasoning.read(stream.Message(id: 'reply', text: 'Hello'));

      expect(reasoning[(message: 'reply', step: 'r1')], isNull);
    });
  });

  group('LiveUI', () {
    const streamed = {
      'v': 1,
      'format': 'openui',
      'status': 'streaming',
      'content': 'root = Card([hdr])\nhdr = CardHeader("Kaneo")',
    };
    Conversation streaming() => const Conversation()
        .apply(AgentEvent.tryParse('{"type":"responding","turn_id":"t1"}')!)
        .apply(
          AgentEvent.tryParse(
            '{"type":"ui_delta","turn_id":"t1","format":"openui",'
            r'"delta":"root = Card([hdr])\nhdr = CardHeader(\"Kaneo\")\n"}',
          )!,
        );

    test('observing the same conversation again reports no change', () {
      final liveUI = LiveUI();

      expect(liveUI.observe(streaming()), isTrue);
      expect(liveUI.observe(streaming()), isFalse);
    });

    test('a reply being written shows the socket\'s UI for its turn', () {
      final liveUI = LiveUI()..observe(streaming());
      final inFlight = stream.Message(
        id: 'm1',
        text: '',
        extraData: const {'ai_generated': true, 'generating': true, 'turn_id': 't1'},
      );

      expect(liveUI.overlay([inFlight]), {
        'm1': {'ai_generated': true, 'generating': true, 'turn_id': 't1', 'ai_ui': streamed},
      });
    });

    test('an unchanged reply gets the same custom data', () {
      final liveUI = LiveUI()..observe(streaming());
      final inFlight = stream.Message(
        id: 'm1',
        text: '',
        extraData: const {'ai_generated': true, 'generating': true, 'turn_id': 't1'},
      );

      final first = liveUI.overlay([inFlight])['m1'];

      expect(identical(liveUI.overlay([inFlight])['m1'], first), isTrue);
    });

    test('a reply Chat has not changed shows each statement its turn\'s UI finishes', () {
      final liveUI = LiveUI()..observe(streaming());
      final inFlight = stream.Message(
        id: 'm1',
        text: '',
        extraData: const {'ai_generated': true, 'generating': true, 'turn_id': 't1'},
      );
      liveUI.overlay([inFlight]);

      liveUI.observe(
        streaming().apply(
          AgentEvent.tryParse(
            '{"type":"ui_delta","turn_id":"t1","format":"openui",'
            r'"delta":"tip = Callout(\"info\", \"Book\", \"Terrace\")\n"}',
          )!,
        ),
      );

      expect(
        (liveUI.overlay([inFlight])['m1']?['ai_ui'] as Map<Object?, Object?>?)?['content'],
        endsWith('tip = Callout("info", "Book", "Terrace")'),
      );
    });

    test('the person\'s messages are left alone', () {
      final liveUI = LiveUI()..observe(streaming());
      final question = stream.Message(
        id: 'q1',
        text: 'Find me dinner',
        extraData: const {'generating': true, 'turn_id': 't1'},
      );

      expect(liveUI.overlay([question]), isEmpty);
    });

    test('a reply whose own UI is complete shows its own', () {
      final liveUI = LiveUI()..observe(streaming());
      final settled = stream.Message(
        id: 'm1',
        text: 'Here is Kaneo.',
        extraData: {
          'ai_generated': true,
          'generating': true,
          'turn_id': 't1',
          'ai_ui': {...streamed, 'status': 'complete'},
        },
      );

      expect(liveUI.overlay([settled]), isEmpty);
    });

    test('a reply still streaming its own UI shows the socket\'s', () {
      final liveUI = LiveUI()..observe(streaming());
      final behind = stream.Message(
        id: 'm1',
        text: '',
        extraData: {
          'ai_generated': true,
          'generating': true,
          'turn_id': 't1',
          'ai_ui': {...streamed, 'content': 'root = Card([hdr])'},
        },
      );

      expect(liveUI.overlay([behind])['m1']?['ai_ui'], streamed);
    });

    test('an empty turn id falls back to the runtime\'s', () {
      final liveUI = LiveUI()..observe(streaming());
      final other = stream.Message(
        id: 'm2',
        text: '',
        extraData: const {
          'ai_generated': true,
          'generating': true,
          'turn_id': '',
          'support_runtime': {'role': 'assistant', 'turn_id': 't2'},
        },
      );
      final own = stream.Message(
        id: 'm1',
        text: '',
        extraData: const {
          'ai_generated': true,
          'generating': true,
          'turn_id': '',
          'support_runtime': {'role': 'assistant', 'turn_id': 't1'},
        },
      );

      expect(liveUI.overlay([own])['m1']?['ai_ui'], streamed);

      // The latest UI is t1's, so a reply for t2 shows none of it.
      expect(liveUI.overlay([other]), isEmpty);
    });

    test('a reply whose UI went shows none of it', () {
      final liveUI = LiveUI()..observe(streaming());
      liveUI.observe(
        streaming().apply(
          AgentEvent.tryParse(
            '{"type":"error","code":"prompt_injection","context":"llm",'
            '"error":"policy: the input reads as a prompt injection"}',
          )!,
        ),
      );
      final reply = stream.Message(
        id: 'm1',
        text: '',
        extraData: const {'ai_generated': true, 'generating': true, 'turn_id': 't1'},
      );

      expect(liveUI.overlay([reply]), isEmpty);
    });

    test('a turn whose UI has no content leaves the reply its text', () {
      final liveUI = LiveUI()
        ..observe(
          const Conversation()
              .apply(AgentEvent.tryParse('{"type":"responding","turn_id":"t1"}')!)
              .apply(
                AgentEvent.tryParse('{"type":"ui_completed","turn_id":"t1","format":"a2ui"}')!,
              ),
        );
      final named = stream.Message(
        id: 'm1',
        text: 'Here you go',
        extraData: const {'ai_generated': true, 'generating': true, 'turn_id': 't1'},
      );
      final unnamed = stream.Message(
        id: 'm1',
        text: 'Here you go',
        extraData: const {'ai_generated': true, 'generating': true},
      );

      expect(liveUI.overlay([named]), isEmpty);
      expect(liveUI.overlay([unnamed]), isEmpty);
    });

    const card = r'root = Card([hdr])\nhdr = CardHeader(\"Kaneo\")';
    AgentEvent event(String json) => AgentEvent.tryParse(json)!;
    stream.Message reply(String id, Map<String, Object?> extra) =>
        stream.Message(id: id, text: '', extraData: {'ai_generated': true, ...extra});

    test('never shows the card of the reply before on the reply to a follow-up or a tap', () {
      final liveUI = LiveUI();
      var conversation = const Conversation()
          .said('Find me dinner near the lake')
          .apply(event('{"type":"responding","turn_id":"t1"}'))
          .apply(
            event('{"type":"ui_completed","turn_id":"t1","format":"openui","content":"$card"}'),
          );
      liveUI.observe(conversation);
      final first = reply('r1', {
        'generating': false,
        'ai_ui': {'v': 1, 'format': 'openui', 'status': 'complete', 'content': 'x'},
        'support_runtime': {'role': 'assistant', 'turn_id': 't1'},
      });

      // Asked again: the new reply is in Chat before the agent starts, with no turn id yet.
      conversation = conversation.said('Reserve table T2 (Window for 2)');
      liveUI.observe(conversation);
      final waiting = reply('r2', {'generating': true});
      expect(liveUI.overlay([first, waiting]), isEmpty);

      // The agent starts, and its reply names its turn, which has no UI yet.
      conversation = conversation.apply(event('{"type":"responding","turn_id":"t2"}'));
      liveUI.observe(conversation);
      expect(liveUI.overlay([first, waiting]), isEmpty);
      final writing = reply('r2', {
        'generating': true,
        'support_runtime': {'role': 'assistant', 'turn_id': 't2'},
      });
      expect(liveUI.overlay([first, writing]), isEmpty);

      // Its own UI streams in, with or without its turn id in Chat yet.
      conversation = conversation.apply(
        event(
          '{"type":"ui_delta","turn_id":"t2","format":"openui",'
          r'"delta":"root = Card([hdr])\nhdr = CardHeader(\"Booked\")\n"}',
        ),
      );
      liveUI.observe(conversation);
      for (final message in [waiting, writing]) {
        final shown = liveUI.overlay([first, message])['r2']?['ai_ui'] as Map<Object?, Object?>?;
        expect(shown?['content'], contains('Booked'));
      }
    });

    test('shows what Chat stored once Chat says the reply is written', () {
      final liveUI = LiveUI();
      final conversation = const Conversation()
          .said('Book Kaneo for two')
          .apply(event('{"type":"responding","turn_id":"t1"}'))
          .apply(event('{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"$card"}'));
      liveUI.observe(conversation);
      const turn = {'role': 'assistant', 'turn_id': 't1'};
      final writing = reply('r1', {'generating': true, 'support_runtime': turn});
      expect(
        (liveUI.overlay([writing])['r1']?['ai_ui'] as Map<Object?, Object?>?)?['status'],
        'streaming',
      );

      // Refused, or interrupted: the socket never completes the UI, and Chat keeps the reply
      // without it.
      final refused = reply('r1', {'generating': false, 'support_runtime': turn});
      expect(liveUI.overlay([refused]), isEmpty);
    });

    test('leaves a reply its text while none of its UI\'s statements is finished', () {
      final liveUI = LiveUI();
      final conversation = const Conversation()
          .apply(event('{"type":"responding","turn_id":"t1"}'))
          .apply(
            event('{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"root = Card(["}'),
          );
      liveUI.observe(conversation);

      final named = reply('r1', {
        'generating': true,
        'support_runtime': {'role': 'assistant', 'turn_id': 't1'},
      });
      final unnamed = reply('r1', {'generating': true});
      expect(liveUI.overlay([named]), isEmpty);
      expect(liveUI.overlay([unnamed]), isEmpty);
    });

    test('a turn whose UI is taken back shows none of it', () {
      // A patch previewed onto a card before it, whose base turns out to take no patch.
      final liveUI = LiveUI();
      var conversation = const Conversation()
          .apply(event('{"type":"responding","turn_id":"t1"}'))
          .apply(
            event('{"type":"ui_completed","turn_id":"t1","format":"openui","content":"$card"}'),
          )
          .apply(event('{"type":"responding","turn_id":"t2"}'))
          .apply(event('{"type":"responding","turn_id":"t3"}'))
          .apply(
            event(
              r'{"type":"ui_delta","turn_id":"t3","format":"openui","mode":"patch",'
              r'"delta":"$party = 4\n"}',
            ),
          );
      liveUI.observe(conversation);
      final inFlight = reply('m3', {'generating': true, 'turn_id': 't3'});
      expect(liveUI.overlay([inFlight]), contains('m3'));

      conversation = conversation
          .apply(
            event(
              r'{"type":"ui_completed","turn_id":"t2","format":"a2ui",'
              r'"content":"{\"createSurface\":{}}"}',
            ),
          )
          .apply(
            event(
              r'{"type":"ui_completed","turn_id":"t3","format":"openui","mode":"patch",'
              r'"content":"$party = 4"}',
            ),
          );

      expect(liveUI.observe(conversation), isTrue);
      expect(liveUI['t3'], isNull);
      expect(liveUI.overlay([inFlight]), isEmpty);
    });

    test('reports a turn whose UI is taken back as a change when it is not the newest', () {
      final liveUI = LiveUI();
      var conversation = const Conversation()
          .apply(event('{"type":"responding","turn_id":"t1"}'))
          .apply(
            event('{"type":"ui_completed","turn_id":"t1","format":"openui","content":"$card"}'),
          )
          .apply(event('{"type":"responding","turn_id":"t2"}'))
          .apply(event('{"type":"responding","turn_id":"t3"}'))
          .apply(
            event(
              r'{"type":"ui_delta","turn_id":"t3","format":"openui","mode":"patch",'
              r'"delta":"$party = 4\n"}',
            ),
          )
          .apply(event('{"type":"responding","turn_id":"t4"}'));
      liveUI.observe(conversation);
      final inFlight = reply('m3', {'generating': true, 'turn_id': 't3'});
      expect(liveUI.overlay([inFlight]), contains('m3'));

      // The card before the patch turns out to be A2UI; the patch has not settled yet.
      conversation = conversation.apply(
        event(
          r'{"type":"ui_completed","turn_id":"t2","format":"a2ui",'
          r'"content":"{\"createSurface\":{}}"}',
        ),
      );
      liveUI.observe(conversation);
      conversation = conversation.apply(
        event(
          r'{"type":"ui_completed","turn_id":"t3","format":"openui","mode":"patch",'
          r'"content":"$party = 4"}',
        ),
      );

      expect(liveUI.observe(conversation), isTrue);
      expect(liveUI.overlay([inFlight]), isEmpty);
    });

    test('reports no change for a delta that finishes no statement', () {
      final liveUI = LiveUI();
      var conversation = const Conversation()
          .apply(event('{"type":"responding","turn_id":"t1"}'))
          .apply(event('{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"$card\\n"}'));
      liveUI.observe(conversation);

      conversation = conversation.apply(
        event(
          r'{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"tip = Callout(\"info\""}',
        ),
      );
      final unfinished = liveUI.observe(conversation);
      final shownWhileUnfinished = liveUI.latest?.content;
      conversation = conversation.apply(
        event(
          '{"type":"ui_delta","turn_id":"t1","format":"openui",'
          r'"delta":", \"Book\", \"Terrace\")\n"}',
        ),
      );
      final finished = liveUI.observe(conversation);

      expect(unfinished, isFalse);
      expect(shownWhileUnfinished, 'root = Card([hdr])\nhdr = CardHeader("Kaneo")');
      expect(finished, isTrue);
      expect(
        liveUI.latest?.content,
        'root = Card([hdr])\nhdr = CardHeader("Kaneo")\ntip = Callout("info", "Book", "Terrace")',
      );
    });
  });
}
