import 'dart:typed_data';

import 'package:flutter_test/flutter_test.dart';
import 'package:image/image.dart' as img;
import 'package:stream_agents/src/chat/chat.dart';
import 'package:stream_agents/src/chat/photos.dart';
import 'package:stream_agents_core/stream_agents_core.dart';
import 'package:stream_chat/stream_chat.dart' as stream;
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';

import 'support/router.dart';

class _Harness {
  _Harness._(this.router, this.agents, this.client, this.session);

  final TestRouter router;
  final StreamAgents agents;
  final stream.StreamChatClient client;
  final AgentSession session;
  final _cleanups = <void Function()>[];

  static Future<_Harness> start() async {
    final router = await TestRouter.start();
    final agents = StreamAgents(url: router.url, customerId: 'acme')
      ..setUser(const StreamUser(id: 'ada'), token: () async => 'token');
    final client = stream.StreamChatClient('stream-key', baseURL: router.url.toString());
    final session = await agents.sessions.attach('s1');
    return _Harness._(router, agents, client, session);
  }

  stream.Channel channelOf([List<stream.Message> messages = const []]) {
    final channel = client.channel('messaging', id: 'agent-s1');
    channel.state = stream.ChannelClientState(
      channel,
      stream.ChannelState(
        channel: stream.ChannelModel(type: 'messaging', id: 'agent-s1'),
        messages: messages,
      ),
    );
    return channel;
  }

  void receive(stream.Channel channel, stream.Message message) => client.handleEvent(
    stream.Event(type: stream.EventType.messageNew, cid: channel.cid, message: message),
  );

  void update(String cid, stream.Message message) => client.handleEvent(
    stream.Event(type: stream.EventType.messageUpdated, cid: cid, message: message),
  );

  void track(void Function() cleanup) => _cleanups.add(cleanup);

  AIConversation<AgentMessage> conversationOf(AgentTransport transport) {
    final conversation = AIConversation(transport: transport);
    _cleanups.add(conversation.dispose);
    return conversation;
  }

  AIConversation<AgentMessage> keptConversation([List<stream.Message> messages = const []]) =>
      conversationOf(AgentTransport(session, channelOf(messages)));

  Future<void> dispose() async {
    for (final cleanup in _cleanups.reversed) {
      cleanup();
    }
    _cleanups.clear();
    await session.close();
    await client.dispose();
    agents.close();
    await router.close();
  }
}

Future<void> _withHarness(Future<void> Function(_Harness h) body) async {
  final harness = await _Harness.start();
  try {
    await body(harness);
  } finally {
    await harness.dispose();
  }
}

