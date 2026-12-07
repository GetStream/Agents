// Tests exercise internal AIChannelSync directly without exposing it publicly.
// ignore_for_file: invalid_use_of_internal_member

import 'dart:convert';
import 'dart:typed_data';

import 'package:flutter_test/flutter_test.dart';
import 'package:image/image.dart' as img;
import 'package:stream_agents/src/chat/chat.dart';
import 'package:stream_agents_core/stream_agents_core.dart';
import 'package:stream_chat/stream_chat.dart' as stream;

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

class _Watcher {
  _Watcher(
    AgentSession session,
    stream.Channel? channel, {
    bool ownsChannel = false,
    bool hasOlderMessages = false,
  }) {
    sync = AIChannelSync(
      session,
      channel,
      ownsChannel: ownsChannel,
      hasOlderMessages: hasOlderMessages,
      onMessages: (messages, older) {
        this.messages = messages;
        this.hasOlderMessages = older;
        notifications++;
      },
      onActivity: (activity) => this.activity = activity,
    );
  }

  late final AIChannelSync sync;
  List<AIMessage> messages = const [];
  bool hasOlderMessages = false;
  AIAgentActivity? activity;
  int notifications = 0;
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
  group('AIChannelSync', () {
    test(
      'syncs channel messages, live reasoning, streamed UI, and preserves unchanged snapshots',
      () async {
        // Excludes deleted messages, appends incoming messages, and preserves unchanged instances.
        await _withHarness((h) async {
          final channel = h.channelOf([
            _question('q1'),
            stream.Message(id: 'gone', text: 'Deleted', deletedAt: DateTime.utc(2026)),
          ]);
          final watcher = _Watcher(h.session, channel);
          h.track(watcher.sync.disconnect);
          expect([for (final m in watcher.messages) m.id], ['q1']);
          final before = watcher.messages.single;

          h.receive(channel, _reply('m1', text: 'It ships on Friday.'));
          await until(() => watcher.messages.length == 2);

          expect([for (final m in watcher.messages) m.id], ['q1', 'm1']);
          expect(watcher.messages.first, same(before));
        });

        // Assembles live reasoning windows for this channel while ignoring other channels.
        await _withHarness((h) async {
          final channel = h.channelOf([
            _reply('m1', generating: true, attachments: [_thinking]),
          ]);
          final watcher = _Watcher(h.session, channel);
          h.track(watcher.sync.disconnect);
          final before = watcher.messages.single;

          h.update(
            'messaging:elsewhere',
            _reply('m1', generating: true, reasoning: (0, 'Forged.')),
          );
          await pumpEventQueue();
          expect(watcher.messages.single, before);

          for (final (offset, text) in [(0, 'Checking '), (9, 'the refund policy.')]) {
            h.update(
              channel.cid!,
              _reply('m1', generating: true, attachments: [_thinking], reasoning: (offset, text)),
            );
          }

          await until(() {
            final reply = watcher.messages.last;
            return reply.reasoningText(reply.parts.single.reasoning!) ==
                'Checking the refund policy.';
          });
        });

        // Overlays socket-streamed UI over a reply being written.
        await _withHarness((h) async {
          final channel = h.channelOf([
            _reply(
              'm1',
              generating: true,
              extraData: {
                'support_runtime': {'turn_id': 't1'},
              },
            ),
          ]);
          final watcher = _Watcher(h.session, channel);
          h.track(watcher.sync.disconnect);
          final socket = await h.router.socket;

          socket
            ..send('{"type":"responding","turn_id":"t1"}')
            ..send(
              '{"type":"ui_delta","turn_id":"t1","format":"openui","version":"1",'
              r'"delta":"root = Card()\n"}',
            );

          await until(() => '${watcher.messages.single.uiDocument?.content}'.contains('Card()'));
        });
      },
    );

    test(
      'coalesces updates, invalidates cache on reasoning growth, and respects disconnect',
      () async {
        await _withHarness((h) async {
          final channel = h.channelOf([
            _reply('m1', generating: true, attachments: [_thinking]),
          ]);
          final watcher = _Watcher(h.session, channel);
          h.track(watcher.sync.disconnect);
          await pumpEventQueue();

          final beforeCount = watcher.notifications;
          final before = watcher.messages.single;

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

          expect(watcher.notifications - beforeCount, 1);
          final afterFirst = watcher.messages.single;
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

          final afterSecond = watcher.messages.single;
          expect(afterSecond, isNot(afterFirst));
          expect(
            afterSecond.reasoningText(afterSecond.parts.single.reasoning!),
            'First thought. Second thought.',
          );
        });

        // Disconnecting stops updates and disposes only owned channels.
        await _withHarness((h) async {
          final channel = h.channelOf([_question('q1')]);
          final watcher = _Watcher(h.session, channel);

          watcher.sync.disconnect();
          h.receive(channel, _reply('m1', text: 'It ships on Friday.'));
          await pumpEventQueue();

          expect([for (final m in watcher.messages) m.id], ['q1']);
          expect(channel.state, isNotNull);
        });

        await _withHarness((h) async {
          final channel = h.channelOf([_question('q1')]);
          final watcher = _Watcher(h.session, channel, ownsChannel: true);

          watcher.sync.disconnect();

          expect(channel.state, isNull);
        });
      },
    );

    test('memoizes incognito turns and opens unwatched sessions cleanly', () async {
      await _withHarness((h) async {
        final watcher = _Watcher(h.session, null);
        h.track(watcher.sync.disconnect);
        final socket = await h.router.socket;

        socket
          ..send('{"type":"responding","turn_id":"t1"}')
          ..send(
            '{"pending_work":false,"type":"responded","turn_id":"t1",'
            '"text":"First answer.","time_to_first_token_ms":50}',
          );
        await until(() => watcher.messages.lastOrNull?.text == 'First answer.');
        final firstTurn = watcher.messages.single;

        await h.session.responses.create('Follow up');
        await until(() => watcher.messages.length == 2);
        final userTurn = watcher.messages.last;
        expect(watcher.messages.first, same(firstTurn));

        socket
          ..send('{"type":"responding","turn_id":"t2"}')
          ..send(
            '{"pending_work":false,"type":"responded","turn_id":"t2",'
            '"text":"Second answer.","time_to_first_token_ms":50}',
          );
        await until(() => watcher.messages.lastOrNull?.text == 'Second answer.');

        expect(watcher.messages[0], same(firstTurn));
        expect(watcher.messages[1], same(userTurn));
      });

      await _withHarness((h) async {
        final unwatched = await h.agents.agent('support').chat(const SessionOptions(watch: false));
        final sync = await AIChannelSync.open(unwatched, onMessages: (_, _) {}, onActivity: (_) {});
        h.track(sync.disconnect);
        expect(sync.session, same(unwatched));
      });
    });

    test('tracks activity states including error on llm/sts and unaffected by stt', () async {
      await _withHarness((h) async {
        final watcher = _Watcher(h.session, h.channelOf());
        h.track(watcher.sync.disconnect);
        final socket = await h.router.socket;

        socket.send('{"type":"responding","turn_id":"t1"}');
        await until(
          () => watcher.activity == const AIAgentActivity(state: AIAgentActivityState.thinking),
        );

        socket.send('{"type":"delegated","skill":"refund_decision"}');
        await until(
          () =>
              watcher.activity ==
              const AIAgentActivity(
                state: AIAgentActivityState.checkingExternalSources,
                text: 'Working on refund decision',
              ),
        );
      });

      await _withHarness((h) async {
        final watcher = _Watcher(h.session, h.channelOf());
        h.track(watcher.sync.disconnect);
        final socket = await h.router.socket;

        socket
          ..send('{"type":"error","context":"llm","error":"provider 500"}')
          ..send('{"type":"delegated","skill":"refund_decision"}');
        await until(() => watcher.activity?.state == AIAgentActivityState.error);
        await pumpEventQueue();
        expect(watcher.activity?.state, AIAgentActivityState.error);

        socket.send('{"type":"responding","turn_id":"t2"}');
        await until(() => watcher.activity?.state == AIAgentActivityState.thinking);
      });

      await _withHarness((h) async {
        final watcher = _Watcher(h.session, h.channelOf());
        h.track(watcher.sync.disconnect);
        (await h.router.socket).send('{"type":"error","context":"sts","error":"provider 500"}');
        await until(() => watcher.activity?.state == AIAgentActivityState.error);
      });

      await _withHarness((h) async {
        final watcher = _Watcher(h.session, h.channelOf());
        h.track(watcher.sync.disconnect);
        final socket = await h.router.socket;

        socket
          ..send('{"type":"responding","turn_id":"t1"}')
          ..send('{"type":"error","context":"stt","error":"provider 500"}');
        await until(() => watcher.activity != null);
        await pumpEventQueue();
        expect(watcher.activity?.state, AIAgentActivityState.thinking);
      });
    });

    test('paginates older messages with full/short pages and waits on whenIdle', () async {
      final older = [for (var i = 0; i < 30; i++) 'old$i'];
      const userToken = 'eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJ1c2VyX2lkIjoiYWRhIn0.c2ln';

      await _withHarness((h) async {
        await h.client.connectUser(stream.User(id: 'ada'), userToken, connectWebSocket: false);
        h.router.page = older;
        final watcher = _Watcher(h.session, h.channelOf([_question('q1')]), hasOlderMessages: true);
        h.track(watcher.sync.disconnect);

        await watcher.sync.loadOlderMessages();

        final pagination = h.router.queried.single['messages']! as Map<String, Object?>;
        expect((pagination['id_lt'], pagination['limit']), ('q1', 30));
        expect([for (final m in watcher.messages) m.id], [...older, 'q1']);
        expect(watcher.hasOlderMessages, isTrue);
      });

      await _withHarness((h) async {
        await h.client.connectUser(stream.User(id: 'ada'), userToken, connectWebSocket: false);
        h.router.page = older.sublist(1);
        final watcher = _Watcher(h.session, h.channelOf([_question('q1')]), hasOlderMessages: true);
        h.track(watcher.sync.disconnect);

        await watcher.sync.loadOlderMessages();

        expect(watcher.hasOlderMessages, isFalse);
      });

      // whenIdle waits while channel message is generating and resolves on completion or disconnect.
      await _withHarness((h) async {
        final channel = h.channelOf([_reply('m1', generating: true)]);
        final watcher = _Watcher(h.session, channel);
        h.track(watcher.sync.disconnect);

        var completed = false;
        final waiting = watcher.sync.whenIdle().then((_) => completed = true);
        await pumpEventQueue();
        expect(completed, isFalse);

        h.update(channel.cid!, _reply('m1', text: 'Done.', generating: false));
        await waiting;
        expect(completed, isTrue);
      });

      await _withHarness((h) async {
        final channel = h.channelOf([_reply('m1', generating: true)]);
        final watcher = _Watcher(h.session, channel);

        var completed = false;
        final waiting = watcher.sync.whenIdle().then((_) => completed = true);
        await pumpEventQueue();
        expect(completed, isFalse);

        watcher.sync.disconnect();
        await waiting;
        expect(completed, isTrue);
      });
    });

    test(
      'decideTool answers waiting calls from agent replies and rejects forged/missing calls',
      () async {
        await _withHarness((h) async {
          final watcher = _Watcher(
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
          h.track(watcher.sync.disconnect);

          watcher.sync.decideTool('call-issue', allowed: false);

          expect(await (await h.router.socket).next(), {
            'type': 'tool_approval',
            'tool_call_id': 'call-issue',
            'allowed': false,
            'request_id': 'cmd-1',
            'turn_id': 't1',
          });
        });

        await _withHarness((h) async {
          final forged = _Watcher(
            h.session,
            h.channelOf([
              _reply('m1', author: 'mallory', attachments: [_waiting('call-issue')]),
            ]),
          );
          h.track(forged.sync.disconnect);

          expect(
            () => forged.sync.decideTool('call-issue', allowed: true),
            throwsA(isA<ConfigurationException>()),
          );
        });

        await _withHarness((h) async {
          final empty = _Watcher(h.session, h.channelOf());
          h.track(empty.sync.disconnect);

          expect(
            () => empty.sync.decideTool('call-1', allowed: true),
            throwsA(isA<ConfigurationException>()),
          );
        });
      },
    );
  });

  group('Photos & AgentRequestOptions', () {
    test(
      'encodes ComposerAttachment photos with resizing, concurrency, order, and failures',
      () async {
        for (final (input, expected) in [
          ((2560, 1440), (1280, 720)),
          ((3000, 1), (1280, 1)),
          ((640, 480), (640, 480)),
        ]) {
          final [image] = await Photos.sources([_png(input.$1, input.$2)]);
          final jpeg = img.decodeJpg(_bytesOf(image.url))!;
          expect((jpeg.width, jpeg.height), expected);
        }

        const sizes = [(100, 50), (200, 100), (300, 150), (400, 200), (500, 250)];
        final images = await Photos.sources([for (final (w, h) in sizes) _png(w, h)]);
        expect([
          for (final image in images)
            () {
              final decoded = img.decodeJpg(_bytesOf(image.url))!;
              return (decoded.width, decoded.height);
            }(),
        ], sizes);

        final bad1 = ComposerAttachment.fromBytes(
          bytes: Uint8List.fromList([1, 2, 3]),
          name: 'notes.pdf',
        );
        final bad2 = ComposerAttachment.fromBytes(
          bytes: Uint8List.fromList([4, 5, 6]),
          name: 'broken.bin',
        );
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
          failed: const <ComposerAttachment>[],
        ));

        final voiceNote = AudioNotes.fromBytes(Uint8List.fromList([1, 2, 3, 4]));
        const baseOptions = AgentRequestOptions(
          maxOutputTokens: 256,
          reasoningEffort: 'high',
          uiAction: {'v': 1, 'name': 'choose', 'text_seen': 'Compare plans'},
        );
        final withAudio = baseOptions.copyWith(audio: voiceNote);
        expect(withAudio, isNot(baseOptions));
        expect(withAudio.hashCode, baseOptions.copyWith(audio: voiceNote).hashCode);
        expect(withAudio.toString(), contains('audio:'));
      },
    );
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
    if (reasoning != null) 'reasoning': {'id': 'r1', 'offset': reasoning.$1, 'text': reasoning.$2},
    ...extraData,
  },
);

stream.Attachment _waiting(String id) => stream.Attachment(
  type: 'ai_tool_call',
  id: id,
  extraData: const {'name': 'issue_refund', 'status': 'awaiting_approval'},
);

ComposerAttachment _png(int width, int height) {
  final image = img.Image(width: width, height: height);
  return ComposerAttachment.fromBytes(
    bytes: Uint8List.fromList(img.encodePng(image)),
    name: '${width}x$height.png',
    mimeType: 'image/png',
  );
}

Uint8List _bytesOf(String dataUrl) {
  final comma = dataUrl.indexOf(',');
  return base64Decode(dataUrl.substring(comma + 1));
}
