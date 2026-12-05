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

  group('AgentVoiceView', () {
    testWidgets(
      'renders orb and wave styles, handles default controls, and falls back to camera placeholder',
      (tester) async {
        final agents = StreamAgents(url: Uri.parse('http://127.0.0.1:1'), customerId: 'acme');
        final voice = AIVoiceController.standalone(agents: agents);
        var closed = false;

        // Orb style renders AIVoiceGlowView.
        await tester.pumpWidget(
          MaterialApp(
            home: Scaffold(
              body: AgentVoiceView(
                voice: voice,
                style: AgentVoiceStyle.orb,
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
              body: AgentVoiceView(voice: voice, style: AgentVoiceStyle.wave),
            ),
          ),
        );
        await tester.pump();

        expect(find.byType(AIVoiceWaveView), findsOneWidget);
        expect(find.byType(AIVoiceGlowView), findsNothing);

        // AgentCameraPreview renders placeholder (or SizedBox.shrink) when camera is off/unjoined.
        await tester.pumpWidget(
          MaterialApp(
            home: Scaffold(
              body: AgentCameraPreview(
                voice: voice,
                placeholder: const Text('Camera Off Placeholder'),
              ),
            ),
          ),
        );
        expect(find.text('Camera Off Placeholder'), findsOneWidget);

        await tester.pumpWidget(
          MaterialApp(
            home: Scaffold(body: AgentCameraPreview(voice: voice)),
          ),
        );
        expect(find.text('Camera Off Placeholder'), findsNothing);
        expect(find.byType(ClipRRect), findsNothing);

        await tester.pumpWidget(const SizedBox.shrink());
        voice.dispose();
        agents.close();
      },
    );

    testWidgets('supports slot overrides for visualizer, caption, controls, camera, and error', (
      tester,
    ) async {
      late UiTestRouter router;
      late StreamAgents agents;
      late AIVoiceController voice;

      await tester.runAsync(() async {
        router = await UiTestRouter.start()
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
            body: AgentVoiceView(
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
    });

    testWidgets('supports preview autoStart, onRequestPermission, topBarBuilder, and standalone '
        'AgentVoiceIndicator & AgentVoiceControls', (tester) async {
      final voice = AIVoiceController.preview();
      var allowPermission = false;
      var permissionChecks = 0;

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: AgentVoiceView(
              voice: voice,
              autoStart: true,
              backgroundColor: Colors.transparent,
              captionStyle: AgentCaptionStyle.fading,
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
          home: Scaffold(body: AgentVoiceView(voice: autoVoice, autoStart: true)),
        ),
      );
      await tester.pump();
      expect(autoVoice.isJoined.value, isTrue);

      // Standalone AgentVoiceIndicator and AgentVoiceControls (with showStartWhenIdle).
      final idleVoice = AIVoiceController.preview();
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: Column(
              mainAxisAlignment: MainAxisAlignment.center,
              children: [
                const AgentVoiceIndicator(
                  state: AIVoiceAgentState.speaking,
                  audioLevel: 0.7,
                  statusLabel: 'Speaking',
                  size: 160,
                ),
                AgentVoiceControls(voice: idleVoice, showStartWhenIdle: true),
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
  });
}