void main() {
  group('AgentTransport', () {
    group('shows', () {
      test(
        'channel messages, live reasoning, streamed UI, and preserves unchanged snapshots',
        () async {
          // Excludes deleted messages, appends incoming messages, and preserves unchanged instances.
          await _withHarness((h) async {
            final channel = h.channelOf([
              _question('q1'),
              stream.Message(id: 'gone', text: 'Deleted', deletedAt: DateTime.utc(2026)),
            ]);
            final conversation = h.conversationOf(AgentTransport(h.session, channel));
            expect([for (final m in conversation.messages) m.id], ['q1']);
            final before = conversation.messages.single;

            h.receive(channel, _reply('m1', text: 'It ships on Friday.'));
            await until(() => conversation.messages.length == 2);

            expect([for (final m in conversation.messages) m.id], ['q1', 'm1']);
            expect(conversation.messages.first, same(before));
          });

          // Assembles live reasoning windows for this channel while ignoring other channels.
          await _withHarness((h) async {
            final channel = h.channelOf([
              _reply('m1', generating: true, attachments: [_thinking]),
            ]);
            final conversation = h.conversationOf(AgentTransport(h.session, channel));
            final before = conversation.messages.single;

            h.update(
              'messaging:elsewhere',
              _reply('m1', generating: true, reasoning: (0, 'Forged.')),
            );
            await pumpEventQueue();
            expect(conversation.messages.single, before);

            for (final (offset, text) in [(0, 'Checking '), (9, 'the refund policy.')]) {
              h.update(
                channel.cid!,
                _reply('m1', generating: true, attachments: [_thinking], reasoning: (offset, text)),
              );
            }

            await until(() {
              final reply = conversation.messages.last;
              return reply.reasoningText(reply.parts.single.reasoning!) ==
                  'Checking the refund policy.';
            });
          });

          // Overlays socket-streamed UI over a reply being written.
          await _withHarness((h) async {
            final conversation = h.keptConversation([
              _reply(
                'm1',
                generating: true,
                extraData: {
                  'support_runtime': {'turn_id': 't1'},
                },
              ),
            ]);
            final socket = await h.router.socket;

            socket
              ..send('{"type":"responding","turn_id":"t1"}')
              ..send(
                '{"type":"ui_delta","turn_id":"t1","format":"openui","version":"1",'
                r'"delta":"root = Card()\n"}',
              );

            await until(
              () => '${conversation.messages.single.uiDocument?.content}'.contains('Card()'),
            );
          });
        },
      );

      test(
        'coalesces updates, invalidates cache on reasoning growth, and respects disconnect',
        () async {
          // Coalesces simultaneous messagesStream + messageUpdated into one publish, and invalidates
          // the cached AgentMessage when live reasoning grows on the same channel message.
          await _withHarness((h) async {
            final channel = h.channelOf([
              _reply('m1', generating: true, attachments: [_thinking]),
            ]);
            final conversation = h.conversationOf(AgentTransport(h.session, channel));
            await pumpEventQueue();

            var notifications = 0;
            conversation.addListener(() => notifications++);
            final before = conversation.messages.single;

            h.update(
              channel.cid!,
              _reply(
                'm1',
                text: 'Checking now.',
                generating: true,
                attachments: [_thinking],
                reasoning: (0, 'First thought.'),
              ),
            );
            await pumpEventQueue();

            expect(notifications, 1);
            final afterFirst = conversation.messages.single;
            expect(afterFirst, isNot(before));
            expect(afterFirst.text, 'Checking now.');
            expect(afterFirst.reasoningText(afterFirst.parts.single.reasoning!), 'First thought.');

            h.update(
              channel.cid!,
              _reply(
                'm1',
                text: 'Checking now.',
                generating: true,
                attachments: [_thinking],
                reasoning: (14, ' Second thought.'),
              ),
            );
            await pumpEventQueue();

            final afterSecond = conversation.messages.single;
            expect(afterSecond, isNot(afterFirst));
            expect(
              afterSecond.reasoningText(afterSecond.parts.single.reasoning!),
              'First thought. Second thought.',
            );
          });

          // Disconnecting stops updates and disposes only channels the transport owns.
          await _withHarness((h) async {
            final channel = h.channelOf([_question('q1')]);
            final transport = AgentTransport(h.session, channel);
            final conversation = h.conversationOf(transport);

            transport.disconnect();
            h.receive(channel, _reply('m1', text: 'It ships on Friday.'));
            await pumpEventQueue();

            expect([for (final m in conversation.messages) m.id], ['q1']);
            expect(channel.state, isNotNull);
          });

          await _withHarness((h) async {
            final channel = h.channelOf([_question('q1')]);
            final transport = AgentTransport(h.session, channel, ownsChannel: true);

            transport.disconnect();

            expect(channel.state, isNull);
          });
        },
      );

      test(
        'memoizes incognito turns and opens via open, aiConversation, and toAIConversation',
        () async {
          // Incognito turns render and memoize unchanged turns across follow-ups.
          await _withHarness((h) async {
            final conversation = h.conversationOf(AgentTransport(h.session, null));
            final socket = await h.router.socket;

            socket
              ..send('{"type":"responding","turn_id":"t1"}')
              ..send(
                '{"pending_work":false,"type":"responded","turn_id":"t1",'
                '"text":"First answer.","time_to_first_token_ms":50}',
              );
            await until(() => conversation.messages.lastOrNull?.text == 'First answer.');
            final firstTurn = conversation.messages.single;

            await h.session.responses.create('Follow up');
            await until(() => conversation.messages.length == 2);
            final userTurn = conversation.messages.last;
            expect(conversation.messages.first, same(firstTurn));

            socket
              ..send('{"type":"responding","turn_id":"t2"}')
              ..send(
                '{"pending_work":false,"type":"responded","turn_id":"t2",'
                '"text":"Second answer.","time_to_first_token_ms":50}',
              );
            await until(() => conversation.messages.lastOrNull?.text == 'Second answer.');

            expect(conversation.messages[0], same(firstTurn));
            expect(conversation.messages[1], same(userTurn));
          });

          // AgentTransport.open works on an unwatched session; aiConversation & toAIConversation
          // default to rate-only and forward composer and requestBuilder options.
          await _withHarness((h) async {
            final unwatched = await h.agents
                .agent('support')
                .chat(const SessionOptions(watch: false));
            final transport = await AgentTransport.open(unwatched);
            h.track(transport.disconnect);
            expect(transport.session, same(unwatched));

            final defaultConv = await aiConversation(h.session);
            h.track(defaultConv.dispose);
            expect(defaultConv.actions, AIConversationActions.rate);

            final composer1 = ChatComposerController();
            h.track(composer1.dispose);
            final withComposer = await aiConversation(h.session, composer: composer1);
            h.track(withComposer.dispose);
            expect(withComposer.composer, same(composer1));

            final composer2 = ChatComposerController();
            h.track(composer2.dispose);
            final viaExtension = await h.session.toAIConversation(
              composer: composer2,
              requestBuilder: (_) => const AgentRequestOptions(maxOutputTokens: 128),
            );
            h.track(viaExtension.dispose);
            expect(viaExtension.composer, same(composer2));
            expect(viaExtension.actions, AIConversationActions.rate);

            viaExtension.send('Hello from extension');
            await until(() => h.router.asked.length == 1);
            expect(h.router.asked.single['text'], 'Hello from extension');
            expect(h.router.asked.single['max_output_tokens'], 128);
          });
        },
      );
    });

    group('says the agent is', () {
      test('thinking while responding and working on delegated skills', () async {
        await _withHarness((h) async {
          final conversation = h.keptConversation();
          final socket = await h.router.socket;

          socket.send('{"type":"responding","turn_id":"t1"}');
          await until(
            () =>
                conversation.activity ==
                const AIAgentActivity(state: AIAgentActivityState.thinking),
          );

          socket.send('{"type":"delegated","skill":"refund_decision"}');
          await until(
            () =>
                conversation.activity ==
                const AIAgentActivity(
                  state: AIAgentActivityState.checkingExternalSources,
                  text: 'Working on refund decision',
                ),
          );
        });
      });

      test('in error on llm/sts failures, unaffected by stt, and cleared on next reply', () async {
        // LLM failure sets error, persists across delegated skill, and clears on next responding.
        await _withHarness((h) async {
          final conversation = h.keptConversation();
          final socket = await h.router.socket;

          socket
            ..send('{"type":"error","context":"llm","error":"provider 500"}')
            ..send('{"type":"delegated","skill":"refund_decision"}');
          await until(() => conversation.activity?.state == AIAgentActivityState.error);
          await pumpEventQueue();
          expect(conversation.activity?.state, AIAgentActivityState.error);

          socket.send('{"type":"responding","turn_id":"t2"}');
          await until(() => conversation.activity?.state == AIAgentActivityState.thinking);
        });

        // STS failure sets error activity.
        await _withHarness((h) async {
          final conversation = h.keptConversation();
          (await h.router.socket).send('{"type":"error","context":"sts","error":"provider 500"}');
          await until(() => conversation.activity?.state == AIAgentActivityState.error);
        });

        // STT failure leaves thinking activity intact.
        await _withHarness((h) async {
          final conversation = h.keptConversation();
          final socket = await h.router.socket;

          socket
            ..send('{"type":"responding","turn_id":"t1"}')
            ..send('{"type":"error","context":"stt","error":"provider 500"}');
          await until(() => conversation.activity != null);
          await pumpEventQueue();
          expect(conversation.activity?.state, AIAgentActivityState.thinking);
        });
      });
    });

    group('asks', () {
      test('sends text and requestBuilder options, and surfaces router failures', () async {
        await _withHarness((h) async {
          final conversation = h.keptConversation();
          conversation.send('Where is order A-1042?');
          await until(() => h.router.asked.length == 1);
          expect(h.router.asked.single['text'], 'Where is order A-1042?');
        });

        await _withHarness((h) async {
          final voiceNote = AudioNotes.fromBytes(Uint8List.fromList([1, 2, 3, 4]));
          final baseOptions = AgentRequestOptions(
            maxOutputTokens: 256,
            reasoningEffort: 'high',
            uiAction: {'v': 1, 'name': 'choose', 'text_seen': 'Compare plans'},
          );
          final withAudio = baseOptions.copyWith(audio: voiceNote);
          expect(withAudio, isNot(baseOptions));
          expect(withAudio.hashCode, baseOptions.copyWith(audio: voiceNote).hashCode);
          expect(withAudio.toString(), contains('audio:'));

          final transport = AgentTransport(
            h.session,
            h.channelOf(),
            requestBuilder: (request) => AgentRequestOptions(
              maxOutputTokens: 256,
              reasoningEffort: 'high',
              uiAction: {'v': 1, 'name': 'choose', 'text_seen': request.text},
              audio: voiceNote,
            ),
          );
          h.track(transport.disconnect);

          await transport.send(
            AIConversationRequest(
              kind: AIConversationRequestKind.message,
              text: 'Compare plans',
              messageId: 'q1',
            ),
          );

          expect(h.router.asked.single, {
            'text': 'Compare plans',
            'audio': {'url': voiceNote.url},
            'max_output_tokens': 256,
            'reasoning_effort': 'high',
            'ui_action': {'v': 1, 'name': 'choose', 'text_seen': 'Compare plans'},
            'request_id': isA<String>(),
          });
        });

        await _withHarness((h) async {
          h.router.refuseAsking = true;
          final transport = AgentTransport(h.session, h.channelOf());
          h.track(transport.disconnect);

          await expectLater(
            transport.send(
              AIConversationRequest(
                kind: AIConversationRequestKind.message,
                text: 'Where is order A-1042?',
                messageId: 'q1',
              ),
            ),
            throwsA(isA<RouterException>()),
          );
        });
      });

      test('encodes photos with resizing, concurrency, order preservation, and failures', () async {
        // Single-photo resizing rules (large, 1px tall, already small).
        for (final (input, expected) in [
          ((2560, 1440), (1280, 720)),
          ((3000, 1), (1280, 1)),
          ((640, 480), (640, 480)),
        ]) {
          final [image] = await AgentTransport.images([_png(input.$1, input.$2)]);
          final jpeg = img.decodeJpg(_bytesOf(image.url))!;
          expect((jpeg.width, jpeg.height), expected);
        }

        // Bounded-concurrency encoding preserves input order.
        const sizes = [(100, 50), (200, 100), (300, 150), (400, 200), (500, 250)];
        final images = await Photos.sources([for (final (w, h) in sizes) _png(w, h)]);
        expect([
          for (final image in images)
            () {
              final decoded = img.decodeJpg(_bytesOf(image.url))!;
              return (decoded.width, decoded.height);
            }(),
        ], sizes);

        // Photos.trySources separates failures in original order and handles empty lists.
        final bad1 = XFile.fromData(Uint8List.fromList([1, 2, 3]), name: 'notes.pdf');
        final bad2 = XFile.fromData(Uint8List.fromList([4, 5, 6]), name: 'broken.bin');
        final result = await Photos.trySources([
          _png(120, 60),
          bad1,
          _png(240, 120),
          bad2,
          _png(360, 180),
        ]);
        expect(result.failed, [same(bad1), same(bad2)]);
        expect(
          [
            for (final image in result.images)
              () {
                final decoded = img.decodeJpg(_bytesOf(image.url))!;
                return (decoded.width, decoded.height);
              }(),
          ],
          [(120, 60), (240, 120), (360, 180)],
        );
        expect(await Photos.trySources(const []), (
          images: const <AgentImage>[],
          failed: const <XFile>[],
        ));

        // Sending a non-photo file throws ConfigurationException without asking the router.
        await _withHarness((h) async {
          final transport = AgentTransport(h.session, h.channelOf());
          h.track(transport.disconnect);

          await expectLater(
            transport.send(
              AIConversationRequest(
                kind: AIConversationRequestKind.message,
                text: 'Read this',
                attachments: [bad1],
                messageId: 'q1',
              ),
            ),
            throwsA(isA<ConfigurationException>()),
          );
          expect(h.router.asked, isEmpty);
        });
      });

      test('stop interrupts an active reply and throws while socket is reconnecting', () async {
        await _withHarness((h) async {
          final transport = AgentTransport(h.session, h.channelOf());
          h.track(transport.disconnect);

          await transport.stop();
          expect((await (await h.router.socket).next())['type'], 'interrupt');
        });

        await _withHarness((h) async {
          final transport = AgentTransport(h.session, h.channelOf());
          h.track(transport.disconnect);

          await (await h.router.socket).close();
          await until(() => !h.session.isConnected.value);

          await expectLater(transport.stop(), throwsA(isA<SocketClosedException>()));
        });
      });
    });

    group('rate, sendUIAction, and pagination', () {
      test(
        'delegates rate or no-ops, and paginates older messages with full/short pages',
        () async {
          // rate delegates to onRate and no-ops when omitted.
          await _withHarness((h) async {
            final ratings = <(String, AIMessageRating?)>[];
            final channel = h.channelOf([_reply('m1', text: 'It ships on Friday.')]);
            final conversation = h.conversationOf(
              AgentTransport(
                h.session,
                channel,
                onRate: (reply, rating) async => ratings.add((reply.id, rating)),
              ),
            );
            final reply = conversation.messages.single;

            conversation.rate(reply, AIMessageRating.positive);
            await until(() => ratings.length == 1);

            conversation.rate(reply, null);
            await until(() => ratings.length == 2);
            expect(ratings, [('m1', AIMessageRating.positive), ('m1', null)]);

            final noop = AgentTransport(h.session, channel);
            h.track(noop.disconnect);
            await noop.rate(reply, AIMessageRating.negative);
          });

          // Full page (30) prepends messages before oldest and keeps hasOlderMessages true.
          final older = [for (var i = 0; i < 30; i++) 'old$i'];
          const userToken = 'eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJ1c2VyX2lkIjoiYWRhIn0.c2ln';

          await _withHarness((h) async {
            await h.client.connectUser(stream.User(id: 'ada'), userToken, connectWebSocket: false);
            h.router.page = older;
            final conversation = h.conversationOf(
              AgentTransport(h.session, h.channelOf([_question('q1')]), hasOlderMessages: true),
            );

            await conversation.loadOlderMessages();

            final pagination = h.router.queried.single['messages']! as Map<String, Object?>;
            expect((pagination['id_lt'], pagination['limit']), ('q1', 30));
            expect([for (final m in conversation.messages) m.id], [...older, 'q1']);
            expect(conversation.hasOlderMessages, isTrue);
          });

          // Short page (29) sets hasOlderMessages false.
          await _withHarness((h) async {
            await h.client.connectUser(stream.User(id: 'ada'), userToken, connectWebSocket: false);
            h.router.page = older.sublist(1);
            final conversation = h.conversationOf(
              AgentTransport(h.session, h.channelOf([_question('q1')]), hasOlderMessages: true),
            );

            await conversation.loadOlderMessages();

            expect(conversation.hasOlderMessages, isFalse);
          });
        },
      );

      test(
        'sendUIAction sends when idle, queues behind generating replies, and aborts on disconnect',
        () async {
          const action = AIUIAction(
            messageId: 'm1',
            format: AIUIFormat.openUI,
            name: 'select_option',
            label: 'Reserve table T2',
            payload: {'table': 'T2'},
          );

          // Sends immediately when idle.
          await _withHarness((h) async {
            final transport = AgentTransport(h.session, h.channelOf([_reply('m1', text: 'Pick.')]));
            h.track(transport.disconnect);

            await transport.sendUIAction(action);

            expect(h.router.asked.single['text'], 'Reserve table T2');
            expect(h.router.asked.single['ui_action'], action.toJson());
          });

          // Waits until a generating channel reply finishes.
          await _withHarness((h) async {
            final channel = h.channelOf([_reply('m1', generating: true)]);
            final transport = AgentTransport(h.session, channel);
            h.track(transport.disconnect);

            final sending = transport.sendUIAction(action);
            await pumpEventQueue();
            expect(h.router.asked, isEmpty);

            h.update(channel.cid!, _reply('m1', text: 'Pick a table.', generating: false));
            await sending;

            expect(h.router.asked.single['text'], 'Reserve table T2');
            expect(h.router.asked.single['ui_action'], action.toJson());
          });

          // Waits until a generating incognito turn finishes.
          await _withHarness((h) async {
            final transport = AgentTransport(h.session, null);
            h.track(transport.disconnect);
            final socket = await h.router.socket;

            socket.send('{"type":"responding","turn_id":"t1"}');
            await until(() => h.session.turnMessages.any((turn) => turn.isGenerating));

            final sending = transport.sendUIAction(action);
            await pumpEventQueue();
            expect(h.router.asked, isEmpty);

            socket.send(
              '{"pending_work":false,"type":"responded","turn_id":"t1",'
              '"text":"Pick a table.","time_to_first_token_ms":50}',
            );
            await sending;

            expect(h.router.asked.single['text'], 'Reserve table T2');
            expect(h.router.asked.single['ui_action'], action.toJson());
          });

          // Completes cleanly without sending if disconnected while waiting.
          await _withHarness((h) async {
            final channel = h.channelOf([_reply('m1', generating: true)]);
            final transport = AgentTransport(h.session, channel);

            final sending = transport.sendUIAction(action);
            await pumpEventQueue();
            expect(h.router.asked, isEmpty);

            transport.disconnect();
            await sending;

            expect(h.router.asked, isEmpty);
          });
        },
      );
    });

    group('decide and approver', () {
      test(
        'decide answers waiting calls from agent replies and rejects forged or missing calls',
        () async {
          // Answers a waiting call from the agent's own reply with request_id and turn_id.
          await _withHarness((h) async {
            final transport = AgentTransport(
              h.session,
              h.channelOf([
                _question('q1'),
                _reply(
                  'm1',
                  author: 'a1',
                  attachments: [_waiting('call-issue')],
                  extraData: {
                    'support_runtime': {'command_id': 'cmd-1', 'turn_id': 't1'},
                  },
                ),
              ]),
            );
            h.track(transport.disconnect);

            await transport.decide(_call('call-issue'), allowed: false);

            expect(await (await h.router.socket).next(), {
              'type': 'tool_approval',
              'tool_call_id': 'call-issue',
              'allowed': false,
              'request_id': 'cmd-1',
              'turn_id': 't1',
            });
          });

          // Refuses forged calls written by another member and missing calls.
          await _withHarness((h) async {
            final forged = AgentTransport(
              h.session,
              h.channelOf([
                _reply('m1', author: 'mallory', attachments: [_waiting('call-issue')]),
              ]),
            );
            h.track(forged.disconnect);

            await expectLater(
              forged.decide(_call('call-issue'), allowed: true),
              throwsA(isA<ConfigurationException>()),
            );
          });

          await _withHarness((h) async {
            final empty = AgentTransport(h.session, h.channelOf());
            h.track(empty.disconnect);

            await expectLater(
              empty.decide(_call('call-1'), allowed: true),
              throwsA(isA<ConfigurationException>()),
            );
          });
        },
      );

      test('approver binds user identity and wires optional sign-in connect and decline', () async {
        await _withHarness((h) async {
          final transport = AgentTransport(h.session, h.channelOf());
          h.track(transport.disconnect);

          final basic = transport.approver();
          expect(basic.identity.userId, 'ada');
          expect(basic.authorizer, isNull);

          final opened = <String>[];
          final withSignIn = transport.approver(
            signIn: (url) async {
              opened.add(url);
              return true;
            },
          );

          final connected = await withSignIn.authorizer!.connect(
            _call('call-1'),
            Uri.parse('https://example.com/login'),
          );
          expect(connected, isTrue);
          expect(opened, ['https://example.com/login']);

          await withSignIn.authorizer!.decline(_call('call-1'));
          expect(await (await h.router.socket).next(), {
            'type': 'tool_approval',
            'tool_call_id': 'call-1',
            'allowed': false,
          });
        });
      });
    });
  });
}

