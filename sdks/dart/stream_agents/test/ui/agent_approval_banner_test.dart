// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents/src/ui/ui.dart';
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  group('AgentApprovalBanner', () {
    testWidgets('handles null request and fromApproval states/callbacks', (tester) async {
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
    });
  });
}
