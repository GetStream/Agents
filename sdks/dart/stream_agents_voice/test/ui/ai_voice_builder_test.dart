// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents/stream_agents.dart';
import 'package:stream_agents_voice/src/rtc/rtc.dart';
import 'package:stream_agents_voice/src/state/state.dart';
import 'package:stream_agents_voice/src/ui/ui.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  group('AIVoiceBuilder', () {
    testWidgets(
      'AIVoiceSnapshot clamps audioLevel and AIVoiceBuilder rebuilds, swaps, and cleans up',
      (tester) async {
        AIVoiceSnapshot snapshotWithLevel(double level) => AIVoiceSnapshot(
          presence: VoicePresence(
            agentState: AIVoiceAgentState.speaking,
            statusLabel: 'Speaking',
            speaker: VoiceSpeaker(isUser: false, level: level),
          ),
          caption: null,
          isStarting: false,
          isJoined: true,
          isMuted: false,
          isCameraEnabled: false,
          cameraFacing: CameraFacing.back,
          call: null,
          localParticipant: null,
          liveUITurn: null,
          pendingApproval: null,
          approvalState: const AIToolApprovalIdle(),
          failure: null,
        );

        expect(snapshotWithLevel(1.5).audioLevel, 1.0);
        expect(snapshotWithLevel(double.nan).audioLevel, 0.0);

        final voiceA = AIVoiceController.preview();
        final voiceB = AIVoiceController.preview();
        addTearDown(() {
          voiceA.dispose();
          voiceB.dispose();
        });

        final builds = <AIVoiceSnapshot>[];

        await tester.pumpWidget(
          MaterialApp(
            home: AIVoiceBuilder(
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
            home: AIVoiceBuilder(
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
