import 'dart:io';

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents/src/state/state.dart';
import 'package:stream_agents/src/ui/ui.dart';
import 'package:stream_agents_core/stream_agents_core.dart';
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';

import 'support/fake_router.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  HttpOverrides.global = null;

  group('AgentApprovalBanner', () {
    testWidgets(
      'handles null request, fromApproval states/callbacks, and AgentApprovalBanner.voice flow',
      (tester) async {
        // Null request renders SizedBox.shrink.
        await tester.pumpWidget(
          const MaterialApp(home: Scaffold(body: AgentApprovalBanner(request: null))),
        );
        expect(find.byType(AIToolApprovalCard), findsNothing);

        // AgentApprovalBanner.fromApproval: idle, sending, sent, and failed states + callbacks.
        var approveCount = 0;
        var declineCount = 0;
        const approval = AIToolApproval(
          title: 'Issue refund?',
          reason: 'to refund the damaged order',
          message: 'Refunds \$42.00 to the card on file.',
          allowTitle: 'Approve refund',
          declineTitle: 'Decline refund',
        );

        await tester.pumpWidget(
          MaterialApp(
            home: Scaffold(
              body: AgentApprovalBanner.fromApproval(
                approval: approval,
                state: const AIToolApprovalIdle(),
                onApprove: () => approveCount++,
                onDecline: () => declineCount++,
              ),
            ),
          ),
        );

        expect(find.text('Issue refund?'), findsOneWidget);
        expect(find.text('To refund the damaged order.'), findsOneWidget);
        expect(find.text('Refunds \$42.00 to the card on file.'), findsOneWidget);

        await tester.tap(find.text('Approve refund'));
        await tester.pump();
        expect(approveCount, 1);

        await tester.tap(find.text('Decline refund'));
        await tester.pump();
        expect(declineCount, 1);

        // Sending state: buttons disabled and tapping does not invoke callbacks.
        await tester.pumpWidget(
          MaterialApp(
            home: Scaffold(
              body: AgentApprovalBanner.fromApproval(
                approval: approval,
                state: const AIToolApprovalSending(AIToolApprovalDecision.allowed),
                onApprove: () => approveCount++,
                onDecline: () => declineCount++,
              ),
            ),
          ),
        );
        await tester.pump();
        expect(find.bySemanticsLabel('Sending your answer…'), findsOneWidget);

        await tester.tap(find.text('Approve refund'));
        await tester.pump();
        expect(approveCount, 1);

        // Sent state: shows Sent indicator and keeps buttons disabled.
        await tester.pumpWidget(
          MaterialApp(
            home: Scaffold(
              body: AgentApprovalBanner.fromApproval(
                approval: approval,
                state: const AIToolApprovalSent(AIToolApprovalDecision.allowed),
                onApprove: () => approveCount++,
                onDecline: () => declineCount++,
              ),
            ),
          ),
        );
        await tester.pump();
        expect(find.text('Sent'), findsOneWidget);

        await tester.tap(find.text('Decline refund'));
        await tester.pump();
        expect(declineCount, 1);

        // Failed state: shows failure message and re-enables buttons.
        await tester.pumpWidget(
          MaterialApp(
            home: Scaffold(
              body: AgentApprovalBanner.fromApproval(
                approval: approval,
                state: const AIToolApprovalFailed(AIToolApprovalDecision.allowed, 'offline'),
                onApprove: () => approveCount++,
                onDecline: () => declineCount++,
              ),
            ),
          ),
        );
        await tester.pump();
        expect(find.text("Your answer couldn't be sent. Try again."), findsOneWidget);

        await tester.tap(find.text('Approve refund'));
        await tester.pump();
        expect(approveCount, 2);

        // AgentApprovalBanner.voice binds to AIVoiceController and submits decisions end-to-end.
        late UiTestRouter router;
        late StreamAgents agents;
        late AgentSession session;
        late AIVoiceController voice;

        await tester.runAsync(() async {
          router = await UiTestRouter.start();
          agents = StreamAgents(url: router.url, customerId: 'acme')
            ..setUser(const StreamUser(id: 'ada'), token: () async => 'token');
          final tool = AgentTool(
            name: 'book_flight',
            description: 'Book a flight',
            approval: const ToolApproval(
              title: 'Book flight to Ohrid?',
              allowTitle: 'Book now',
              declineTitle: 'Cancel',
            ),
            run: (_) async => 'booked',
          );
          session = await agents.chat(SessionOptions(tools: [tool]));
          // ignore: invalid_use_of_internal_member
          voice = AIVoiceController.attached(openSession: () async => session);
          await voice.start();
        });

        await tester.pumpWidget(
          MaterialApp(
            home: Scaffold(body: AgentApprovalBanner.voice(voice: voice)),
          ),
        );
        expect(find.byType(AIToolApprovalCard), findsNothing);

        // Trigger a tool approval over the session socket.
        await tester.runAsync(() async {
          router.latestSocket.send({
            'type': 'tool_call',
            'id': 'call-voice-1',
            'name': 'book_flight',
            'arguments': '{}',
            'run': true,
          });
          await waitUntil(() => voice.pendingApproval.value?.id == 'call-voice-1');
        });
        await tester.pump();

        expect(find.text('Book flight to Ohrid?'), findsOneWidget);
        expect(find.text('Book now'), findsOneWidget);
        expect(find.text('Cancel'), findsOneWidget);

        // Tap approve and verify tool_approval command is sent.
        await tester.tap(find.text('Book now'));
        await tester.pump();
        await pumpUntil(
          tester,
          () => router.commands.any(
            (c) =>
                c['type'] == 'tool_approval' &&
                c['tool_call_id'] == 'call-voice-1' &&
                c['allowed'] == true,
          ),
        );
        await tester.pump();
        expect(find.byType(AIToolApprovalCard), findsNothing);

        // Trigger a second approval and tap decline.
        await tester.runAsync(() async {
          router.latestSocket.send({
            'type': 'tool_call',
            'id': 'call-voice-2',
            'name': 'book_flight',
            'arguments': '{}',
            'run': true,
          });
          await waitUntil(() => voice.pendingApproval.value?.id == 'call-voice-2');
        });
        await tester.pump();

        await tester.tap(find.text('Cancel'));
        await tester.pump();
        await pumpUntil(
          tester,
          () => router.commands.any(
            (c) =>
                c['type'] == 'tool_approval' &&
                c['tool_call_id'] == 'call-voice-2' &&
                c['allowed'] == false,
          ),
        );
        await tester.pump();
        expect(find.byType(AIToolApprovalCard), findsNothing);

        await tester.pumpWidget(const SizedBox.shrink());
        await tester.runAsync(() async {
          await voice.leave();
          voice.dispose();
          await session.close();
          agents.close();
          await router.close();
        });
      },
    );
  });
}
