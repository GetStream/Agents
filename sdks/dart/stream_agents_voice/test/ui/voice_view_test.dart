import 'dart:io';

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_ui/stream_agents_ui.dart';
import 'package:stream_agents_voice/src/rtc/rtc.dart';
import 'package:stream_agents_voice/src/state/state.dart';
import 'package:stream_agents_voice/src/ui/ui.dart';

import '../support/fake_router.dart';

class _CardRenderer extends AIUIRenderer {
  @override
  AIUIFormat get format => AIUIFormat.a2ui;

  @override
  AIUIEngine createEngine(AIUIHosting host) => _CardEngine(host);
}

class _CardEngine extends AIUIEngine {
  _CardEngine(this.host);

  final AIUIHosting host;

  @override
  Widget? view(AIUIDocument document, String messageId) => TextButton(
    onPressed: () => host.send(
      AIUIAction(
        messageId: messageId,
        format: document.format,
        name: 'book',
        label: 'Book ${document.content}',
      ),
    ),
    child: Text('Card: ${document.content}'),
  );
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  HttpOverrides.global = null;

  group('VoiceView', () {
    testWidgets("draws the live reply's UI through its host, and a tap reaches the host's send", (
      tester,
    ) async {
      Turn turn(String format) => Turn(
        id: 'voice-ui-turn',
        speaker: Speaker.agent,
        text: 'Here is your trip.',
        at: DateTime(2026),
        ui: TurnUI(format: format, content: 'Ohrid', isStreaming: false),
        isDone: true,
      );
      final sent = <AIUIAction>[];
      final host = AIUIHost(renderers: [_CardRenderer()], send: (action) async => sent.add(action));
      addTearDown(host.dispose);
      final voice = VoiceController.preview(liveUITurn: turn('a2ui'));
      addTearDown(voice.dispose);

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: VoiceView(voice: voice, ui: host),
          ),
        ),
      );
      await tester.pump();

      expect(find.text('Card: Ohrid'), findsOneWidget);
      await tester.tap(find.text('Card: Ohrid'));
      await tester.pump();
      expect(sent, hasLength(1));
      expect(sent.single.messageId, 'voice-ui-turn');
      expect(sent.single.name, 'book');
      expect(sent.single.label, 'Book Ohrid');

      // A format no renderer of the host reads shows no card.
      final openUIVoice = VoiceController.preview(liveUITurn: turn('openui'));
      addTearDown(openUIVoice.dispose);
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: VoiceView(voice: openUIVoice, ui: host),
          ),
        ),
      );
      await tester.pump();
      expect(find.textContaining('Card:'), findsNothing);
    });

    testWidgets(
      'renders orb/wave styles, default controls, camera placeholder, live uiBuilder, and '
      'isolates caption rebuilds',
      (tester) async {
        final voice = VoiceController.preview(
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

        // Orb style renders VoiceGlow + uiBuilder slot.
        await tester.pumpWidget(
          MaterialApp(
            home: Scaffold(
              body: VoiceView(
                voice: voice,
                onClose: () => closed = true,
                uiBuilder: (_, turn, ui) => Text('UI:${turn.id}:${ui.format}:${ui.content}'),
              ),
            ),
          ),
        );
        await tester.pump();

        expect(find.byType(VoiceGlow), findsOneWidget);
        expect(find.byType(VoiceWave), findsNothing);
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

        // Wave style renders VoiceWave; muting isolates caption slot from rebuilding.
        var captionBuilds = 0;
        final joinedVoice = VoiceController.preview(isJoined: true);
        addTearDown(joinedVoice.dispose);
        await tester.pumpWidget(
          MaterialApp(
            home: Scaffold(
              body: VoiceView(
                voice: joinedVoice,
                visual: VoiceVisual.wave,
                captionBuilder: (_, caption) {
                  captionBuilds++;
                  return Text('Cap:${caption?.text ?? ''}');
                },
              ),
            ),
          ),
        );
        await tester.pump();
        expect(find.byType(VoiceWave), findsOneWidget);
        expect(find.byType(VoiceGlow), findsNothing);
        expect(captionBuilds, 1);

        await joinedVoice.toggleMute();
        await tester.pump();
        expect(captionBuilds, 1);
        expect(find.byTooltip('Unmute'), findsOneWidget);

        // VoiceCameraPreview renders placeholder (or SizedBox.shrink) when camera is off/unjoined.
        await tester.pumpWidget(
          MaterialApp(
            home: Scaffold(
              body: VoiceCameraPreview(
                voice: voice,
                placeholder: const Text('Camera Off Placeholder'),
              ),
            ),
          ),
        );
        expect(find.text('Camera Off Placeholder'), findsOneWidget);

        await tester.pumpWidget(
          MaterialApp(
            home: Scaffold(body: VoiceCameraPreview(voice: voice)),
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
        late VoiceController voice;

        await tester.runAsync(() async {
          router = await VoiceTestRouter.start()
            ..failCreate = true;
          agents = StreamAgents(url: router.url, customerId: 'acme')
            ..setUser(const StreamUser(id: 'ada'), token: () async => 'token');
          voice = VoiceController.standalone(agents: agents);
          await voice.start();
        });

        var retryCount = 0;

        await tester.pumpWidget(
          MaterialApp(
            home: Scaffold(
              body: VoiceView(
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
        expect(find.byType(VoiceGlow), findsNothing);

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

    testWidgets('shows the answer\'s tool calls, through toolCallsBuilder when given, even with '
        'the chat\'s tool calls hidden', (tester) async {
      final voice = VoiceController.preview(
        isJoined: true,
        toolCalls: [AIToolCallPart(id: 'c1', name: 'get_weather', startedAt: DateTime.now())],
      );
      addTearDown(voice.dispose);

      await tester.pumpWidget(
        MaterialApp(
          home: ShowToolCalls(
            showToolCalls: false,
            child: Scaffold(body: VoiceView(voice: voice)),
          ),
        ),
      );
      await tester.pump();
      expect(find.byType(VoiceToolCalls), findsOneWidget);
      expect(find.text('Get weather'), findsOneWidget);

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: VoiceView(
              voice: voice,
              topBarBuilder: (_, snapshot) => Text('Top:${snapshot.toolCalls.length}'),
              toolCallsBuilder: (_, toolCalls) => Text('Calls:${toolCalls.single.id}'),
            ),
          ),
        ),
      );
      await tester.pump();
      expect(find.text('Calls:c1'), findsOneWidget);
      expect(find.text('Top:1'), findsOneWidget);
      expect(find.text('Get weather'), findsNothing);

      await tester.pumpWidget(const SizedBox.shrink());
    });

    testWidgets('supports preview autoStart, onRequestPermission, topBarBuilder, and standalone '
        'VoiceIndicator & VoiceControls', (tester) async {
      final voice = VoiceController.preview();
      final autoVoice = VoiceController.preview();
      final idleVoice = VoiceController.preview();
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
            body: VoiceView(
              voice: voice,
              autoStart: true,
              backgroundColor: Colors.transparent,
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
          home: Scaffold(body: VoiceView(voice: autoVoice, autoStart: true)),
        ),
      );
      await tester.pump();
      expect(autoVoice.isJoined.value, isTrue);

      // Standalone VoiceIndicator and VoiceControls (with showStartWhenIdle).
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: Column(
              mainAxisAlignment: MainAxisAlignment.center,
              children: [
                const VoiceIndicator(
                  state: VoiceAgentState.speaking,
                  audioLevel: 0.7,
                  statusLabel: 'Speaking',
                  size: 160,
                ),
                VoiceControls(voice: idleVoice, showStartWhenIdle: true),
              ],
            ),
          ),
        ),
      );
      await tester.pump();

      expect(find.byType(VoiceGlow), findsOneWidget);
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
      'VoiceToolApprovalCard observes VoiceController approvals and submits approve/decline',
      (tester) async {
        late VoiceTestRouter router;
        late StreamAgents agents;
        late AgentSession session;
        late VoiceController voice;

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
          voice = VoiceController.attached(openSession: () async => session);
          await voice.start();
        });

        await tester.pumpWidget(
          MaterialApp(
            home: Scaffold(body: VoiceToolApprovalCard(voice: voice)),
          ),
        );
        expect(find.byType(ToolApprovalCard), findsNothing);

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
        expect(find.byType(ToolApprovalCard), findsNothing);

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
        expect(find.byType(ToolApprovalCard), findsNothing);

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

    testWidgets('VoiceCaptions handles speaker/visibility/controller/fitTail rendering', (
      tester,
    ) async {
      // Runtime (non-const) constructor + null and whitespace captions render SizedBox.shrink.
      VoiceCaption? dynamicCaption;
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(body: VoiceCaptions(caption: dynamicCaption)),
        ),
      );
      expect(find.byType(AnimatedOpacity), findsNothing);
      expect(find.byType(Text), findsNothing);

      await tester.pumpWidget(
        const MaterialApp(
          home: Scaffold(
            body: VoiceCaptions(caption: VoiceCaption(text: '   ', isUser: false)),
          ),
        ),
      );
      expect(find.byType(AnimatedOpacity), findsNothing);

      // Agent caption shows speaker label and full opacity.
      await tester.pumpWidget(
        const MaterialApp(
          home: Scaffold(
            body: VoiceCaptions(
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
            body: VoiceCaptions(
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
            body: VoiceCaptions(
              caption: VoiceCaption(text: 'Hello there', isUser: false),
              showSpeaker: false,
            ),
          ),
        ),
      );
      expect(find.text('Agent'), findsNothing);
      expect(find.text('Hello there'), findsOneWidget);

      // VoiceCaptions.controller binds to VoiceController.caption and clears on leave.
      final voice = VoiceController.preview(
        isJoined: true,
        caption: const VoiceCaption(text: 'Live caption text', isUser: false),
      );
      addTearDown(voice.dispose);
      await tester.pumpWidget(MaterialApp(home: Scaffold(body: VoiceCaptions.controller(voice))));
      expect(find.text('Live caption text'), findsOneWidget);

      await voice.leave();
      await tester.pump();
      expect(find.byType(Text), findsNothing);

      // Tail-fitting in canonical layout and direct fitTail helper.
      const longCaption =
          'alpha bravo charlie delta echo foxtrot golf hotel india juliet kilo lima mike november';
      await tester.pumpWidget(
        const MaterialApp(
          home: Scaffold(
            body: Center(
              child: SizedBox(
                width: 200,
                child: VoiceCaptions(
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
      expect(VoiceCaptions.fitTail('short text', style: style, maxWidth: 400), 'short text');
      const longText =
          'one two three four five six seven eight nine ten eleven twelve thirteen fourteen';
      final fitted = VoiceCaptions.fitTail(longText, style: style, maxWidth: 160);
      expect(fitted, startsWith('…'));
      expect(fitted, endsWith('fourteen'));
      expect(fitted.length, lessThan(longText.length));

      // Custom maxLines and styling overrides work cleanly.
      await tester.pumpWidget(
        const MaterialApp(
          home: Scaffold(
            body: Center(
              child: SizedBox(
                width: 240,
                child: VoiceCaptions(
                  caption: VoiceCaption(text: longCaption, isUser: false),
                  maxLines: 4,
                  showSpeaker: false,
                  backgroundColor: Colors.transparent,
                ),
              ),
            ),
          ),
        ),
      );
      final customCaptions = tester.widget<VoiceCaptions>(find.byType(VoiceCaptions));
      expect(customCaptions.maxLines, 4);
      final customText = tester.widget<Text>(find.byType(Text));
      expect(customText.textAlign, TextAlign.center);
      expect(customText.maxLines, 4);

      await tester.pumpWidget(const SizedBox.shrink());
    });

    testWidgets(
      'VoiceBuilder swaps controllers cleanly and VoiceTheme resolves, lerps, and derives '
      'brand palettes',
      (tester) async {
        VoiceSnapshot snapshotWithLevel(double level) => VoiceSnapshot(
          presence: VoicePresence(
            agentState: VoiceAgentState.speaking,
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

        final voiceA = VoiceController.preview();
        final voiceB = VoiceController.preview();
        addTearDown(() {
          voiceA.dispose();
          voiceB.dispose();
        });

        final builds = <VoiceSnapshot>[];
        await tester.pumpWidget(
          MaterialApp(
            home: VoiceBuilder(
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
            home: VoiceBuilder(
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

        // VoiceTheme defaults, overrides, lerp, and AITheme brand derivation.
        late VoiceTheme resolved;
        VoiceTheme? maybe;
        await tester.pumpWidget(
          MaterialApp(
            home: Builder(
              builder: (context) {
                maybe = VoiceTheme.maybeOf(context);
                resolved = VoiceTheme.of(context);
                return const SizedBox.shrink();
              },
            ),
          ),
        );
        expect(maybe, isNull);
        expect(resolved.agentColors, VoiceTheme.defaultAgentColors);
        expect(resolved.userColors, VoiceTheme.defaultUserColors);
        expect(resolved.controlSpacing, 24);

        // Dark-mode fallback in plain MaterialApp(theme: ThemeData.dark()).
        await tester.pumpWidget(
          MaterialApp(
            theme: ThemeData.dark(),
            home: Builder(
              builder: (context) {
                resolved = VoiceTheme.of(context);
                return const SizedBox.shrink();
              },
            ),
          ),
        );
        await tester.pumpAndSettle();
        expect(resolved.agentColors, VoiceTheme.defaultDarkAgentColors);
        expect(resolved.userColors, VoiceTheme.defaultDarkUserColors);

        const override = VoiceTheme(agentColors: [Color(0xFF112233)], controlSpacing: 12);
        await tester.pumpWidget(
          MaterialApp(
            theme: ThemeData(extensions: const [override]),
            home: Builder(
              builder: (context) {
                maybe = VoiceTheme.maybeOf(context);
                resolved = VoiceTheme.of(context);
                return const SizedBox.shrink();
              },
            ),
          ),
        );
        await tester.pumpAndSettle();
        expect(maybe, override);
        expect(resolved.agentColors, const [Color(0xFF112233)]);
        expect(resolved.controlSpacing, 12);
        expect(resolved.userColors, VoiceTheme.defaultUserColors);
        expect(resolved.captionBackgroundColor, isNotNull);

        const a = VoiceTheme(
          agentColors: [Color(0xFF000000)],
          contentPadding: EdgeInsets.all(8),
          controlSpacing: 10,
        );
        const b = VoiceTheme(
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
          a.lerp(const VoiceTheme(agentColors: [Colors.red, Colors.blue]), 0.4).agentColors,
          a.agentColors,
        );

        final brand = AITheme.brand(primary: const Color(0xFF6C5CE7), brightness: Brightness.dark);
        late VoiceTheme derived;
        await tester.pumpWidget(
          MaterialApp(
            theme: brand.toThemeData(secondary: const Color(0xFF00CEC9)),
            home: Builder(
              builder: (context) {
                derived = VoiceTheme.of(context);
                return const SizedBox.shrink();
              },
            ),
          ),
        );
        await tester.pumpAndSettle();
        expect(derived.agentColors, const [Color(0xFF6C5CE7), Color(0xFF00CEC9)]);
        expect(derived.activeControlBackgroundColor, const Color(0xFF6C5CE7));

        final explicit = brand.toThemeData(
          secondary: const Color(0xFF00CEC9),
          extensions: const [
            VoiceTheme(
              agentColors: [Color(0xFF6C5CE7), Color(0xFF00CEC9)],
              userColors: [Color(0xFFFF7675)],
            ),
          ],
        );
        expect(explicit.extension<VoiceTheme>()?.agentColors, const [
          Color(0xFF6C5CE7),
          Color(0xFF00CEC9),
        ]);
        expect(explicit.extension<VoiceTheme>()?.userColors, const [Color(0xFFFF7675)]);
      },
    );
  });
}
