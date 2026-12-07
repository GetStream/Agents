// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents/stream_agents.dart';

/// Mirrors the text-only Quickstart in `stream_agents/README.md` using only the public
/// `package:stream_agents/stream_agents.dart` entrypoint so README drift fails CI.
class _QuickstartApp extends StatelessWidget {
  const _QuickstartApp({required this.session});

  final AISessionController session;

  @override
  Widget build(BuildContext context) => MaterialApp(
    home: Scaffold(
      appBar: AppBar(title: const Text('Support')),
      body: AgentChatView(
        controller: session,
        starters: const ['Where is order A-1042?', 'I need a refund'],
      ),
    ),
  );
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  testWidgets('text-only quickstart renders AgentChatView and disposes cleanly', (tester) async {
    StreamAgentsFlutter.ensureInitialized();

    final agents = StreamAgents(
      apiKey: 'test_api_key',
      user: const StreamUser(id: 'jlahey', name: 'Jim Lahey'),
      token: () async => 'test_token',
    );
    final session = AISessionController(agents: agents, autoOpen: false);

    await tester.pumpWidget(_QuickstartApp(session: session));
    await tester.pump();

    expect(tester.takeException(), isNull);
    expect(find.byType(AgentChatView), findsOneWidget);
    expect(find.text('Where is order A-1042?'), findsOneWidget);
    expect(find.text('I need a refund'), findsOneWidget);
    expect(find.byTooltip('Start voice'), findsNothing);

    // Unmount and dispose cleanly without leaking listeners or timers.
    await tester.pumpWidget(const SizedBox.shrink());
    await tester.pump();
    await session.close();
    session.dispose();
    await agents.dispose();
    expect(tester.takeException(), isNull);
  });
}
