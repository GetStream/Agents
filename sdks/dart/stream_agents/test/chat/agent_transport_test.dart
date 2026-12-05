import 'dart:typed_data';

import 'package:flutter_test/flutter_test.dart';
import 'package:image/image.dart' as img;
import 'package:stream_chat/stream_chat.dart' as stream;
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';
import 'package:stream_agents/src/chat/chat.dart';
import 'package:stream_agents/src/core/core.dart';

import 'support/router.dart';

void main() {
  group('AgentTransport', () {
    late TestRouter router;
    late StreamAgents agents;
    late stream.StreamChatClient client;
    late AgentSession session;

    setUp(() async {
      router = await TestRouter.start();
      agents = StreamAgents(url: router.url, customerId: 'acme')
        ..setUser(const StreamUser(id: 'ada'), token: () async => 'token');
      client = stream.StreamChatClient('stream-key', baseURL: router.url.toString());
      session = await agents.sessions.attach('s1');
    });

    tearDown(() async {
      await session.close();
      await client.dispose();
      agents.close();
      await router.close();
    });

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

    AIConversation<AgentMessage> conversationOf(AgentTransport transport) {
      final conversation = AIConversation(transport: transport);
      addTearDown(conversation.dispose);
      return conversation;
    }

    AIConversation<AgentMessage> keptConversation([List<stream.Message> messages = const []]) =>
        conversationOf(AgentTransport(session, channelOf(messages)));

    group('shows', () {
      test("the channel's messages, but those deleted", () {
        final conversation = keptConversation([
          _question('q1'),
          stream.Message(id: 'gone', text: 'Deleted', deletedAt: DateTime.utc(2026)),
          _reply('m1', text: 'It ships on Friday.'),
        ]);

        expect([for (final m in conversation.messages) m.id], ['q1', 'm1']);
      });

      test('a message the channel receives', () async {
        final channel = channelOf([_question('q1')]);
        final conversation = conversationOf(AgentTransport(session, channel));

        receive(channel, _reply('m1', text: 'It ships on Friday.'));

        await until(() => conversation.messages.length == 2);
      });

      test("a reply's thinking whole, from its live updates", () async {
        final channel = channelOf([
          _reply('m1', generating: true, attachments: [_thinking]),
        ]);
        final conversation = conversationOf(AgentTransport(session, channel));

        for (final (offset, text) in [(0, 'Checking '), (9, 'the refund policy.')]) {
          update(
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

      test("nothing new for another channel's live update", () async {
        final channel = channelOf([
          _reply('m1', generating: true, attachments: [_thinking]),
        ]);
        final conversation = conversationOf(AgentTransport(session, channel));
        final before = conversation.messages.single;

        update('messaging:elsewhere', _reply('m1', generating: true, reasoning: (0, 'Forged.')));
        // Only an update that never arrives proves this: wait as long as one takes to arrive.
        await pumpEventQueue();

        expect(conversation.messages.single, before);
      });

      test('the UI the socket streams over a reply being written', () async {
        final conversation = keptConversation([
          _reply(
            'm1',
            generating: true,
            extraData: {
              'support_runtime': {'turn_id': 't1'},
            },
          ),
        ]);
        final socket = await router.socket;

        socket
          ..send('{"type":"responding","turn_id":"t1"}')
          ..send(
            '{"type":"ui_delta","turn_id":"t1","format":"openui","version":"1",'
            r'"delta":"root = Card()\n"}',
          );

        await until(() => '${conversation.messages.single.uiDocument?.content}'.contains('Card()'));
      });

      test('a message that did not change as it was, when another arrives', () async {
        final channel = channelOf([_question('q1')]);
        final conversation = conversationOf(AgentTransport(session, channel));
        final before = conversation.messages.single;

        receive(channel, _reply('m1', text: 'It ships on Friday.'));
        await until(() => conversation.messages.length == 2);

        expect(conversation.messages.first, same(before));
      });

      test("an incognito session's turns", () async {
        final conversation = conversationOf(AgentTransport(session, null));
        final socket = await router.socket;

        socket
          ..send('{"type":"responding","turn_id":"t1"}')
          ..send(
            '{"pending_work":false,"type":"responded","turn_id":"t1",'
            '"text":"It ships on Friday.","time_to_first_token_ms":90}',
          );

        await until(() => conversation.messages.lastOrNull?.text == 'It ships on Friday.');
      });
    });

    group('says the agent is', () {
      test('thinking while it responds', () async {
        final conversation = keptConversation();

        (await router.socket).send('{"type":"responding","turn_id":"t1"}');

        await until(
          () =>
              conversation.activity == const AIAgentActivity(state: AIAgentActivityState.thinking),
        );
      });

      test('working on the skills it named', () async {
        final conversation = keptConversation();

        (await router.socket)
          ..send('{"type":"responding","turn_id":"t1"}')
          ..send('{"type":"delegated","skill":"refund_decision"}');

        await until(
          () =>
              conversation.activity ==
              const AIAgentActivity(
                state: AIAgentActivityState.checkingExternalSources,
                text: 'Working on refund decision',
              ),
        );
      });

      test('not answering once the model failed', () async {
        final conversation = keptConversation();

        (await router.socket).send('{"type":"error","context":"llm","error":"provider 500"}');

        await until(() => conversation.activity?.state == AIAgentActivityState.error);
      });

      test('not answering once the speech-to-speech model failed', () async {
        final conversation = keptConversation();

        (await router.socket).send('{"type":"error","context":"sts","error":"provider 500"}');

        await until(() => conversation.activity?.state == AIAgentActivityState.error);
      });

      test('answering still when something else failed', () async {
        final conversation = keptConversation();
        final socket = await router.socket;

        socket
          ..send('{"type":"responding","turn_id":"t1"}')
          ..send('{"type":"error","context":"stt","error":"provider 500"}');
        await until(() => conversation.activity != null);
        // Only an error activity that never arrives proves this: let the frames be read.
        await pumpEventQueue();

        expect(conversation.activity?.state, AIAgentActivityState.thinking);
      });

      test('not answering until its next reply starts', () async {
        final conversation = keptConversation();
        final socket = await router.socket;

        socket
          ..send('{"type":"error","context":"llm","error":"provider 500"}')
          ..send('{"type":"delegated","skill":"refund_decision"}');
        await until(() => conversation.activity?.state == AIAgentActivityState.error);
        // The state changed after the failure; it is still the failure that shows.
        await pumpEventQueue();
        expect(conversation.activity?.state, AIAgentActivityState.error);

        socket.send('{"type":"responding","turn_id":"t2"}');
        await until(() => conversation.activity?.state == AIAgentActivityState.thinking);
      });
    });

    group('asks', () {
      test("with the person's text", () async {
        final conversation = keptConversation();

        conversation.send('Where is order A-1042?');

        await until(() => router.asked.length == 1);
        expect(router.asked.single['text'], 'Where is order A-1042?');
      });

      test('with a photo, shrunk to 1280 pixels', () async {
        final transport = AgentTransport(session, channelOf());
        addTearDown(transport.disconnect);

        final [image] = await AgentTransport.images([_png(2560, 1440)]);

        final jpeg = img.decodeJpg(_bytesOf(image.url))!;
        expect((jpeg.width, jpeg.height), (1280, 720));
      });

      test('with a photo one pixel high, kept one pixel high', () async {
        final [image] = await AgentTransport.images([_png(3000, 1)]);

        final jpeg = img.decodeJpg(_bytesOf(image.url))!;
        expect((jpeg.width, jpeg.height), (1280, 1));
      });

      test('with a small photo as large as it is', () async {
        final [image] = await AgentTransport.images([_png(640, 480)]);

        final jpeg = img.decodeJpg(_bytesOf(image.url))!;
        expect((jpeg.width, jpeg.height), (640, 480));
      });

      test('nothing with a file that is not a photo', () async {
        final transport = AgentTransport(session, channelOf());
        addTearDown(transport.disconnect);

        await expectLater(
          transport.send(
            AIConversationRequest(
              kind: AIConversationRequestKind.message,
              text: 'Read this',
              attachments: [
                XFile.fromData(Uint8List.fromList([1, 2, 3]), name: 'notes.pdf'),
              ],
              messageId: 'q1',
            ),
          ),
          throwsA(isA<ConfigurationException>()),
        );
        expect(router.asked, isEmpty);
      });
    });

    group('loads older messages', () {
      final older = [for (var i = 0; i < 30; i++) 'old$i'];

      setUp(
        () => client.connectUser(
          stream.User(id: 'ada'),
          'eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJ1c2VyX2lkIjoiYWRhIn0.c2ln',
          connectWebSocket: false,
        ),
      );

      test('before the oldest one loaded', () async {
        router.page = older;
        final conversation = conversationOf(
          AgentTransport(session, channelOf([_question('q1')]), hasOlderMessages: true),
        );

        await conversation.loadOlderMessages();

        final pagination = router.queried.single['messages']! as Map<String, Object?>;
        expect((pagination['id_lt'], pagination['limit']), ('q1', 30));
        expect([for (final m in conversation.messages) m.id], [...older, 'q1']);
      });

      test('and says there are more after a full page', () async {
        router.page = older;
        final conversation = conversationOf(
          AgentTransport(session, channelOf([_question('q1')]), hasOlderMessages: true),
        );

        await conversation.loadOlderMessages();

        expect(conversation.hasOlderMessages, isTrue);
      });

      test('and says there are none after a page one short', () async {
        router.page = older.sublist(1);
        final conversation = conversationOf(
          AgentTransport(session, channelOf([_question('q1')]), hasOlderMessages: true),
        );

        await conversation.loadOlderMessages();

        expect(conversation.hasOlderMessages, isFalse);
      });
    });

    test('send throws what asking failed with', () async {
      router.refuseAsking = true;
      final transport = AgentTransport(session, channelOf());
      addTearDown(transport.disconnect);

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

    test('stop on a socket that is reconnecting throws', () async {
      final transport = AgentTransport(session, channelOf());
      addTearDown(transport.disconnect);

      await (await router.socket).close();
      await until(() => !session.isConnected.value);

      await expectLater(transport.stop(), throwsA(isA<SocketClosedException>()));
    });

    test('stop interrupts the reply', () async {
      final transport = AgentTransport(session, channelOf());
      addTearDown(transport.disconnect);

      await transport.stop();

      expect((await (await router.socket).next())['type'], 'interrupt');
    });

    group('decide', () {
      test("answers a call as the agent's own reply shows it", () async {
        final transport = AgentTransport(
          session,
          channelOf([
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
        addTearDown(transport.disconnect);

        await transport.decide(_call('call-issue'), allowed: false);

        expect(await (await router.socket).next(), {
          'type': 'tool_approval',
          'tool_call_id': 'call-issue',
          'allowed': false,
          'request_id': 'cmd-1',
          'turn_id': 't1',
        });
      });

      test('reads no call from a reply somebody else wrote', () async {
        final transport = AgentTransport(
          session,
          channelOf([
            _reply('m1', author: 'mallory', attachments: [_waiting('call-issue')]),
          ]),
        );
        addTearDown(transport.disconnect);

        await expectLater(
          transport.decide(_call('call-issue'), allowed: true),
          throwsA(isA<ConfigurationException>()),
        );
      });

      test('refuses a call nothing shows waiting', () async {
        final transport = AgentTransport(session, channelOf());
        addTearDown(transport.disconnect);

        await expectLater(
          transport.decide(_call('call-1'), allowed: true),
          throwsA(isA<ConfigurationException>()),
        );
      });
    });

    group('approver', () {
      test('answers as the user setUser named', () {
        final transport = AgentTransport(session, channelOf());
        addTearDown(transport.disconnect);

        expect(transport.approver().identity.userId, 'ada');
      });

      test('offers no sign-in without signIn', () {
        final transport = AgentTransport(session, channelOf());
        addTearDown(transport.disconnect);

        expect(transport.approver().authorizer, isNull);
      });

      test('opens a sign-in at the URL the call waits on', () async {
        final transport = AgentTransport(session, channelOf());
        addTearDown(transport.disconnect);
        final opened = <String>[];

        final connected = await transport
            .approver(
              signIn: (url) async {
                opened.add(url);
                return true;
              },
            )
            .authorizer!
            .connect(_call('call-1'), Uri.parse('https://example.com/login'));

        expect(connected, isTrue);
        expect(opened, ['https://example.com/login']);
      });

      test('declines a sign-in on Not now', () async {
        final transport = AgentTransport(session, channelOf());
        addTearDown(transport.disconnect);

        await transport.approver(signIn: (_) async => true).authorizer!.decline(_call('call-1'));

        expect(await (await router.socket).next(), {
          'type': 'tool_approval',
          'tool_call_id': 'call-1',
          'allowed': false,
        });
      });
    });

    test('shows nothing more once disconnected', () async {
      final channel = channelOf([_question('q1')]);
      final transport = AgentTransport(session, channel);
      final conversation = conversationOf(transport);

      transport.disconnect();
      receive(channel, _reply('m1', text: 'It ships on Friday.'));
      // Only a message that never shows proves this: let the channel tell its listeners.
      await pumpEventQueue();

      expect([for (final m in conversation.messages) m.id], ['q1']);
    });

    test('lets go of the channel it set up once disconnected', () {
      final channel = channelOf([_question('q1')]);
      final transport = AgentTransport(session, channel, ownsChannel: true);

      transport.disconnect();

      expect(channel.state, isNull);
    });

    test("leaves a channel somebody else watched to them once disconnected", () {
      final channel = channelOf([_question('q1')]);
      final transport = AgentTransport(session, channel);

      transport.disconnect();

      expect(channel.state, isNotNull);
    });

    test('opens on a session opened without being followed', () async {
      final unwatched = await agents.agent('support').chat(const SessionOptions(watch: false));

      final transport = await AgentTransport.open(unwatched);
      addTearDown(transport.disconnect);

      expect(transport.session, same(unwatched));
    });

    test('aiConversation offers rating replies only', () async {
      final conversation = await aiConversation(session);
      addTearDown(conversation.dispose);

      expect(conversation.actions, AIConversationActions.rate);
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