final _thinking = stream.Attachment(
  type: 'ai_reasoning',
  id: 'r1',
  extraData: const {'status': 'streaming', 'preview': 'Checking'},
);

stream.Message _question(String id) => stream.Message(id: id, text: 'Where is order A-1042?');

stream.Message _reply(
  String id, {
  String text = '',
  bool generating = false,
  String? author,
  List<stream.Attachment> attachments = const [],
  Map<String, Object?> extraData = const {},
  (int, String)? reasoning,
}) => stream.Message(
  id: id,
  text: text,
  user: author == null ? null : stream.User(id: author),
  attachments: attachments,
  extraData: {
    'ai_generated': true,
    'generating': generating,
    if (reasoning case (final offset, final text))
      'reasoning': {'id': 'r1', 'offset': offset, 'text': text},
    ...extraData,
  },
);

stream.Attachment _waiting(String id) => stream.Attachment.fromJson({
  'type': 'ai_tool_call',
  'id': id,
  'name': 'github_create_issue',
  'status': 'awaiting_approval',
  'executor': 'server',
  'approval': {'title': 'Open an issue?'},
});

AIToolCallPart _call(String id) =>
    AIToolCallPart(id: id, name: 'github_create_issue', status: AIToolCallStatus.awaitingApproval);

XFile _png(int width, int height) => XFile.fromData(
  img.encodePng(img.Image(width: width, height: height)),
  name: 'photo.png',
  mimeType: 'image/png',
);

Uint8List _bytesOf(String dataUri) => UriData.parse(dataUri).contentAsBytes();
