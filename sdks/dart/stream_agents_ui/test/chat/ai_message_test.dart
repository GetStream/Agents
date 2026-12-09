import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_core/stream_agents_core.dart';
import 'package:stream_agents_ui/src/chat/chat.dart';
import 'package:stream_chat/stream_chat.dart' as stream;

void main() {
  group('AIToolCallPart', () {
    test('latestAnswer shows every call of the answer until the agent talks, then those not over, '
        'and none once done; shown keeps a reply\'s failures and retryable sign-ins', () {
      final now = DateTime.utc(2026, 12, 9, 12);
      final starts = <String, DateTime>{};
      var conversation = const Conversation();
      List<String> rows() => [
        for (final call in AIToolCallPart.latestAnswer(
          conversation,
          excluding: const {'t0'},
          startedAt: starts,
          now: now,
        ))
          '${call.id}:${call.status}',
      ];
      void play(List<String> frames) {
        for (final json in frames) {
          conversation = conversation.apply(AgentEvent.tryParse(json)!, at: now);
        }
      }

      String call(String phase, String turn, String id, String status, {int ms = 0}) =>
          '{"type":"tool_call.$phase","turn_id":"$turn","tool_call_id":"$id","tool":"$id",'
          '"status":"$status","started_at":"2026-12-09T11:00:00Z","duration_ms":$ms}';

      // A chat answer before the call, which the agent follows on the call with no word between.
      play([
        '{"type":"responding","turn_id":"t0"}',
        call('started', 't0', 'lookup', 'in_progress'),
        call('finished', 't0', 'lookup', 'success', ms: 30),
        '{"type":"responded","turn_id":"t0","text":"","pending_work":false}',
        '{"type":"responding","turn_id":"t1"}',
        call('finished', 't1', 'weather', 'success', ms: 420),
        call('progress', 't1', 'news', 'in_progress', ms: 1500),
        call('finished', 't1', 'stocks', 'failed', ms: 80),
      ]);
      expect(rows(), ['weather:completed', 'news:running', 'stocks:failed']);
      // Begun as long ago as it has run, on this device's clock, not the router's started_at.
      expect(starts['news'], now.subtract(const Duration(milliseconds: 1500)));

      // Once the agent talks, the calls it is done with go, a failure too.
      play(['{"type":"response_delta","turn_id":"t1","text":"Sunny, "}']);
      expect(rows(), ['news:running']);
      // The router says it responded while the agent still talks: the answer is not done yet.
      play(['{"type":"responded","turn_id":"t1","text":"Sunny, 21°.","pending_work":true}']);
      expect(rows(), ['news:running']);

      // A call still running when the answer is done goes with it.
      play(['{"type":"responded","turn_id":"t1","text":"Sunny, 21°.","pending_work":false}']);
      expect(rows(), isEmpty);

      final reply = [
        const AIToolCallPart(id: 'done', name: 'weather', status: AIToolCallStatus.completed),
        const AIToolCallPart(id: 'broke', name: 'stocks', status: AIToolCallStatus.failed),
        const AIToolCallPart(id: 'asking', name: 'mail', status: AIToolCallStatus.awaitingApproval),
        // A status this SDK does not know reads as not over, as in Kotlin and Swift.
        const AIToolCallPart(id: 'queued', name: 'fax', status: AIToolCallStatus('queued')),
        AIToolCallPart.fromJson(const {
          'id': 'expired',
          'name': 'gmail',
          'status': 'cancelled',
          'authorization': {
            'provider': 'gmail',
            'title': 'Connect Gmail',
            'url': 'https://example.com/connect',
            'status': 'expired',
          },
        }, id: 'expired'),
      ];
      expect(reply[3].isRunning, isTrue, reason: 'its timer goes on, as in Kotlin and Swift');
      List<String> ids(List<AIToolCallPart> calls) => [for (final call in calls) call.id];
      expect(ids(AIToolCallPart.shown(reply, saying: ' \n')), [
        'done',
        'broke',
        'asking',
        'queued',
        'expired',
      ]);
      expect(ids(AIToolCallPart.shown(reply, saying: 'Here.')), ['asking', 'queued', 'expired']);
      expect(ids(AIToolCallPart.shown(reply, saying: 'Here.', keepingFailures: true)), [
        'broke',
        'asking',
        'queued',
        'expired',
      ]);
    });
  });

  group('AIMessage', () {
    test('maps roles, ordered steps, turnId, and image/audio/video/file attachments', () {
      final reply = AIMessage.fromMessage(
        _reply(
          'm1',
          attachments: [
            stream.Attachment(
              type: 'ai_reasoning',
              id: 'r1',
              extraData: const {'status': 'completed'},
            ),
            stream.Attachment(
              type: 'ai_tool_call',
              id: 'c1',
              extraData: const {'status': 'completed', 'name': 'lookup_order'},
            ),
          ],
          extraData: {
            'support_runtime': {'turn_id': 't1'},
          },
        ),
        LiveReasoning(),
      );

      expect(reply.role, MessageRole.assistant);
      expect(
        [for (final part in reply.parts) part.reasoning?.id ?? part.toolCall?.id],
        ['r1', 'c1'],
      );
      expect(reply.turnId, 't1');

      final question = stream.Message(
        id: 'q1',
        text: 'Where is order A-1042?',
        attachments: [
          stream.Attachment(type: 'image', imageUrl: 'http://[::1'),
          stream.Attachment(type: 'image', imageUrl: 'https://example.com/a.jpg', title: 'a.jpg'),
        ],
      );
      final mapped = AIMessage.fromMessage(question, LiveReasoning());
      expect(mapped.role, MessageRole.user);
      expect(mapped.attachments, hasLength(1));
      expect(mapped.attachments.single.url, Uri.parse('https://example.com/a.jpg'));

      final media = AIMessage.fromMessage(
        stream.Message(
          id: 'm-media',
          text: 'Media',
          attachments: [
            stream.Attachment(
              type: 'voiceRecording',
              title: 'Voice note',
              assetUrl: 'https://cdn.example.com/voice.m4a',
              extraData: const {
                'duration': 12.5,
                'waveform_data': [0.2, 0.8, 0.5],
                'file_size': 4096,
                'mime_type': 'audio/mp4',
              },
            ),
            stream.Attachment(
              type: 'audio',
              assetUrl: 'https://cdn.example.com/clip.mp3',
              extraData: const {
                'duration_ms': 4200,
                'waveform': [0.4, 0.9],
              },
            ),
            stream.Attachment(
              type: 'video',
              title: 'Demo clip',
              assetUrl: 'https://cdn.example.com/demo.mp4',
              thumbUrl: 'https://cdn.example.com/demo.jpg',
              extraData: const {'duration': 30, 'file_size': 102400, 'mime_type': 'video/mp4'},
            ),
            stream.Attachment(
              type: 'file',
              title: 'Spec.pdf',
              titleLink: 'https://cdn.example.com/spec.pdf',
              extraData: const {'file_size': 2048, 'mime_type': 'application/pdf'},
            ),
          ],
        ),
        LiveReasoning(),
      );
      expect(media.attachments, hasLength(4));
      expect(media.attachments[0].kind, MessageAttachmentKind.audio);
      expect(media.attachments[0].url, Uri.parse('https://cdn.example.com/voice.m4a'));
      expect(media.attachments[0].mimeType, 'audio/mp4');
      expect(media.attachments[0].size, 4096);
      expect(media.attachments[0].extraData['duration'], 12.5);
      expect(media.attachments[0].extraData['waveform'], [0.2, 0.8, 0.5]);
      expect(media.attachments[1].kind, MessageAttachmentKind.audio);
      expect(media.attachments[1].extraData['duration_ms'], 4200);
      expect(media.attachments[1].extraData['waveform'], [0.4, 0.9]);
      expect(media.attachments[2].kind, MessageAttachmentKind.video);
      expect(media.attachments[2].url, Uri.parse('https://cdn.example.com/demo.mp4'));
      expect(media.attachments[2].extraData['thumb_url'], 'https://cdn.example.com/demo.jpg');
      expect(media.attachments[2].extraData['duration'], 30);
      expect(media.attachments[3].kind, MessageAttachmentKind.file);
      expect(media.attachments[3].url, Uri.parse('https://cdn.example.com/spec.pdf'));
      expect(media.attachments[3].name, 'Spec.pdf');
    });

    test('asks the person to allow a call or sign in only on a reply the agent wrote', () {
      stream.Message waitingFrom(String author) => stream.Message(
        id: 'm-$author',
        user: stream.User(id: author),
        attachments: [
          stream.Attachment(
            type: 'ai_tool_call',
            id: 'c1',
            extraData: const {'status': 'awaiting_approval', 'name': 'send_money'},
          ),
        ],
        extraData: const {'ai_generated': true},
      );

      final agents = AIMessage.fromMessage(waitingFrom('a1'), LiveReasoning(), agentId: 'a1');
      expect(agents.canAsk, isTrue);
      // Anybody in the channel can post the agent's steps, marked as the agent's reply.
      final forged = AIMessage.fromMessage(waitingFrom('mallory'), LiveReasoning(), agentId: 'a1');
      expect(forged.role, MessageRole.assistant);
      expect(forged.canAsk, isFalse);
      // A session that names no agent has no reply to trust.
      expect(AIMessage.fromMessage(waitingFrom('a1'), LiveReasoning()).canAsk, isFalse);
    });

    test('exposes live reasoning text, overlays live UI, and normalizes ai_ui metadata', () {
      final reasoning = LiveReasoning();
      for (final (offset, text) in [(0, 'Checking '), (9, 'the refund policy.')]) {
        reasoning.read(
          stream.Message(
            id: 'm1',
            extraData: {
              'reasoning': {'id': 'r1', 'offset': offset, 'text': text},
            },
          ),
        );
      }
      final withReasoning = AIMessage.fromMessage(
        _reply(
          'm1',
          attachments: [
            stream.Attachment(
              type: 'ai_reasoning',
              id: 'r1',
              extraData: const {'status': 'completed', 'preview': 'Checking'},
            ),
          ],
        ),
        reasoning,
      );
      expect(
        withReasoning.reasoningText(withReasoning.parts.single.reasoning!),
        'Checking the refund policy.',
      );

      final overlaid = AIMessage.fromMessage(
        _reply('m1', extraData: {'ai_ui': _ui('stored')}),
        LiveReasoning(),
        live: {'ai_ui': _ui('streamed')},
      );
      expect(overlaid.uiDocument?.content, 'streamed');

      final custom = AIMessage.fromMessage(
        _reply('m1', extraData: {'interrupted': true}),
        LiveReasoning(),
        live: {'interrupted': true, 'ai_ui': _ui('streamed')},
      );
      expect(custom.customData, containsPair('interrupted', true));
      expect(custom.customData, isNot(contains('ai_ui')));

      final blankUi = AIMessage.fromMessage(
        _reply(
          'm-blank',
          extraData: const {
            'ai_ui': {'format': 'openui', 'content': '   \n'},
          },
        ),
        LiveReasoning(),
      );
      expect(blankUi.uiDocument, isNull);

      final defaultFormat = AIMessage.fromMessage(
        _reply(
          'm-default-format',
          extraData: const {
            'ai_ui': {'status': 'STREAMING', 'content': 'root = Card([])'},
          },
        ),
        LiveReasoning(),
      );
      expect(defaultFormat.uiDocument?.format, 'openui');
      expect(defaultFormat.uiDocument?.isStreaming, isTrue);
      expect(defaultFormat.uiDocument?.content, 'root = Card([])');
    });

    test(
      'deduplicates sources and reflects identity, streamed UI, and reasoningRevision in ==',
      () {
        final reasoning = LiveReasoning();
        final unchanged = _reply('m1');
        expect(
          AIMessage.fromMessage(unchanged, reasoning),
          AIMessage.fromMessage(unchanged, reasoning),
        );

        final generating = _reply('m1', extraData: {'generating': true});
        expect(
          AIMessage.fromMessage(generating, reasoning, live: {'ai_ui': _ui('Card()')}),
          isNot(
            AIMessage.fromMessage(generating, reasoning, live: {'ai_ui': _ui('Card(); Map()')}),
          ),
        );

        final before = AIMessage.fromMessage(generating, reasoning, reasoningRevision: 1);
        final sameRev = AIMessage.fromMessage(generating, reasoning, reasoningRevision: 1);
        final after = AIMessage.fromMessage(generating, reasoning, reasoningRevision: 2);
        expect(before, sameRev);
        expect(before.hashCode, sameRev.hashCode);
        expect(before, isNot(after));

        final reply = AIMessage.fromMessage(
          _reply(
            'm-src',
            attachments: [
              stream.Attachment(
                type: 'ai_tool_call',
                id: 'tc-1',
                extraData: const {'status': 'completed', 'name': 'web_search'},
              ),
              stream.Attachment(
                type: 'ai_source',
                id: 'src-1',
                title: '  Stream Docs  ',
                extraData: const {'url': '  https://getstream.io/docs  ', 'citation': '[1]'},
              ),
              stream.Attachment(
                type: 'source',
                id: 'src-blank',
                extraData: const {'url': '   ', 'title': 'Ignored'},
              ),
              stream.Attachment(
                type: 'source',
                id: 'src-2',
                extraData: const {'url': 'https://dart.dev'},
              ),
            ],
            extraData: const {
              'support_message': {
                'sources': [
                  {'id': 'src-1', 'title': 'Duplicate', 'url': 'https://duplicate.example.com'},
                  {
                    'id': 'src-3',
                    'title': 'Flutter',
                    'url': 'https://flutter.dev',
                    'citation': '[3]',
                  },
                  {'url': 'https://no-id.example.com'},
                ],
              },
            },
          ),
          LiveReasoning(),
        );

        expect(reply.parts, hasLength(1));
        expect(reply.parts.single.toolCall?.id, 'tc-1');
        expect(reply.attachments, isEmpty);
        expect(reply.sources, const [
          AISource(
            id: 'src-1',
            title: 'Stream Docs',
            url: 'https://getstream.io/docs',
            citation: '[1]',
          ),
          AISource(id: 'src-2', title: 'https://dart.dev', url: 'https://dart.dev'),
          AISource(id: 'src-3', title: 'Flutter', url: 'https://flutter.dev', citation: '[3]'),
          AISource(
            id: 'source-2',
            title: 'https://no-id.example.com',
            url: 'https://no-id.example.com',
          ),
        ]);

        final topLevel = AIMessage.fromMessage(
          _reply(
            'm-top',
            extraData: const {
              'sources': [
                {'id': 'top-1', 'title': 'Top Source', 'url': 'https://top.example.com'},
              ],
            },
          ),
          LiveReasoning(),
        );
        expect(topLevel.sources, const [
          AISource(id: 'top-1', title: 'Top Source', url: 'https://top.example.com'),
        ]);
      },
    );
  });
}

stream.Message _reply(
  String id, {
  List<stream.Attachment> attachments = const [],
  Map<String, Object?> extraData = const {},
}) => stream.Message(
  id: id,
  text: '',
  attachments: attachments,
  extraData: {'ai_generated': true, ...extraData},
);

Map<String, Object?> _ui(String content) => {
  'format': 'openui',
  'status': 'complete',
  'content': content,
};
