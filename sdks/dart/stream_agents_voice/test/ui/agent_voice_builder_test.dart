// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_voice/src/rtc/rtc.dart';
import 'package:stream_agents_voice/src/state/state.dart';
import 'package:stream_agents_voice/src/ui/ui.dart';
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  group('AgentVoiceBuilder', () {
    testWidgets(
      'AIVoiceSnapshot clamps audioLevel/equality and AgentVoiceBuilder rebuilds, swaps, and cleans up',
      (tester) async {
        const presence = VoicePresence(
          agentState: AIVoiceAgentState.speaking,
          statusLabel: 'Speaking',
          speaker: VoiceSpeaker(isUser: false, level: 1.5),
          activeSkills: ['web_search'],
        );
        const first = AIVoiceSnapshot(
          presence: presence,
          caption: VoiceCaption(text: 'Hello', isUser: false),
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
          caption: VoiceCaption(text: 'Hello', isUser: false),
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
        expect(first.audioLevel, 1.0);

        const nanSnapshot = AIVoiceSnapshot(
          presence: VoicePresence(
            agentState: AIVoiceAgentState.listening,
            statusLabel: 'Listening',
            speaker: VoiceSpeaker(isUser: true, level: double.nan),
          ),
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

        final voiceA = AIVoiceController.preview();
        final voiceB = AIVoiceController.preview();
        addTearDown(() {
          voiceA.dispose();
          voiceB.dispose();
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

        await voiceA.setMuted(true);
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
        await voiceA.setMuted(false);
        await tester.pump();
        expect(builds.length, countBeforeOldChange);

        await voiceB.setMuted(true);
        await tester.pump();
        expect(find.text('muted:true'), findsOneWidget);

        // Unmount and mutate voiceB to confirm listener was removed cleanly.
        final countAfterUnmount = builds.length;
        await tester.pumpWidget(const SizedBox.shrink());
        await voiceB.setMuted(false);
        expect(builds.length, countAfterUnmount);
      },
    );
  });
}
