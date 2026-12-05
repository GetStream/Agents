import 'dart:io';

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents/src/rtc/rtc.dart';
import 'package:stream_agents/src/state/state.dart';
import 'package:stream_agents/src/ui/ui.dart';
import 'package:stream_agents_core/stream_agents_core.dart';
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';

import 'support/fake_router.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  HttpOverrides.global = null;

  group('AgentBuilders', () {
    testWidgets(
      'AIVoiceSnapshot exposes getters/equality and AgentVoiceBuilder rebuilds, swaps, and cleans up',
      (tester) async {
        const presence = VoicePresence(
          agentState: AIVoiceAgentState.speaking,
          statusLabel: 'Speaking',
          speaker: VoiceSpeaker(isUser: false, level: 1.5),
          activeSkills: ['web_search'],
        );
        const caption = VoiceCaption(text: 'Hello', isUser: false);
        const first = AIVoiceSnapshot(
          presence: presence,
          caption: caption,
          isStarting: false,
          isJoined: true,
          isMuted: false,
          isCameraEnabled: false,
          cameraFacing: CameraFacing.back,
          call: null,
          localParticipant: null,
          liveUITurn: null,
          pendingApproval: null,
          approvalState: AIToolApprovalIdle(),
          failure: null,
        );
        const second = AIVoiceSnapshot(
          presence: presence,
          caption: caption,
          isStarting: false,
          isJoined: true,
          isMuted: false,
          isCameraEnabled: false,
          cameraFacing: CameraFacing.back,
          call: null,
          localParticipant: null,
          liveUITurn: null,
          pendingApproval: null,
          approvalState: AIToolApprovalIdle(),
          failure: null,
        );

        expect(first, equals(second));
        expect(first.hashCode, equals(second.hashCode));
        expect(first.agentState, AIVoiceAgentState.speaking);
        expect(first.statusLabel, 'Speaking');
        expect(first.speaker, const VoiceSpeaker(isUser: false, level: 1.5));
        expect(first.activeSkills, const ['web_search']);
        expect(first.audioLevel, 1.0);
        expect(first.isUserSpeaking, isFalse);

        const nanPresence = VoicePresence(
          agentState: AIVoiceAgentState.listening,
          statusLabel: 'Listening',
          speaker: VoiceSpeaker(isUser: true, level: double.nan),
        );
        const nanSnapshot = AIVoiceSnapshot(
          presence: nanPresence,
          caption: null,
          isStarting: false,
          isJoined: true,
          isMuted: false,
          isCameraEnabled: false,
          cameraFacing: CameraFacing.front,
          call: null,
          localParticipant: null,
          liveUITurn: null,
          pendingApproval: null,
          approvalState: AIToolApprovalIdle(),
          failure: null,
        );
        expect(nanSnapshot.audioLevel, 0.0);
        expect(nanSnapshot.isUserSpeaking, isTrue);

        late UiTestRouter router;
        late StreamAgents agents;
        late AIVoiceController voiceA;
        late AIVoiceController voiceB;

        await tester.runAsync(() async {
          router = await UiTestRouter.start();
          agents = StreamAgents(url: router.url, customerId: 'acme')
            ..setUser(const StreamUser(id: 'ada'), token: () async => 'token');
          voiceA = AIVoiceController.standalone(agents: agents);
          voiceB = AIVoiceController.standalone(agents: agents);
        });

        final builds = <AIVoiceSnapshot>[];

        await tester.pumpWidget(
          MaterialApp(
            home: AgentVoiceBuilder(
              controller: voiceA,
              builder: (context, snapshot, _) {
                builds.add(snapshot);
                return Text('muted:${snapshot.isMuted}');
              },
            ),
          ),
        );

        expect(find.text('muted:false'), findsOneWidget);

        await tester.runAsync(() => voiceA.setMuted(true));
        await tester.pump();
        expect(find.text('muted:true'), findsOneWidget);

        // Swap to voiceB via didUpdateWidget.
        await tester.pumpWidget(
          MaterialApp(
            home: AgentVoiceBuilder(
              controller: voiceB,
              builder: (context, snapshot, _) {
                builds.add(snapshot);
                return Text('muted:${snapshot.isMuted}');
              },
            ),
          ),
        );
        expect(find.text('muted:false'), findsOneWidget);

        final countBeforeOldChange = builds.length;
        await tester.runAsync(() => voiceA.setMuted(false));
        await tester.pump();
        expect(builds.length, countBeforeOldChange);

        await tester.runAsync(() => voiceB.setMuted(true));
        await tester.pump();
        expect(find.text('muted:true'), findsOneWidget);

        // Unmount and mutate voiceB to confirm listener was removed cleanly.
        final countAfterUnmount = builds.length;
        await tester.pumpWidget(const SizedBox.shrink());
        await tester.runAsync(() async {
          await voiceB.setMuted(false);
          voiceA.dispose();
          voiceB.dispose();
          agents.close();
          await router.close();
        });
        expect(builds.length, countAfterUnmount);
      },
    );

    testWidgets(
      'AISessionSnapshot and AgentSessionBuilder rebuild on updates, swap controllers, and clean up',
      (tester) async {
        late UiTestRouter router;
        late StreamAgents agents;
        late AISessionController controllerA;
        late AISessionController controllerB;

        await tester.runAsync(() async {
          router = await UiTestRouter.start();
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
