import 'dart:io';

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents/stream_agents.dart';
import 'package:stream_agents_voice/src/rtc/rtc.dart';
import 'package:stream_agents_voice/src/state/state.dart';
import 'package:stream_agents_voice/src/ui/ui.dart';

import '../support/fake_router.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  HttpOverrides.global = null;

  group('AIVoiceView', () {
    testWidgets(
      'renders orb and wave styles, handles default controls, and falls back to camera placeholder',
      (tester) async {
        final voice = AIVoiceController.preview();
        var closed = false;

        // Orb style renders AIVoiceGlowView.
        await tester.pumpWidget(
          MaterialApp(
            home: Scaffold(
              body: AIVoiceView(
                voice: voice,
                style: AIVoiceStyle.orb,
                onClose: () => closed = true,
              ),
            ),
          ),
        );
        await tester.pump();

        expect(find.byType(AIVoiceGlowView), findsOneWidget);
        expect(find.byType(AIVoiceWaveView), findsNothing);
        expect(find.byTooltip('Mute'), findsOneWidget);
        expect(find.byTooltip('Turn camera on'), findsOneWidget);
        expect(find.byTooltip('End call'), findsOneWidget);

        // Tap mute -> toggles voice.isMuted and tooltip becomes Unmute.
        await tester.tap(find.byTooltip('Mute'));
        await tester.pump();
        expect(voice.isMuted.value, isTrue);
        expect(find.byTooltip('Unmute'), findsOneWidget);

        // Tap end call -> invokes onClose.
        await tester.tap(find.byTooltip('End call'));
        await tester.pump();
        expect(closed, isTrue);

        // Switch to wave style -> renders AIVoiceWaveView.
        await tester.pumpWidget(
          MaterialApp(
            home: Scaffold(
              body: AIVoiceView(voice: voice, style: AIVoiceStyle.wave),
            ),
          ),
        );
        await tester.pump();

        expect(find.byType(AIVoiceWaveView), findsOneWidget);
        expect(find.byType(AIVoiceGlowView), findsNothing);

        // AICameraPreview renders placeholder (or SizedBox.shrink) when camera is off/unjoined.
        await tester.pumpWidget(
          MaterialApp(
            home: Scaffold(
              body: AICameraPreview(
                voice: voice,
                placeholder: const Text('Camera Off Placeholder'),
              ),
            ),
          ),
        );
        expect(find.text('Camera Off Placeholder'), findsOneWidget);

        await tester.pumpWidget(
          MaterialApp(
            home: Scaffold(body: AICameraPreview(voice: voice)),
          ),
        );
        expect(find.text('Camera Off Placeholder'), findsNothing);
        expect(find.byType(ClipRRect), findsNothing);

        await tester.pumpWidget(const SizedBox.shrink());
        voice.dispose();
      },
    );

    testWidgets(
      'supports slot overrides for visualizer, caption, controls, camera, ui, and error',
      (tester) async {
        late VoiceTestRouter router;
        late StreamAgents agents;
        late AIVoiceController voice;

        await tester.runAsync(() async {
          router = await VoiceTestRouter.start()
            ..failCreate = true;
          agents = StreamAgents(url: router.url, customerId: 'acme')
            ..setUser(const StreamUser(id: 'ada'), token: () async => 'token');
          voice = AIVoiceController.standalone(agents: agents);
          await voice.start();
        });

        var retryCount = 0;

        await tester.pumpWidget(
          MaterialApp(
            home: Scaffold(
              body: AIVoiceView(
                voice: voice,
                visualizerBuilder: (_, snapshot) => Text('Viz:${snapshot.agentState.name}'),
                captionBuilder: (_, caption) => Text('Cap:${caption?.text ?? 'empty'}'),
                controlsBuilder: (_, snapshot) => Text('Controls:muted=${snapshot.isMuted}'),
                cameraPreviewBuilder: (_, snapshot) =>
                    Text('Cam:enabled=${snapshot.isCameraEnabled}'),
                errorBuilder: (_, error, retry) => TextButton(
                  onPressed: () {
                    retryCount++;
                    retry();
                  },
                  child: Text('Err:${error.message}'),
                ),
              ),
            ),
          ),
        );
        await tester.pump();

        expect(find.text('Viz:idle'), findsOneWidget);
        expect(find.text('Cap:empty'), findsOneWidget);
        expect(find.text('Controls:muted=false'), findsOneWidget);
        expect(find.text('Cam:enabled=false'), findsOneWidget);
        expect(find.textContaining('Err:'), findsOneWidget);
        expect(find.byType(AIVoiceGlowView), findsNothing);

        await tester.tap(find.textContaining('Err:'));
        await tester.pump();
        expect(retryCount, 1);
        await pumpUntil(tester, () => !voice.isStarting.value);

        await tester.pumpWidget(const SizedBox.shrink());
        await tester.runAsync(() async {
          await voice.leave();
          voice.dispose();
          agents.close();
          await router.close();
        });
      },
    );

    testWidgets('supports uiBuilder slot for live generative UI turns during voice', (
      tester,
    ) async {
      final voice = AIVoiceController.preview(
        isJoined: true,
        liveUITurn: Turn(
          id: 'voice-ui-turn',
          speaker: Speaker.agent,
          text: 'Here is your flight.',
          at: DateTime(2026),
          ui: const TurnUI(format: 'openui', content: 'root = Card("Flight")', isStreaming: false),
          isDone: true,
        ),
      );
      addTearDown(voice.dispose);

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: AIVoiceView(
              voice: voice,
              uiBuilder: (_, turn, ui) => Text('UI:${turn.id}:${ui.format}:${ui.content}'),
            ),
          ),
        ),
      );
      await tester.pump();

      expect(find.text('UI:voice-ui-turn:openui:root = Card("Flight")'), findsOneWidget);
      await tester.pumpWidget(const SizedBox.shrink());
    });

    testWidgets('supports preview autoStart, onRequestPermission, topBarBuilder, and standalone '
        'AIVoiceIndicator & AIVoiceControls', (tester) async {
      final voice = AIVoiceController.preview();
      var allowPermission = false;
      var permissionChecks = 0;

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: AIVoiceView(
              voice: voice,
              autoStart: true,
              backgroundColor: Colors.transparent,
              captionStyle: AICaptionStyle.fading,
              topBarBuilder: (_, snapshot) => Text('VoiceTop:${snapshot.isJoined}'),
              onRequestPermission: () async {
                permissionChecks++;
                return allowPermission;
              },
            ),
          ),
        ),
      );
      await tester.pump();
      await tester.pump();

      expect(permissionChecks, 1);
      expect(voice.isJoined.value, isFalse);
      expect(find.text('VoiceTop:false'), findsOneWidget);
      expect(find.text('Try again'), findsOneWidget);

      // Grant permission and retry -> voice joins cleanly.
      allowPermission = true;
      await tester.tap(find.text('Try again'));
      await tester.pump();
      await tester.pump();

      expect(permissionChecks, 2);
      expect(voice.isJoined.value, isTrue);
      expect(find.text('VoiceTop:true'), findsOneWidget);
      expect(find.text('Try again'), findsNothing);

      // autoStart without onRequestPermission joins immediately on mount.
      final autoVoice = AIVoiceController.preview();
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(body: AIVoiceView(voice: autoVoice, autoStart: true)),
        ),
      );
      await tester.pump();
      expect(autoVoice.isJoined.value, isTrue);

      // Standalone AIVoiceIndicator and AIVoiceControls (with showStartWhenIdle).
      final idleVoice = AIVoiceController.preview();
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: Column(
              mainAxisAlignment: MainAxisAlignment.center,
              children: [
                const AIVoiceIndicator(
                  state: AIVoiceAgentState.speaking,
                  audioLevel: 0.7,
                  statusLabel: 'Speaking',
                  size: 160,
                ),
                AIVoiceControls(voice: idleVoice, showStartWhenIdle: true),
              ],
            ),
          ),
        ),
      );
      await tester.pump();

      expect(find.byType(AIVoiceGlowView), findsOneWidget);
      expect(find.text('Speaking'), findsOneWidget);
      expect(find.text('Talk'), findsOneWidget);

      await tester.tap(find.text('Talk'));
      await tester.pump();
      expect(idleVoice.isJoined.value, isTrue);
      expect(find.text('Talk'), findsNothing);
      expect(find.byTooltip('Mute'), findsOneWidget);
      expect(find.byTooltip('End call'), findsOneWidget);

      await tester.pumpWidget(const SizedBox.shrink());
      voice.dispose();
      autoVoice.dispose();
      idleVoice.dispose();
    });

    testWidgets(
      'AIVoiceApprovalBanner observes AIVoiceController approvals and submits approve/decline',
      (tester) async {
        late VoiceTestRouter router;
        late StreamAgents agents;
        late AgentSession session;
        late AIVoiceController voice;

        await tester.runAsync(() async {
          router = await VoiceTestRouter.start();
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
          voice = AIVoiceController.attached(openSession: () async => session);
          await voice.start();
        });

        await tester.pumpWidget(
          MaterialApp(
            home: Scaffold(body: AIVoiceApprovalBanner(voice: voice)),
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

    testWidgets(
      'AIVoiceView isolates presence/caption updates so controls do not rebuild needlessly',
      (tester) async {
        final voice = AIVoiceController.preview(isJoined: true);
        addTearDown(voice.dispose);
        var captionBuilds = 0;

        await tester.pumpWidget(
          MaterialApp(
            home: Scaffold(
              body: AIVoiceView(
                voice: voice,
                captionBuilder: (_, caption) {
                  captionBuilds++;
                  return Text('Cap:${caption?.text ?? ''}');
                },
              ),
            ),
          ),
        );
        await tester.pump();
        expect(captionBuilds, 1);

        // Muting updates controls without rebuilding the caption slot.
        await voice.toggleMute();
        await tester.pump();
        expect(captionBuilds, 1);
        expect(find.byTooltip('Unmute'), findsOneWidget);

        await tester.pumpWidget(const SizedBox.shrink());
      },
    );
  });
}
