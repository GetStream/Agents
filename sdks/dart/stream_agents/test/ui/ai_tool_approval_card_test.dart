// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents/src/chat/chat.dart';
import 'package:stream_agents/src/ui/ui.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  group('AIToolApprovalCard', () {
    testWidgets('handles null request and idle/sending/sent/failed states and callbacks', (
      tester,
    ) async {
      // Null request renders SizedBox.shrink.
      await tester.pumpWidget(
        const MaterialApp(home: Scaffold(body: AIToolApprovalCard.fromRequest(request: null))),
      );
      expect(find.byType(FilledButton), findsNothing);
      expect(find.byType(OutlinedButton), findsNothing);

      // Direct AIToolApprovalCard: idle, sending, sent, and failed states + callbacks.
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
            body: AIToolApprovalCard(
              approval: approval,
              state: const AIToolApprovalIdle(),
              onApprove: () => approveCount++,
              onDecline: () => declineCount++,
            ),
          ),
        ),
      );

      expect(find.text('Issue refund?'), findsOneWidget);
      expect(find.text('to refund the damaged order'), findsOneWidget);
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
            body: AIToolApprovalCard(
              approval: approval,
              state: const AIToolApprovalSending(AIToolApprovalDecision.allowed),
              onApprove: () => approveCount++,
              onDecline: () => declineCount++,
            ),
          ),
        ),
      );
      await tester.pump();
      expect(find.byType(CircularProgressIndicator), findsOneWidget);

      await tester.tap(find.text('Decline refund'));
      await tester.pump();
      expect(declineCount, 1);

      // Sent state: shows Allowed indicator and hides action buttons.
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: AIToolApprovalCard(
              approval: approval,
              state: const AIToolApprovalSent(AIToolApprovalDecision.allowed),
              onApprove: () => approveCount++,
              onDecline: () => declineCount++,
            ),
          ),
        ),
      );
      await tester.pump();
      expect(find.text('Allowed'), findsOneWidget);
      expect(find.text('Decline refund'), findsNothing);

      // Failed state: shows failure message and re-enables buttons.
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: AIToolApprovalCard(
              approval: approval,
              state: const AIToolApprovalFailed(AIToolApprovalDecision.allowed, 'offline'),
              onApprove: () => approveCount++,
              onDecline: () => declineCount++,
            ),
          ),
        ),
      );
      await tester.pump();
      expect(find.text('Could not send your response. Please try again.'), findsOneWidget);

      await tester.tap(find.text('Approve refund'));
      await tester.pump();
      expect(approveCount, 2);
    });
  });

  group('AIToolAuthorizationCard', () {
    testWidgets('handles connect, decline, and waiting/sent/failed states', (tester) async {
      var connects = 0;
      var declines = 0;
      final auth = AIToolAuthorization(
        title: 'Connect Google Calendar',
        message: 'Sign in to check your availability.',
        url: Uri.parse('https://example.com/oauth'),
      );

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: AIToolAuthorizationCard(
              authorization: auth,
              state: const AIToolAuthorizationIdle(),
              onConnect: () => connects++,
              onDecline: () => declines++,
            ),
          ),
        ),
      );

      expect(find.text('Connect Google Calendar'), findsOneWidget);
      await tester.tap(find.text('Connect'));
      await tester.tap(find.text('Not now'));
      await tester.pump();
      expect(connects, 1);
      expect(declines, 1);

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: AIToolAuthorizationCard(
              authorization: auth,
              state: const AIToolAuthorizationFailed('denied'),
            ),
          ),
        ),
      );
      await tester.pump();
      expect(find.text('Connection did not finish. Please try again.'), findsOneWidget);
    });
  });
}
