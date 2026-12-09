// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_ui/stream_agents_ui.dart';

// Draws an OpenUI document as a card with a button that sends an action.
class _CardRenderer extends AIUIRenderer {
  final received = <String>[];

  @override
  AIUIFormat get format => AIUIFormat.openUI;

  @override
  AIUIEngine createEngine(AIUIHosting host) => _CardEngine(host, received);
}

class _CardEngine extends AIUIEngine {
  _CardEngine(this.host, this.received);

  final AIUIHosting host;
  final List<String> received;

  @override
  void receive(AIUIDocument document, String messageId) => received.add(messageId);

  @override
  Widget? view(AIUIDocument document, String messageId) => TextButton(
    onPressed: () => host.send(
      AIUIAction(
        messageId: messageId,
        format: AIUIFormat.openUI,
        name: 'book',
        label: 'Book ${document.text}',
      ),
    ),
    child: Text('Card: ${document.text}'),
  );
}

// Draws an OpenUI document as two tabs, the first selected, which the person can switch, and a
// button that sends an action.
class _TabsRenderer extends AIUIRenderer {
  @override
  AIUIFormat get format => AIUIFormat.openUI;

  @override
  AIUIEngine createEngine(AIUIHosting host) => _TabsEngine(host);
}

class _TabsEngine extends AIUIEngine {
  _TabsEngine(this.host);

  final AIUIHosting host;

  @override
  void receive(AIUIDocument document, String messageId) {}

  @override
  Widget? view(AIUIDocument document, String messageId) => _Tabs(host: host, messageId: messageId);
}

class _Tabs extends StatefulWidget {
  const _Tabs({required this.host, required this.messageId});

  final AIUIHosting host;
  final String messageId;

  @override
  State<_Tabs> createState() => _TabsState();
}

class _TabsState extends State<_Tabs> {
  var _day = 'Saturday';

  @override
  Widget build(BuildContext context) => Column(
    children: [
      Text('Showing $_day'),
      TextButton(onPressed: () => setState(() => _day = 'Sunday'), child: const Text('Sunday')),
      TextButton(
        onPressed: () => widget.host.send(
          AIUIAction(
            messageId: widget.messageId,
            format: AIUIFormat.openUI,
            name: 'ask',
            label: 'Tell me more',
          ),
        ),
        child: const Text('Ask'),
      ),
    ],
  );
}

AIMessage _reply(String id, AIUIFormat format) => AIMessage(
  id: id,
  role: MessageRole.assistant,
  text: 'The plan in words',
  uiDocument: AIUIDocument(format: format, content: 'Ohrid'),
);

void main() {
  group('AgentSessionView(ui:)', () {
    late _CardRenderer renderer;
    late AgentSessionController controller;
    late AIUIHost host;

    void start(List<AIMessage> messages) {
      renderer = _CardRenderer();
      controller = AgentSessionController.preview(
        messages: [
          AIMessage(id: 'q1', role: MessageRole.user, text: 'Plan Ohrid'),
          ...messages,
        ],
      );
      host = AIUIHost(renderers: [renderer], send: controller.sendUIAction);
      addTearDown(() {
        host.dispose();
        controller.dispose();
      });
    }

    Widget app({AIUIBuilder? uiBuilder}) => MaterialApp(
      home: Scaffold(
        body: AgentSessionView(controller: controller, ui: host, uiBuilder: uiBuilder),
      ),
    );

    testWidgets("a reply's card shows in place of its text, and a tap reaches the agent", (
      tester,
    ) async {
      start([_reply('m1', AIUIFormat.openUI)]);

      await tester.pumpWidget(app());
      await tester.pump();

      expect(find.text('Card: Ohrid'), findsOneWidget);
      expect(find.text('The plan in words'), findsNothing);
      expect(renderer.received, ['m1']);

      await tester.tap(find.text('Card: Ohrid'));
      await tester.pump();
      await tester.pump();

      expect(
        controller.messages.value.where((message) => message.role == MessageRole.user).last.text,
        'Book Ohrid',
      );
    });

    testWidgets('the uiBuilder is asked first, and null falls through to the host', (tester) async {
      start([_reply('m1', AIUIFormat.openUI), _reply('m2', AIUIFormat.openUI)]);

      await tester.pumpWidget(
        app(
          uiBuilder: (context, document, messageId, send) =>
              messageId == 'm1' ? const Text('From the builder') : null,
        ),
      );
      await tester.pump();

      expect(find.text('From the builder'), findsOneWidget);
      expect(find.text('Card: Ohrid'), findsOneWidget);
    });

    testWidgets("a reply no renderer reads shows its text as markdown", (tester) async {
      start([_reply('m1', AIUIFormat.a2ui)]);

      await tester.pumpWidget(app());
      await tester.pump();

      expect(find.text('Card: Ohrid'), findsNothing);
      expect(find.text('The plan in words'), findsOneWidget);
    });

    testWidgets("a reply's UI keeps its state when the action it sends starts a new turn", (
      tester,
    ) async {
      controller = AgentSessionController.preview(
        messages: [
          AIMessage(id: 'q1', role: MessageRole.user, text: 'Plan Ohrid'),
          _reply('m1', AIUIFormat.openUI),
        ],
      );
      host = AIUIHost(renderers: [_TabsRenderer()], send: controller.sendUIAction);
      addTearDown(() {
        host.dispose();
        controller.dispose();
      });
      await tester.pumpWidget(app());
      await tester.pump();

      await tester.tap(find.text('Sunday'));
      await tester.pump();
      await tester.tap(find.text('Ask'));
      await tester.pumpAndSettle();

      expect(
        controller.messages.value.where((message) => message.role == MessageRole.user).last.text,
        'Tell me more',
      );
      expect(find.text('Showing Sunday', skipOffstage: false), findsOneWidget);
      expect(find.text('Showing Saturday', skipOffstage: false), findsNothing);
    });
  });
}
