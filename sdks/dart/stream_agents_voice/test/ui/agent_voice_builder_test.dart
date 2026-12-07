import 'dart:io';

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_core/stream_agents_core.dart';
import 'package:stream_agents_voice/src/rtc/rtc.dart';
import 'package:stream_agents_voice/src/state/state.dart';
import 'package:stream_agents_voice/src/ui/ui.dart';
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';

import '../support/fake_router.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  HttpOverrides.global = null;

  group('AgentVoiceBuilder', () {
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

        late VoiceTestRouter router;
        late StreamAgents agents;
        late AIVoiceController voiceA;
        late AIVoiceController voiceB;

        await tester.runAsync(() async {
          router = await VoiceTestRouter.start();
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
  });
}
