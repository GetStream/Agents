import 'dart:convert';

import 'package:stream_agents_ui/src/chat/chat.dart';
import 'package:stream_agents_core/stream_agents_core.dart';
import 'package:stream_chat/stream_chat.dart' as stream;
import 'package:test/test.dart';

void main() {
  StreamAgents newAgents({bool withUser = true}) {
    final agents = StreamAgents(url: Uri.parse('http://127.0.0.1:9'), apiKey: 'stream-key');
    if (withUser) {
      agents.setUser(const StreamUser(id: 'ada'), token: () async => 't');
    }
    return agents;
  }

  AgentSession sessionOf(
    StreamAgents agents, {
    String conversationId = 'messaging:s1',
    String agentId = '',
  }) =>
      // ignore: invalid_use_of_internal_member
      AgentSession(
        Session(
          id: 's1',
          createdAt: DateTime.utc(2026),
          modality: SessionModality.text,
          conversationId: conversationId,
          agentId: agentId,
        ),
        backend: agents.backend,
        sessions: agents.sessions,
      );

  group('chat', () {
    test(
      'opens channels on shared useChat client, survives disconnect, and allows late setUser',
      () async {
        // Opens the conversation channel on the app's client, shares across sessions, and survives disconnect.
        {
          final agents = newAgents();
          final client = stream.StreamChatClient('stream-key');
          agents.useChat(client);
          try {
            final first = await sessionOf(agents).chat();
            final second = await sessionOf(agents, conversationId: 'messaging:s2').chat();

            expect(first.type, 'messaging');
            expect(first.id, 's1');
            expect(first.client, same(client));
            expect(second.client, same(first.client));

            await agents.disconnect();
            expect(await sessionOf(agents).chat().then((channel) => channel.client), same(client));
          } finally {
            await client.dispose();
            agents.close();
          }
        }

        // Client handed over before setUser opens the conversation once setUser matches it.
        {
          final agents = newAgents();
          final client = stream.StreamChatClient('stream-key');
          // ignore: invalid_use_of_internal_member
          client.state.currentUser = stream.OwnUser(id: 'bob');
          agents.useChat(client);
          try {
            agents.setUser(const StreamUser(id: 'bob'), token: () async => 't');
            final channel = await sessionOf(agents).chat();
            expect(channel.client, same(client));
          } finally {
            await client.dispose();
            agents.close();
          }
        }
      },
    );

    test(
      'rejects mismatched users, signed-out clients, incognito sessions, and missing apiKey',
      () async {
        // Connected as another user.
        {
          final agents = newAgents();
          final client = stream.StreamChatClient('stream-key');
          // ignore: invalid_use_of_internal_member
          client.state.currentUser = stream.OwnUser(id: 'bob');
          agents.useChat(client);
          try {
            await expectLater(sessionOf(agents).chat(), throwsA(isA<ConfigurationException>()));
          } finally {
            await client.dispose();
            agents.close();
          }
        }

        // Connected client after user signed out.
        {
          final agents = newAgents();
          final client = stream.StreamChatClient('stream-key');
          // ignore: invalid_use_of_internal_member
          client.state.currentUser = stream.OwnUser(id: 'ada');
          agents
            ..useChat(client)
            ..clearUser();
          try {
            await expectLater(sessionOf(agents).chat(), throwsA(isA<ConfigurationException>()));
          } finally {
            await client.dispose();
            agents.close();
          }
        }

        // Incognito session with empty conversationId.
        {
          final agents = newAgents();
          try {
            await expectLater(
              sessionOf(agents, conversationId: '').chat(),
              throwsA(isA<ConfigurationException>()),
            );
          } finally {
            agents.close();
          }
        }

        // Missing Stream app API key (customerId alone is insufficient).
        {
          final byCustomer = StreamAgents(url: Uri.parse('http://127.0.0.1:9'), customerId: 'acme');
          try {
            await expectLater(sessionOf(byCustomer).chat(), throwsA(isA<ConfigurationException>()));
          } finally {
            byCustomer.close();
          }
        }
      },
    );
  });

  group('shownToolCall', () {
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

    test(
      'reads agent replies, prefers newest agent card over forged ones, and normalizes fields',
      () {
        final agents = newAgents();
        addTearDown(agents.close);
        final session = sessionOf(agents, agentId: 'a1');

        final shown = session.shownToolCall([reply('a1')], 'c1')!;
        expect(shown.id, 'c1');
        expect(shown.name, 'send_money');
        expect(jsonDecode(shown.arguments!), {'amount': 5, 'memo': 'rent'});
        expect(shown.requestId, 'r1');
        expect(shown.turnId, 't1');
        expect((shown.writtenBy, shown.targetUserId), ('a1', 'ada'));

        // Ignores a newer forged card posted by another channel member.
        final withForged = [
          reply('a1'),
          reply('mallory', id: 'm2', arguments: '"arguments":{"amount":5000},'),
        ];
        expect(jsonDecode(session.shownToolCall(withForged, 'c1')!.arguments!), {
          'amount': 5,
          'memo': 'rent',
        });

        // Prefers the agent's own newest reply for the call.
        final updated = [
          reply('a1', arguments: '"arguments":{"amount":5},'),
          reply('a1', id: 'm2', arguments: '"arguments":{"amount":7},'),
        ];
        expect(jsonDecode(session.shownToolCall(updated, 'c1')!.arguments!), {'amount': 7});

        // Accepts empty target_user_id as addressed to this user.
        expect(
          session.shownToolCall([reply('a1', target: '"target_user_id":"",')], 'c1'),
          isNotNull,
        );

        // Stringified or omitted arguments normalize to null.
        expect(
          session.shownToolCall([
            reply('a1', arguments: r'"arguments":"{\"amount\":5000}",'),
          ], 'c1')!.arguments,
          isNull,
        );
        expect(session.shownToolCall([reply('a1', arguments: '')], 'c1')!.arguments, isNull);
      },
    );

    test(
      'rejects non-agent, wrong-target, non-waiting, unnamed, unmatched, and signed-out calls',
      () {
        final agents = newAgents();
        addTearDown(agents.close);
        final session = sessionOf(agents, agentId: 'a1');

        final rejectedCases = [
          ('non-agent author', [reply('mallory')], 'c1'),
          ('different target user', [reply('a1', target: '"target_user_id":"bob",')], 'c1'),
          ('completed status', [reply('a1', status: 'completed')], 'c1'),
          ('empty tool name', [reply('a1', name: '"name":"",')], 'c1'),
          ('different call id', [reply('a1')], 'c2'),
        ];
        for (final (label, messages, callId) in rejectedCases) {
          expect(session.shownToolCall(messages, callId), isNull, reason: label);
        }

        agents.clearUser();
        expect(
          session.shownToolCall([reply('a1', target: '')], 'c1'),
          isNull,
          reason: 'signed-out user',
        );
      },
    );
  });

  // The windows of thinking the router puts on a reply's live updates, as `reasoningWindow` in
  // `acceleration/internal/conversation/reasoning.go` writes them.
  group('LiveReasoning', () {
    void window(
      LiveReasoning reasoning,
      String text,
      num offset, [
      String id = 'r1',
      String message = 'reply',
    ]) => reasoning.read(
      stream.Message(
        id: message,
        text: 'ignored',
        extraData: {
          'reasoning': {'id': id, 'offset': offset, 'text': text, 'length': offset + text.length},
        },
      ),
    );

    test('stitches ordered, overlapping, gapped, midpoint, and Unicode windows per reply', () {
      // Ordered concatenation.
      {
        final reasoning = LiveReasoning();
        window(reasoning, 'The order was ', 0);
        window(reasoning, 'delivered unopened.', 14);
        expect(reasoning[(message: 'reply', step: 'r1')], 'The order was delivered unopened.');
      }

      // Overlapping / repeated windows add only fresh suffix.
      {
        final reasoning = LiveReasoning();
        window(reasoning, 'Checking the policy', 0);
        window(reasoning, 'the policy, which allows 30 days', 9);
        window(reasoning, 'policy', 13);
        expect(
          reasoning[(message: 'reply', step: 'r1')],
          'Checking the policy, which allows 30 days',
        );
      }

      // Missed window inserts a paragraph break.
      {
        final reasoning = LiveReasoning();
        window(reasoning, 'First thought.', 0);
        window(reasoning, 'Much later.', 40);
        expect(reasoning[(message: 'reply', step: 'r1')], 'First thought.\n\nMuch later.');
      }

      // Joining midway starts from the received window without populating other steps.
      {
        final reasoning = LiveReasoning();
        window(reasoning, 'the rest of it', 300, 'r2');
        expect(reasoning[(message: 'reply', step: 'r2')], 'the rest of it');
        expect(reasoning[(message: 'reply', step: 'r1')], isNull);
      }

      // Offsets count Unicode code points, including surrogate-pair emoji.
      {
        final reasoning = LiveReasoning();
        window(reasoning, 'café ', 0);
        window(reasoning, ' 🌸 bloom', 4);
        expect(reasoning[(message: 'reply', step: 'r1')], 'café 🌸 bloom');
      }
      {
        final reasoning = LiveReasoning();
        window(reasoning, '🌸 one 🌼', 0);
        window(reasoning, '🌼 two', 6);
        expect(reasoning[(message: 'reply', step: 'r1')], '🌸 one 🌼 two');
      }

      // Each reply isolates its own `r1` step.
      {
        final reasoning = LiveReasoning();
        window(reasoning, 'Looking up the order history and the return policy.', 0, 'r1', 'first');
        window(reasoning, 'Refund it.', 0, 'r1', 'second');
        window(
          reasoning,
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
      }
    });

    test('validates offsets, ignores non-reasoning messages, and tracks per-message revisions', () {
      // Invalid offsets are ignored while valid and max boundary offsets (0x7fffffff) are accepted.
      {
        final reasoning = LiveReasoning();
        reasoning.read(stream.Message(id: 'reply', text: 'Hello'));
        expect(reasoning[(message: 'reply', step: 'r1')], isNull);

        for (final offset in [double.infinity, -5, 2.5, 0x80000000, 1e12]) {
          window(reasoning, 'nonsense', offset);
        }
        window(reasoning, 'The order was delivered.', 0);
        expect(reasoning[(message: 'reply', step: 'r1')], 'The order was delivered.');

        window(reasoning, 'Much later.', 0x7fffffff, 'r2');
        expect(reasoning[(message: 'reply', step: 'r2')], 'Much later.');
      }

      // revisionOf starts at 0 and increments only when fresh text is appended for that message.
      {
        final reasoning = LiveReasoning();
        expect(reasoning.revisionOf('reply'), 0);

        window(reasoning, 'Checking the policy', 0);
        expect(reasoning.revisionOf('reply'), 1);

        // Duplicate, empty, and invalid-offset windows leave revision unchanged.
        window(reasoning, 'policy', 13);
        window(reasoning, '', 19);
        window(reasoning, 'forged', -1);
        expect(reasoning.revisionOf('reply'), 1);

        // Appending fresh text or a second step increments this message's revision only.
        window(reasoning, 'policy, which allows 30 days', 13);
        expect(reasoning.revisionOf('reply'), 2);
        expect(reasoning.revisionOf('other'), 0);

        window(reasoning, 'Step two.', 0, 'r2');
        expect(reasoning.revisionOf('reply'), 3);

        window(reasoning, 'Other reply.', 0, 'r1', 'other');
        expect(reasoning.revisionOf('other'), 1);
        expect(reasoning.revisionOf('reply'), 3);
      }
    });
  });

  group('LiveUI', () {
    const streamed = {
      'v': 1,
      'format': 'openui',
      'status': 'streaming',
      'content': 'root = Card([hdr])\nhdr = CardHeader("Kaneo")',
    };
    const card = r'root = Card([hdr])\nhdr = CardHeader(\"Kaneo\")';

    AgentEvent event(String json) => AgentEvent.tryParse(json)!;
    stream.Message reply(String id, Map<String, Object?> extra) =>
        stream.Message(id: id, text: '', extraData: {'ai_generated': true, ...extra});
    Conversation streaming() => const Conversation()
        .apply(event('{"type":"responding","turn_id":"t1"}'))
        .apply(
          event(
            '{"type":"ui_delta","turn_id":"t1","format":"openui",'
            r'"delta":"root = Card([hdr])\nhdr = CardHeader(\"Kaneo\")\n"}',
          ),
        );

    test('overlays streaming turns, caches maps, resolves turn ids, and respects eligibility', () {
      final liveUI = LiveUI();
      expect(liveUI.observe(streaming()), isTrue);
      expect(liveUI.observe(streaming()), isFalse);

      final inFlight = stream.Message(
        id: 'm1',
        text: '',
        extraData: const {'ai_generated': true, 'generating': true, 'turn_id': 't1'},
      );
      final firstOverlay = liveUI.overlay([inFlight]);
      expect(firstOverlay, {
        'm1': {'ai_generated': true, 'generating': true, 'turn_id': 't1', 'ai_ui': streamed},
      });
      // Unchanged reply reuses identical cached map.
      expect(identical(liveUI.overlay([inFlight])['m1'], firstOverlay['m1']), isTrue);

      // User messages and replies with stored complete UI or generating: false are untouched.
      final question = stream.Message(
        id: 'q1',
        text: 'Find me dinner',
        extraData: const {'generating': true, 'turn_id': 't1'},
      );
      final settled = stream.Message(
        id: 'm1',
        text: 'Here is Kaneo.',
        extraData: const {
          'ai_generated': true,
          'generating': true,
          'turn_id': 't1',
          'ai_ui': {
            'format': 'openui',
            'status': 'complete',
            'content': 'root = Card([hdr])\nhdr = CardHeader("Kaneo")',
          },
        },
      );
      final refused = reply('r1', {
        'generating': false,
        'support_runtime': const {'role': 'assistant', 'turn_id': 't1'},
      });
      expect(liveUI.overlay([question, settled, refused]), isEmpty);

      // Reply still streaming its own older UI gets the socket's newer UI.
      final behind = stream.Message(
        id: 'm1',
        text: '',
        extraData: const {
          'ai_generated': true,
          'generating': true,
          'turn_id': 't1',
          'ai_ui': {'format': 'openui', 'status': 'streaming', 'content': 'root = Card([hdr])'},
        },
      );
      expect(liveUI.overlay([behind])['m1']?['ai_ui'], streamed);

      // Empty turn_id falls back to support_runtime.turn_id.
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
      expect(liveUI.overlay([own])['m1']?['ai_ui'], streamed);
      expect(liveUI.overlay([other]), isEmpty);

      // Incremental ui_delta updates the overlay even when the Chat message did not change.
      liveUI.observe(
        streaming().apply(
          event(
            '{"type":"ui_delta","turn_id":"t1","format":"openui",'
            r'"delta":"tip = Callout(\"info\", \"Book\", \"Terrace\")\n"}',
          ),
        ),
      );
      expect(
        (liveUI.overlay([inFlight])['m1']?['ai_ui'] as Map<Object?, Object?>?)?['content'],
        endsWith('tip = Callout("info", "Book", "Terrace")'),
      );
    });

    test('handles empty/partial statements, multi-turn isolation, errors, and retracted patches', () {
      // Error event clears the turn's UI.
      {
        final liveUI = LiveUI()..observe(streaming());
        liveUI.observe(
          streaming().apply(
            event(
              '{"type":"error","code":"prompt_injection","context":"llm",'
              '"error":"policy: the input reads as a prompt injection"}',
            ),
          ),
        );
        final inFlight = reply('m1', {'generating': true, 'turn_id': 't1'});
        expect(liveUI.overlay([inFlight]), isEmpty);
      }

      // Empty UI content (a2ui without content) and unfinished first statement leave replies untouched.
      {
        final emptyUI = LiveUI()
          ..observe(
            const Conversation()
                .apply(event('{"type":"responding","turn_id":"t1"}'))
                .apply(event('{"type":"ui_completed","turn_id":"t1","format":"a2ui"}')),
          );
        final named = reply('m1', {'generating': true, 'turn_id': 't1'});
        final unnamed = reply('m1', {'generating': true});
        expect(emptyUI.overlay([named]), isEmpty);
        expect(emptyUI.overlay([unnamed]), isEmpty);

        final partialUI = LiveUI()
          ..observe(
            const Conversation()
                .apply(event('{"type":"responding","turn_id":"t1"}'))
                .apply(
                  event(
                    '{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"root = Card(["}',
                  ),
                ),
          );
        expect(
          partialUI.overlay([
            reply('r1', {
              'generating': true,
              'support_runtime': const {'role': 'assistant', 'turn_id': 't1'},
            }),
          ]),
          isEmpty,
        );
        expect(partialUI.overlay([unnamed]), isEmpty);
      }

      // Unfinished subsequent delta reports no change until newline finishes the statement.
      {
        final liveUI = LiveUI();
        var conversation = const Conversation()
            .apply(event('{"type":"responding","turn_id":"t1"}'))
            .apply(
              event('{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"$card\\n"}'),
            );
        liveUI.observe(conversation);

        conversation = conversation.apply(
          event(
            r'{"type":"ui_delta","turn_id":"t1","format":"openui","delta":"tip = Callout(\"info\""}',
          ),
        );
        expect(liveUI.observe(conversation), isFalse);
        expect(liveUI.latest?.content, 'root = Card([hdr])\nhdr = CardHeader("Kaneo")');

        conversation = conversation.apply(
          event(
            '{"type":"ui_delta","turn_id":"t1","format":"openui",'
            r'"delta":", \"Book\", \"Terrace\")\n"}',
          ),
        );
        expect(liveUI.observe(conversation), isTrue);
        expect(
          liveUI.latest?.content,
          'root = Card([hdr])\nhdr = CardHeader("Kaneo")\ntip = Callout("info", "Book", "Terrace")',
        );
      }

      // Follow-up turn never shows the previous turn's card, then streams its own card.
      {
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
          'ai_ui': const {'v': 1, 'format': 'openui', 'status': 'complete', 'content': 'x'},
          'support_runtime': const {'role': 'assistant', 'turn_id': 't1'},
        });

        conversation = conversation.said('Reserve table T2 (Window for 2)');
        liveUI.observe(conversation);
        final waiting = reply('r2', {'generating': true});
        expect(liveUI.overlay([first, waiting]), isEmpty);

        conversation = conversation.apply(event('{"type":"responding","turn_id":"t2"}'));
        liveUI.observe(conversation);
        final writing = reply('r2', {
          'generating': true,
          'support_runtime': const {'role': 'assistant', 'turn_id': 't2'},
        });
        expect(liveUI.overlay([first, waiting]), isEmpty);
        expect(liveUI.overlay([first, writing]), isEmpty);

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
      }

      // Retracted OpenUI patch clears the turn's overlay both when newest and when superseded by t4.
      for (final hasNewerTurn in [false, true]) {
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
        if (hasNewerTurn) {
          conversation = conversation.apply(event('{"type":"responding","turn_id":"t4"}'));
        }
        liveUI.observe(conversation);
        final inFlight = reply('m3', {'generating': true, 'turn_id': 't3'});
        expect(liveUI.overlay([inFlight]), contains('m3'));
        expect(
          liveUI.overlay([
            reply('m-done', {'generating': false}),
          ]),
          isEmpty,
        );

        conversation = conversation.apply(
          event(
            r'{"type":"ui_completed","turn_id":"t2","format":"a2ui",'
            r'"content":"{\"createSurface\":{}}"}',
          ),
        );
        if (hasNewerTurn) {
          liveUI.observe(conversation);
        }
        conversation = conversation.apply(
          event(
            r'{"type":"ui_completed","turn_id":"t3","format":"openui","mode":"patch",'
            r'"content":"$party = 4"}',
          ),
        );

        expect(liveUI.observe(conversation), isTrue);
        expect(liveUI['t3'], isNull);
        expect(liveUI.overlay([inFlight]), isEmpty);
      }
    });
  });
}
