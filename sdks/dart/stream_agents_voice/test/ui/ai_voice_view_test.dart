import 'dart:io';

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_ui/stream_agents_ui.dart';
import 'package:stream_agents_voice/src/rtc/rtc.dart';
import 'package:stream_agents_voice/src/state/state.dart';
import 'package:stream_agents_voice/src/ui/ui.dart';

import '../support/fake_router.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  HttpOverrides.global = null;

  group('AIVoiceView', () {
    testWidgets(
      'renders orb/wave styles, default controls, camera placeholder, live uiBuilder, and '
      'isolates caption rebuilds',
      (tester) async {
        final voice = AIVoiceController.preview(
          liveUITurn: Turn(
            id: 'voice-ui-turn',
            speaker: Speaker.agent,
            text: 'Here is your flight.',
            at: DateTime(2026),
            ui: const TurnUI(
              format: 'openui',
              content: 'root = Card("Flight")',
              isStreaming: false,
            ),
            isDone: true,
          ),
        );
        addTearDown(voice.dispose);
        var closed = false;

        // Orb style renders AIVoiceGlowView + uiBuilder slot.
        await tester.pumpWidget(
          MaterialApp(
            home: Scaffold(
              body: AIVoiceView(
                voice: voice,
                onClose: () => closed = true,
                uiBuilder: (_, turn, ui) => Text('UI:${turn.id}:${ui.format}:${ui.content}'),
              ),
            ),
          ),
        );
        await tester.pump();

        expect(find.byType(AIVoiceGlowView), findsOneWidget);
        expect(find.byType(AIVoiceWaveView), findsNothing);
        expect(find.text('UI:voice-ui-turn:openui:root = Card("Flight")'), findsOneWidget);
        expect(find.byTooltip('Mute'), findsOneWidget);
        expect(find.byTooltip('Turn camera on'), findsOneWidget);
        expect(find.byTooltip('End call'), findsOneWidget);

        await tester.tap(find.byTooltip('Mute'));
        await tester.pump();
        expect(voice.isMuted.value, isTrue);
        expect(find.byTooltip('Unmute'), findsOneWidget);

        await tester.tap(find.byTooltip('End call'));
        await tester.pump();
        expect(closed, isTrue);

        // Wave style renders AIVoiceWaveView; muting isolates caption slot from rebuilding.
        var captionBuilds = 0;
        final joinedVoice = AIVoiceController.preview(isJoined: true);
        addTearDown(joinedVoice.dispose);
        await tester.pumpWidget(
          MaterialApp(
            home: Scaffold(
              body: AIVoiceView(
                voice: joinedVoice,
                style: AIVoiceStyle.wave,
                captionBuilder: (_, caption) {
                  captionBuilds++;
                  return Text('Cap:${caption?.text ?? ''}');
                },
              ),
            ),
          ),
        );
        await tester.pump();
        expect(find.byType(AIVoiceWaveView), findsOneWidget);
        expect(find.byType(AIVoiceGlowView), findsNothing);
        expect(captionBuilds, 1);

        await joinedVoice.toggleMute();
        await tester.pump();
        expect(captionBuilds, 1);
        expect(find.byTooltip('Unmute'), findsOneWidget);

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
      },
    );

    testWidgets(
      'supports slot overrides for visualizer, caption, controls, camera, and error retry',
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

    testWidgets('supports preview autoStart, onRequestPermission, topBarBuilder, and standalone '
        'AIVoiceIndicator & AIVoiceControls', (tester) async {
      final voice = AIVoiceController.preview();
      final autoVoice = AIVoiceController.preview();
      final idleVoice = AIVoiceController.preview();
      addTearDown(() {
        voice.dispose();
        autoVoice.dispose();
        idleVoice.dispose();
      });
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

      allowPermission = true;
      await tester.tap(find.text('Try again'));
      await tester.pump();
      await tester.pump();

      expect(permissionChecks, 2);
      expect(voice.isJoined.value, isTrue);
      expect(find.text('VoiceTop:true'), findsOneWidget);
      expect(find.text('Try again'), findsNothing);

      // autoStart without onRequestPermission joins immediately on mount.
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(body: AIVoiceView(voice: autoVoice, autoStart: true)),
        ),
      );
      await tester.pump();
      expect(autoVoice.isJoined.value, isTrue);

      // Standalone AIVoiceIndicator and AIVoiceControls (with showStartWhenIdle).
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

    testWidgets('AICaptionView handles speaker/visibility/controller/fading/fitTail rendering', (
      tester,
    ) async {
      // Runtime (non-const) constructor + null and whitespace captions render SizedBox.shrink.
      VoiceCaption? dynamicCaption;
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(body: AICaptionView(caption: dynamicCaption)),
        ),
      );
      expect(find.byType(AnimatedOpacity), findsNothing);
      expect(find.byType(Text), findsNothing);

      await tester.pumpWidget(
        const MaterialApp(
          home: Scaffold(
            body: AICaptionView(caption: VoiceCaption(text: '   ', isUser: false)),
          ),
        ),
      );
      expect(find.byType(AnimatedOpacity), findsNothing);

      // Agent caption shows speaker label and full opacity.
      await tester.pumpWidget(
        const MaterialApp(
          home: Scaffold(
            body: AICaptionView(
              caption: VoiceCaption(text: 'Order A-1042 arrives today.', isUser: false),
            ),
          ),
        ),
      );
      expect(find.text('Agent'), findsOneWidget);
      expect(find.text('Order A-1042 arrives today.'), findsOneWidget);
      expect(tester.widget<AnimatedOpacity>(find.byType(AnimatedOpacity)).opacity, 1.0);

      // User caption renders italic text, custom speaker label, and fades out when hidden.
      await tester.pumpWidget(
        const MaterialApp(
          home: Scaffold(
            body: AICaptionView(
              caption: VoiceCaption(text: 'Thanks a lot!', isUser: true, isVisible: false),
              userLabel: 'Ada',
            ),
          ),
        ),
      );
      expect(find.text('Ada'), findsOneWidget);
      expect(tester.widget<Text>(find.text('Thanks a lot!')).style?.fontStyle, FontStyle.italic);
      expect(tester.widget<AnimatedOpacity>(find.byType(AnimatedOpacity)).opacity, 0.0);

      // showSpeaker: false hides the speaker label.
      await tester.pumpWidget(
        const MaterialApp(
          home: Scaffold(
            body: AICaptionView(
              caption: VoiceCaption(text: 'Hello there', isUser: false),
              showSpeaker: false,
            ),
          ),
        ),
      );
      expect(find.text('Agent'), findsNothing);
      expect(find.text('Hello there'), findsOneWidget);

      // AICaptionView.controller binds to AIVoiceController.caption and clears on leave.
      final voice = AIVoiceController.preview(
        isJoined: true,
        caption: const VoiceCaption(text: 'Live caption text', isUser: false),
      );
      addTearDown(voice.dispose);
      await tester.pumpWidget(MaterialApp(home: Scaffold(body: AICaptionView.controller(voice))));
      expect(find.text('Live caption text'), findsOneWidget);

      await voice.leave();
      await tester.pump();
      expect(find.byType(Text), findsNothing);

      // Tail-fitting in pill layout, direct fitTail helper, and fading ShaderMask style.
      const longCaption =
          'alpha bravo charlie delta echo foxtrot golf hotel india juliet kilo lima mike november';
      await tester.pumpWidget(
        const MaterialApp(
          home: Scaffold(
            body: Center(
              child: SizedBox(
                width: 200,
                child: AICaptionView(
                  caption: VoiceCaption(text: longCaption, isUser: false),
                  showSpeaker: false,
                  padding: EdgeInsets.zero,
                  textStyle: TextStyle(fontSize: 16, color: Colors.white),
                ),
              ),
            ),
          ),
        ),
      );
      final rendered = tester.widget<Text>(find.byType(Text)).data!;
      expect(rendered, startsWith('…'));
      expect(rendered, endsWith('november'));
      expect(rendered.length, lessThan(longCaption.length));

      const style = TextStyle(fontSize: 16);
      expect(AICaptionView.fitTail('short text', style: style, maxWidth: 400), 'short text');
      const longText =
          'one two three four five six seven eight nine ten eleven twelve thirteen fourteen';
      final fitted = AICaptionView.fitTail(longText, style: style, maxWidth: 160);
      expect(fitted, startsWith('…'));
      expect(fitted, endsWith('fourteen'));
      expect(fitted.length, lessThan(longText.length));

      await tester.pumpWidget(
        const MaterialApp(
          home: Scaffold(
            body: Center(
              child: SizedBox(
                width: 240,
                child: AICaptionView(
                  caption: VoiceCaption(text: longCaption, isUser: false),
                  style: AICaptionStyle.fading,
                  showSpeaker: false,
                ),
              ),
            ),
          ),
        ),
      );
      final fadingWidget = tester.widget<AICaptionView>(find.byType(AICaptionView));
      expect(fadingWidget.maxLines, 4);
      expect(find.byType(ShaderMask), findsOneWidget);
      expect(find.byWidgetPredicate((w) => w is Container && w.decoration != null), findsNothing);
      final fadingText = tester.widget<Text>(find.byType(Text));
      expect(fadingText.textAlign, TextAlign.center);
      expect(fadingText.maxLines, 4);

      await tester.pumpWidget(const SizedBox.shrink());
    });

    testWidgets(
      'AIVoiceBuilder swaps controllers cleanly and AIVoiceTheme resolves, lerps, and derives '
      'brand palettes',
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
              builder: (_, snapshot, _) {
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

        await tester.pumpWidget(
          MaterialApp(
            home: AIVoiceBuilder(
              controller: voiceB,
              builder: (_, snapshot, _) {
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

        final countAfterUnmount = builds.length;
        await tester.pumpWidget(const SizedBox.shrink());
        await voiceB.setMuted(false);
        expect(builds.length, countAfterUnmount);

        // AIVoiceTheme defaults, overrides, lerp, and StreamAgentsThemeData brand derivation.
        late AIVoiceTheme resolved;
        AIVoiceTheme? maybe;
        await tester.pumpWidget(
          MaterialApp(
            home: Builder(
              builder: (context) {
                maybe = AIVoiceTheme.maybeOf(context);
                resolved = AIVoiceTheme.of(context);
                return const SizedBox.shrink();
              },
            ),
          ),
        );
        expect(maybe, isNull);
        expect(resolved.agentColors, AIVoiceTheme.defaultAgentColors);
        expect(resolved.userColors, AIVoiceTheme.defaultUserColors);
        expect(resolved.controlSpacing, 24);

        const override = AIVoiceTheme(agentColors: [Color(0xFF112233)], controlSpacing: 12);
        await tester.pumpWidget(
          MaterialApp(
            theme: ThemeData(extensions: const [override]),
            home: Builder(
              builder: (context) {
                maybe = AIVoiceTheme.maybeOf(context);
                resolved = AIVoiceTheme.of(context);
                return const SizedBox.shrink();
              },
            ),
          ),
        );
        await tester.pumpAndSettle();
        expect(maybe, override);
        expect(resolved.agentColors, const [Color(0xFF112233)]);
        expect(resolved.controlSpacing, 12);
        expect(resolved.userColors, AIVoiceTheme.defaultUserColors);
        expect(resolved.captionBackgroundColor, isNotNull);

        const a = AIVoiceTheme(
          agentColors: [Color(0xFF000000)],
          contentPadding: EdgeInsets.all(8),
          controlSpacing: 10,
        );
        const b = AIVoiceTheme(
          agentColors: [Color(0xFFFFFFFF)],
          contentPadding: EdgeInsets.all(24),
          controlSpacing: 30,
        );
        final mid = a.lerp(b, 0.5);
        expect(mid.controlSpacing, 20);
        expect(mid.contentPadding, const EdgeInsets.all(16));
        expect(
          mid.agentColors?.single,
          Color.lerp(const Color(0xFF000000), const Color(0xFFFFFFFF), 0.5),
        );
        expect(a.lerp(null, 0.5), same(a));
        expect(
          a.lerp(const AIVoiceTheme(agentColors: [Colors.red, Colors.blue]), 0.4).agentColors,
          a.agentColors,
        );

        final brand = StreamAgentsThemeData.brand(
          primary: const Color(0xFF6C5CE7),
          secondary: const Color(0xFF00CEC9),
          brightness: Brightness.dark,
        );
        late AIVoiceTheme derived;
        await tester.pumpWidget(
          MaterialApp(
            theme: brand.toThemeData(),
            home: Builder(
              builder: (context) {
                derived = AIVoiceTheme.of(context);
                return const SizedBox.shrink();
              },
            ),
          ),
        );
        await tester.pumpAndSettle();
        expect(derived.agentColors, const [Color(0xFF6C5CE7), Color(0xFF00CEC9)]);
        expect(derived.activeControlBackgroundColor, const Color(0xFF6C5CE7));

        final explicit = brand.toVoiceThemeData(userColors: const [Color(0xFFFF7675)]);
        expect(explicit.extension<AIVoiceTheme>()?.agentColors, const [
          Color(0xFF6C5CE7),
          Color(0xFF00CEC9),
        ]);
        expect(explicit.extension<AIVoiceTheme>()?.userColors, const [Color(0xFFFF7675)]);
      },
    );
  });
}
