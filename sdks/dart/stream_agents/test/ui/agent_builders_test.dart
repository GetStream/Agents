import 'dart:io';

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents/src/state/state.dart';
import 'package:stream_agents/src/ui/ui.dart';
import 'package:stream_agents_core/stream_agents_core.dart';

import '../support/fake_router.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  HttpOverrides.global = null;

  group('AgentSessionBuilder', () {
    testWidgets(
      'AISessionSnapshot and AgentSessionBuilder rebuild on updates, swap controllers, and clean up',
      (tester) async {
        late FakeTestRouter router;
        late StreamAgents agents;
        late AISessionController controllerA;
        late AISessionController controllerB;

        await tester.runAsync(() async {
          router = await FakeTestRouter.start();
          agents = StreamAgents(url: router.url, customerId: 'acme')
            ..setUser(const StreamUser(id: 'ada'), token: () async => 'token');
          controllerA = AISessionController(agents: agents, lazy: true);
          controllerB = AISessionController(agents: agents, lazy: true);
        });

        final snapshots = <AISessionSnapshot>[];
        const staticChild = Text('static-child');

        await tester.pumpWidget(
          MaterialApp(
            home: AgentSessionBuilder(
              controller: controllerA,
              child: staticChild,
              builder: (context, snapshot, child) {
                snapshots.add(snapshot);
                return Column(
                  children: [
                    Text('id:${snapshot.activeSessionId ?? 'none'}'),
                    Text('msgs:${snapshot.messages.length}'),
                    ?child,
                  ],
                );
              },
            ),
          ),
        );

        expect(find.text('id:none'), findsOneWidget);
        expect(find.text('msgs:0'), findsOneWidget);
        expect(find.text('static-child'), findsOneWidget);
        expect(AISessionSnapshot.fromController(controllerA), equals(snapshots.first));
        expect(
          AISessionSnapshot.fromController(controllerA).hashCode,
          equals(snapshots.first.hashCode),
        );

        await tester.runAsync(() async {
          await controllerA.send('Hello from A');
          router.latestSocket
            ..send({'type': 'responding', 'turn_id': 't1'})
            ..send({'type': 'responded', 'turn_id': 't1', 'text': 'Reply from A'});
          await waitUntil(
            () => controllerA.conversation.messages.any((m) => m.text == 'Reply from A'),
          );
        });
        await tester.pump();

        expect(find.text('id:s1'), findsOneWidget);
        expect(snapshots.last.messages.any((m) => m.text == 'Reply from A'), isTrue);

        // Swap to controllerB via didUpdateWidget.
        await tester.pumpWidget(
          MaterialApp(
            home: AgentSessionBuilder(
              controller: controllerB,
              child: staticChild,
              builder: (context, snapshot, child) {
                snapshots.add(snapshot);
                return Text('id:${snapshot.activeSessionId ?? 'none'}');
              },
            ),
          ),
        );
        expect(find.text('id:none'), findsOneWidget);

        final countBeforeAUpdate = snapshots.length;
        await tester.runAsync(() async {
          // Closing controllerA must not notify the widget now attached to controllerB.
          await controllerA.close();
        });
        await tester.pump();
        expect(snapshots.length, countBeforeAUpdate);

        // Sending on controllerB DOES rebuild the widget.
        await tester.runAsync(() async {
          await controllerB.send('Hello from B');
        });
        await tester.pump();
        expect(find.text('id:s2'), findsOneWidget);

        // Unmount and verify disposing/updating controllerB throws no errors.
        await tester.pumpWidget(const SizedBox.shrink());
        await tester.runAsync(() async {
          controllerA.dispose();
          await controllerB.close();
          controllerB.dispose();
          agents.close();
          await router.close();
        });
      },
    );
  });
}
