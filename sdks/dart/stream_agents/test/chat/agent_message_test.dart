import 'package:flutter_test/flutter_test.dart';
import 'package:stream_chat/stream_chat.dart' as stream;
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';
import 'package:stream_agents/src/chat/chat.dart';

void main() {
  group('AgentMessage', () {
    test("a reply's steps show in order, by their ids", () {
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
        ),
        LiveReasoning(),
      );

      expect(
        [for (final part in reply.parts) part.reasoning?.id ?? part.toolCall?.id],
        ['r1', 'c1'],
      );
    });

    test("the agent's reply is the assistant's", () {
      expect(AgentMessage.fromMessage(_reply('m1'), LiveReasoning()).role, AIMessageRole.assistant);
    });

    test("the person's message is theirs", () {
      final question = stream.Message(id: 'q1', text: 'Where is order A-1042?');

      expect(AgentMessage.fromMessage(question, LiveReasoning()).role, AIMessageRole.user);
    });

    test("a round of thinking shows whole from the reply's live updates", () {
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
      final reply = AgentMessage.fromMessage(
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

      expect(reply.reasoningText(reply.parts.single.reasoning!), 'Checking the refund policy.');
    });

    test('a reply shows the UI it is given over its own', () {
      final reply = AgentMessage.fromMessage(
        _reply('m1', extraData: {'ai_ui': _ui('stored')}),
        LiveReasoning(),
        live: {'ai_ui': _ui('streamed')},
      );

      expect(reply.uiDocument?.content, 'streamed');
    });

    test('a reply keeps its own custom data under the UI it is given', () {
      final reply = AgentMessage.fromMessage(
        _reply('m1', extraData: {'interrupted': true}),
        LiveReasoning(),
        live: {'interrupted': true, 'ai_ui': _ui('streamed')},
      );

      expect(reply.customData, containsPair('interrupted', true));
      expect(reply.customData, isNot(contains('ai_ui')));
    });

    test('a reply names the turn the router wrote it for', () {
      final reply = AgentMessage.fromMessage(
        _reply(
          'm1',
          extraData: {
            'support_runtime': {'turn_id': 't1'},
          },
        ),
        LiveReasoning(),
      );

      expect(reply.turnId, 't1');
    });

    test('a reply whose streamed UI changed is a different message', () {
      final reasoning = LiveReasoning();
      final message = _reply('m1', extraData: {'generating': true});

      expect(
        AgentMessage.fromMessage(message, reasoning, live: {'ai_ui': _ui('Card()')}),
        isNot(AgentMessage.fromMessage(message, reasoning, live: {'ai_ui': _ui('Card(); Map()')})),
      );
    });

    test('a reply shown again unchanged is the same message', () {
      final reasoning = LiveReasoning();
      final message = _reply('m1');

      expect(
        AgentMessage.fromMessage(message, reasoning),
        AgentMessage.fromMessage(message, reasoning),
      );
    });

    test('a photo whose URL does not read is left out', () {
      final message = stream.Message(
        id: 'q1',
        attachments: [stream.Attachment(type: 'image', imageUrl: 'http://[::1')],
      );

      expect(AgentMessage.fromMessage(message, LiveReasoning()).attachments, isEmpty);
    });

    test('a photo on the message shows as one', () {
      final message = stream.Message(
        id: 'q1',
        attachments: [
          stream.Attachment(type: 'image', imageUrl: 'https://example.com/a.jpg', title: 'a.jpg'),
        ],
      );

      final [photo] = AgentMessage.fromMessage(message, LiveReasoning()).attachments;

      expect(photo.url, Uri.parse('https://example.com/a.jpg'));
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
