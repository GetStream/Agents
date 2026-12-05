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
