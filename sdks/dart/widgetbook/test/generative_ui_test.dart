// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_voice/stream_agents_voice.dart';
import 'package:stream_agents_widgetbook/support/fixtures.dart';

void main() {
  for (final (name, theme) in [
    ('light', AITheme.light().toThemeData()),
    ('dark', AITheme.dark().toThemeData()),
  ]) {
    for (final message in [previewA2UIMessage, previewOpenUIMessage]) {
      testWidgets('the ${message.uiDocument!.format} card draws and a tap reaches send, in $name', (
        tester,
      ) async {
        await tester.pumpWidget(
          MaterialApp(
            theme: theme,
            home: Scaffold(
              body: PreviewUIHost(
                builder: (context, ui) =>
                    AssistantMessageItem(message: message, ui: ui, showReplyActions: false),
              ),
            ),
          ),
        );
        await tester.pumpAndSettle();

        // The card shows in place of the reply's text.
        expect(find.textContaining('Order A-1042'), findsOneWidget);
        expect(find.text('Here is order A-1042.'), findsNothing);

        await tester.tap(find.text('Track the courier'));
        await tester.pumpAndSettle();
        expect(find.text('Card action: Track the courier'), findsOneWidget);
      });
    }
  }

  testWidgets("with a controller's sendUIAction, a tap on a card shows as the person's message", (
    tester,
  ) async {
    final controller = AgentSessionController.preview(
      messages: [
        AIMessage(id: 'q1', role: MessageRole.user, text: 'Where is my order?'),
        previewA2UIMessage,
      ],
    );
    addTearDown(controller.dispose);
    await tester.pumpWidget(
      MaterialApp(
        theme: AITheme.light().toThemeData(),
        home: Scaffold(
          body: PreviewUIHost(
            send: controller.sendUIAction,
            builder: (context, ui) => AgentSessionView(controller: controller, ui: ui),
          ),
        ),
      ),
    );
    await tester.pumpAndSettle();

    await tester.tap(find.text('Track the courier'));
    await tester.pumpAndSettle();

    expect(
      controller.messages.value.where((message) => message.role == MessageRole.user).last.text,
      'Track the courier',
    );
    expect(find.text('Card action: Track the courier'), findsNothing);
  });
}
