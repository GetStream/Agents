import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents/src/chat/chat.dart';
import 'package:stream_chat/stream_chat.dart' as stream;
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';

void main() {
  group('AgentMessage', () {
    test('maps roles, ordered steps, turnId, and valid image attachments', () {
      final reply = AgentMessage.fromMessage(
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

      expect(reply.role, AIMessageRole.assistant);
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
      final mapped = AgentMessage.fromMessage(question, LiveReasoning());
      expect(mapped.role, AIMessageRole.user);
      expect(mapped.attachments, hasLength(1));
      expect(mapped.attachments.single.url, Uri.parse('https://example.com/a.jpg'));
    });

    test('exposes live reasoning text and overlays live UI while preserving customData', () {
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
      final withReasoning = AgentMessage.fromMessage(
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

      final overlaid = AgentMessage.fromMessage(
        _reply('m1', extraData: {'ai_ui': _ui('stored')}),
        LiveReasoning(),
        live: {'ai_ui': _ui('streamed')},
      );
      expect(overlaid.uiDocument?.content, 'streamed');

      final custom = AgentMessage.fromMessage(
        _reply('m1', extraData: {'interrupted': true}),
        LiveReasoning(),
        live: {'interrupted': true, 'ai_ui': _ui('streamed')},
      );
      expect(custom.customData, containsPair('interrupted', true));
      expect(custom.customData, isNot(contains('ai_ui')));
    });

    test('equality and hashCode reflect message identity, streamed UI, and reasoningRevision', () {
      final reasoning = LiveReasoning();
      final unchanged = _reply('m1');
      expect(
        AgentMessage.fromMessage(unchanged, reasoning),
        AgentMessage.fromMessage(unchanged, reasoning),
      );

      final generating = _reply('m1', extraData: {'generating': true});
      expect(
        AgentMessage.fromMessage(generating, reasoning, live: {'ai_ui': _ui('Card()')}),
        isNot(
          AgentMessage.fromMessage(generating, reasoning, live: {'ai_ui': _ui('Card(); Map()')}),
        ),
      );

      final before = AgentMessage.fromMessage(generating, reasoning, reasoningRevision: 1);
      final sameRev = AgentMessage.fromMessage(generating, reasoning, reasoningRevision: 1);
      final after = AgentMessage.fromMessage(generating, reasoning, reasoningRevision: 2);
      expect(before, sameRev);
      expect(before.hashCode, sameRev.hashCode);
      expect(before, isNot(after));
    });

    test('parses and deduplicates sources while excluding them from parts and attachments', () {
      final reply = AgentMessage.fromMessage(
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

      // `ai_source` / `source` must not become unsupported AIMessageParts or media attachments.
      expect(reply.parts, hasLength(1));
      expect(reply.parts.single.toolCall?.id, 'tc-1');
      expect(reply.attachments, isEmpty);

      expect(reply.sources, const [
        AgentSource(
          id: 'src-1',
          title: 'Stream Docs',
          url: 'https://getstream.io/docs',
          citation: '[1]',
        ),
        AgentSource(id: 'src-2', title: 'https://dart.dev', url: 'https://dart.dev'),
        AgentSource(id: 'src-3', title: 'Flutter', url: 'https://flutter.dev', citation: '[3]'),
        AgentSource(
          id: 'source-2',
          title: 'https://no-id.example.com',
          url: 'https://no-id.example.com',
        ),
      ]);

      // Falls back to top-level customData['sources'] when support_message.sources is absent.
      final topLevel = AgentMessage.fromMessage(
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
        AgentSource(id: 'top-1', title: 'Top Source', url: 'https://top.example.com'),
      ]);
    });

    test('normalizes ai_ui blank content, omitted format, and streaming status', () {
      final blankUi = AgentMessage.fromMessage(
        _reply(
          'm-blank',
          extraData: const {
            'ai_ui': {'format': 'openui', 'content': '   \n'},
          },
        ),
        LiveReasoning(),
      );
      expect(blankUi.uiDocument, isNull);

      final defaultFormat = AgentMessage.fromMessage(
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

    test('parses audio, voiceRecording, video, image, and file attachments with metadata', () {
      final message = stream.Message(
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
      );

      final mapped = AgentMessage.fromMessage(message, LiveReasoning());
      expect(mapped.attachments, hasLength(4));

      final voice = mapped.attachments[0];
      expect(voice.kind, 'audio');
      expect(voice.url, Uri.parse('https://cdn.example.com/voice.m4a'));
      expect(voice.mimeType, 'audio/mp4');
      expect(voice.size, 4096);
      expect(voice.extraData['duration'], 12.5);
      expect(voice.extraData['waveform'], [0.2, 0.8, 0.5]);

      final audio = mapped.attachments[1];
      expect(audio.kind, 'audio');
      expect(audio.extraData['duration_ms'], 4200);
      expect(audio.extraData['waveform'], [0.4, 0.9]);

      final video = mapped.attachments[2];
      expect(video.kind, 'video');
      expect(video.url, Uri.parse('https://cdn.example.com/demo.mp4'));
      expect(video.extraData['thumb_url'], 'https://cdn.example.com/demo.jpg');
      expect(video.extraData['duration'], 30);

      final file = mapped.attachments[3];
      expect(file.kind, AIMessageAttachmentKind.file);
      expect(file.url, Uri.parse('https://cdn.example.com/spec.pdf'));
      expect(file.name, 'Spec.pdf');
    });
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
