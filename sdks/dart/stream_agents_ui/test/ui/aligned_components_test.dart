import 'dart:typed_data';

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_ui/src/chat/chat.dart';
import 'package:stream_agents_ui/src/state/state.dart';
import 'package:stream_agents_ui/src/ui/ui.dart';
import 'package:stream_agents_core/stream_agents_core.dart';

class _MarkerExtension extends ThemeExtension<_MarkerExtension> {
  const _MarkerExtension(this.tag);

  final String tag;

  @override
  _MarkerExtension copyWith({String? tag}) => _MarkerExtension(tag ?? this.tag);

  @override
  _MarkerExtension lerp(covariant _MarkerExtension? other, double t) => t < 0.5 ? this : other!;
}

void main() {
  testWidgets(
    'StreamAgentsTheme propagates light, dark, and brand themes while preserving extensions',
    (tester) async {
      // toThemeData preserves unrelated extensions.
      const marker = _MarkerExtension('keep-me');
      final brand = StreamAgentsThemeData.brand(
        primary: const Color(0xFF6C5CE7),
        secondary: const Color(0xFF00CEC9),
        brightness: Brightness.dark,
      );
      final merged = brand.toThemeData(
        base: ThemeData(brightness: Brightness.dark, extensions: const [marker]),
      );
      expect(merged.extension<_MarkerExtension>()?.tag, 'keep-me');
      expect(merged.extension<AITheme>()?.primaryColor, const Color(0xFF6C5CE7));
      expect(merged.colorScheme.primary, const Color(0xFF6C5CE7));
      expect(merged.colorScheme.secondary, const Color(0xFF00CEC9));
      expect(merged.brightness, Brightness.dark);

      // light and dark factories expose Stream Monochrome + Blue Spark defaults cleanly.
      final light = StreamAgentsThemeData.light();
      final dark = StreamAgentsThemeData.dark();
      expect(light.extensions.length, 1);
      expect(light.resolvedAiTheme.primaryColor, const Color(0xFF005FFF));
      expect(light.resolvedAiTheme.userBubbleColor, const Color(0xFFF6F8FA));
      expect(dark.resolvedAiTheme.primaryColor, const Color(0xFF4586FF));
      expect(dark.resolvedAiTheme.backgroundColor, const Color(0xFF000000));
      expect(dark.resolvedAiTheme.userBubbleColor, const Color(0xFF1C1C1C));

      // StreamAgentsTheme widget merges onto ambient Theme without wiping unrelated extensions.
      late AITheme readAiTheme;
      late Color readPrimary;

      await tester.pumpWidget(
        MaterialApp(
          theme: ThemeData(extensions: const [marker]),
          home: StreamAgentsTheme(
            data: brand,
            child: Builder(
              builder: (context) {
                readAiTheme = AITheme.of(context);
                readPrimary = Theme.of(context).colorScheme.primary;
                expect(Theme.of(context).extension<_MarkerExtension>()?.tag, 'keep-me');
                return const SizedBox.shrink();
              },
            ),
          ),
        ),
      );

      expect(readAiTheme, brand.resolvedAiTheme);
      expect(readPrimary, const Color(0xFF6C5CE7));
    },
  );

  testWidgets('AIOfflineBanner and AIErrorView render offline vs generic errors and retry', (
    tester,
  ) async {
    var bannerRetries = 0;
    var viewRetries = 0;

    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: Column(
            children: [
              AIOfflineBanner(onRetry: () => bannerRetries++),
              Expanded(
                child: AIErrorView(
                  error: const TransportException('SocketException: failed host lookup'),
                  onRetry: () => viewRetries++,
                ),
              ),
            ],
          ),
        ),
      ),
    );

    expect(find.text("You're offline"), findsNWidgets(2));
    expect(find.byIcon(Icons.wifi_off_rounded), findsNWidgets(2));

    await tester.tap(find.text('Retry').first);
    await tester.tap(find.text('Retry').last);
    expect(bannerRetries, 1);
    expect(viewRetries, 1);

    // Non-offline RouterException switches to generic connection error copy & icon.
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: AIErrorView(
            error: const RouterException(503, 'service unavailable'),
            onRetry: () => viewRetries++,
          ),
        ),
      ),
    );

    expect(find.text("Couldn't connect"), findsOneWidget);
    expect(find.textContaining('service unavailable'), findsOneWidget);
    expect(find.byIcon(Icons.error_outline_rounded), findsOneWidget);
    await tester.tap(find.text('Retry'));
    expect(viewRetries, 2);
  });

  testWidgets(
    'AIToolCallsPanel renders statuses, ticks while running, and respects AIShowToolCalls',
    (tester) async {
      var now = DateTime(2026, 1, 1, 12);
      final runningCall = AIToolCallUIState(
        id: '1',
        name: 'search_docs',
        detail: 'Querying index',
        startedAt: now,
      );
      final completedCall = AIToolCallUIState(
        id: '2',
        name: 'fetch_profile',
        status: AIToolCallUIStatus.completed,
        duration: const Duration(milliseconds: 250),
      );
      final failedCall = AIToolCallUIState(
        id: '3',
        name: 'send_webhook',
        detail: 'HTTP 500',
        status: AIToolCallUIStatus.failed,
        duration: const Duration(milliseconds: 42),
      );

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: AIToolCallsPanel(
              toolCalls: [runningCall, completedCall, failedCall],
              clock: () => now,
            ),
          ),
        ),
      );

      expect(find.text('Search docs'), findsOneWidget);
      expect(find.text('Querying index'), findsOneWidget);
      expect(find.text('Fetch profile'), findsOneWidget);
      expect(find.text('Send webhook'), findsOneWidget);
      expect(find.text('HTTP 500'), findsOneWidget);
      expect(find.byType(CircularProgressIndicator), findsOneWidget);
      expect(find.byIcon(Icons.check_rounded), findsOneWidget);
      expect(find.byIcon(Icons.close_rounded), findsOneWidget);
      expect(find.text('0.0s'), findsOneWidget);
      expect(find.text('0.3s'), findsOneWidget);
      expect(find.text('42ms'), findsOneWidget);

      // Advance deterministic clock and pump 100ms ticker.
      now = now.add(const Duration(milliseconds: 500));
      await tester.pump(const Duration(milliseconds: 100));
      expect(find.text('0.5s'), findsOneWidget);

      // AIShowToolCalls(showToolCalls: false) hides panel and cancels ticker cleanly.
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: AIShowToolCalls(
              showToolCalls: false,
              child: AIToolCallsPanel(toolCalls: [runningCall, completedCall], clock: () => now),
            ),
          ),
        ),
      );
      expect(find.text('Search docs'), findsNothing);
      expect(find.byType(CircularProgressIndicator), findsNothing);
    },
  );

  testWidgets('AIAudioNote round-trips attachments and AIAudioNoteBubble handles playback', (
    tester,
  ) async {
    const note = AIAudioNote(
      duration: Duration(minutes: 1, seconds: 24),
      waveform: [0.2, 0.6, 1.0, 0.5, 0.8],
      url: 'https://cdn.example.com/note.m4a',
      mimeType: 'audio/mp4',
      title: 'Voice memo',
    );

    expect(AIAudioNote.formatDuration(const Duration(seconds: 5)), '0:05');
    expect(AIAudioNote.formatDuration(note.duration), '1:24');

    final attachment = note.toAttachment();
    expect(attachment.kind, AIMessageAttachmentKind.audio);
    expect(AIAudioNote.tryFromAttachment(attachment), note);
    expect(
      AIAudioNote.tryFromAttachment(
        AIMessageAttachment.image(url: Uri.parse('https://example.com/pic.png')),
      ),
      isNull,
    );

    var playing = false;
    var toggles = 0;

    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: StatefulBuilder(
            builder: (context, setState) => AIAudioNoteBubble(
              note: note,
              isPlaying: playing,
              progress: playing ? 0.5 : 0.0,
              onPlayToggle: () => setState(() {
                toggles++;
                playing = !playing;
              }),
            ),
          ),
        ),
      ),
    );

    expect(find.text('1:24'), findsOneWidget);
    expect(find.byIcon(Icons.play_arrow_rounded), findsOneWidget);
    expect(find.byType(CustomPaint), findsWidgets);

    await tester.tap(find.byIcon(Icons.play_arrow_rounded));
    await tester.pump();
    expect(toggles, 1);
    expect(find.byIcon(Icons.pause_rounded), findsOneWidget);
  });

  testWidgets(
    'AIStarterGrid renders 2x2 starter cards, invokes onSelected, and supports itemBuilder',
    (tester) async {
      const starters = [
        AIStarter(
          title: 'Summarize',
          subtitle: 'TL;DR in 3 bullets',
          prompt: 'Summarize this thread',
          icon: Icons.summarize_rounded,
        ),
        AIStarter(
          title: 'Analyze chart',
          subtitle: 'Spot key trends',
          prompt: 'Analyze the revenue chart',
          icon: Icons.show_chart_rounded,
        ),
        AIStarter(
          title: 'Draft reply',
          prompt: 'Draft a concise follow-up',
          icon: Icons.edit_note_rounded,
        ),
        AIStarter(
          title: 'Brainstorm',
          subtitle: 'Explore options',
          prompt: 'Brainstorm 5 ideas',
          icon: Icons.lightbulb_outline_rounded,
        ),
      ];

      AIStarter? selected;

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: AIStarterGrid(starters: starters, onSelected: (s) => selected = s),
          ),
        ),
      );

      expect(find.text('Summarize'), findsOneWidget);
      expect(find.text('TL;DR in 3 bullets'), findsOneWidget);
      expect(find.byIcon(Icons.show_chart_rounded), findsOneWidget);
      expect(find.text('Brainstorm'), findsOneWidget);

      await tester.tap(find.text('Analyze chart'));
      expect(selected, starters[1]);

      // Custom itemBuilder replaces default card while wiring onTap.
      selected = null;
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: AIStarterGrid(
              starters: starters.take(2).toList(),
              onSelected: (s) => selected = s,
              itemBuilder: (context, starter, onTap) =>
                  TextButton(onPressed: onTap, child: Text('Custom: ${starter.title}')),
            ),
          ),
        ),
      );

      await tester.tap(find.text('Custom: Summarize'));
      expect(selected, starters.first);
    },
  );

  testWidgets(
    'AIMathView, AIMarkdownBody (math + code + fenceBuilder), StreamingReasoningView, and ChatComposer',
    (tester) async {
      expect(AIMathView.formatTeX(r'\alpha + \beta \leq \infty'), 'α + β ≤ ∞');
      expect(AIMathView.formatTeX(r'\frac{a + b}{c}'), '(a + b)/c');
      expect(AIMathView.formatTeX(r'\sqrt{x^2 + y_0}'), '√(x² + y₀)');
      expect(AIMathView.formatTeX(r'\sum_{i=1}^{n} x_i \rightarrow \pi'), '∑ᵢ₌₁ⁿ xᵢ → π');
      expect(AIMathView.formatTeX(r'a \pm b \times c \neq d \approx e'), 'a ± b × c ≠ d ≈ e');

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: SingleChildScrollView(
              child: Column(
                children: [
                  const AIMathView(tex: r'E = mc^2'),
                  const AIMathView(tex: r'\int_0^\infty e^{-x} dx = 1', isDisplay: true),
                  AIMarkdownBody(
                    data:
                        'Formula \$E = mc^2\$\n\n```dart\nfinal x = 1;\n```\n\n```chart\n{"v":1}\n```',
                    useDollarDelimitersForMath: true,
                    fenceBuilder: (context, language, code) =>
                        language == 'chart' ? Text('ChartFence:$code') : null,
                  ),
                  const StreamingReasoningView(
                    text: 'First step\nSecond step',
                    isThinking: false,
                    duration: Duration(seconds: 3),
                  ),
                ],
              ),
            ),
          ),
        ),
      );
      await tester.pump();

      expect(find.text('E = mc²'), findsWidgets);
      expect(find.text('∫₀^∞ e⁻ˣ dx = 1'), findsOneWidget);
      expect(find.byType(CodeBlockView), findsOneWidget);
      expect(find.text('ChartFence:{"v":1}'), findsOneWidget);
      expect(find.text('Thought for 3s'), findsOneWidget);

      // ChatComposer supports chatOptions, onPickAttachments, onDictate, and attachment chips.
      final composer = ChatComposerController(
        chatOptions: const [ChatOption(id: 'think', text: 'Think harder')],
      );
      final session = AISessionController.preview(
        composer: composer,
        onSend: (t) async => 'Echo:$t',
      );
      var dictated = false;
      // Valid 1x1 transparent PNG so the composer thumbnail renders cleanly.
      final png1x1 = Uint8List.fromList(const [
        0x89,
        0x50,
        0x4E,
        0x47,
        0x0D,
        0x0A,
        0x1A,
        0x0A,
        0x00,
        0x00,
        0x00,
        0x0D,
        0x49,
        0x48,
        0x44,
        0x52,
        0x00,
        0x00,
        0x00,
        0x01,
        0x00,
        0x00,
        0x00,
        0x01,
        0x08,
        0x06,
        0x00,
        0x00,
        0x00,
        0x1F,
        0x15,
        0xC4,
        0x89,
        0x00,
        0x00,
        0x00,
        0x0A,
        0x49,
        0x44,
        0x41,
        0x54,
        0x78,
        0x9C,
        0x63,
        0x00,
        0x01,
        0x00,
        0x00,
        0x05,
        0x00,
        0x01,
        0x0D,
        0x0A,
        0x2D,
        0xB4,
        0x00,
        0x00,
        0x00,
        0x00,
        0x49,
        0x45,
        0x4E,
        0x44,
        0xAE,
        0x42,
        0x60,
        0x82,
      ]);
      final pickedAttachment = ComposerAttachment.fromBytes(
        bytes: png1x1,
        name: 'receipt.png',
        mimeType: 'image/png',
      );

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: ChatComposer(
              session: session,
              onPickAttachments: (_) async => [pickedAttachment],
              onDictate: () => dictated = true,
            ),
          ),
        ),
      );
      await tester.pump();

      // Open options sheet -> select Think harder.
      await tester.tap(find.byTooltip('Options'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Think harder'));
      await tester.pumpAndSettle();
      expect(session.composer.selectedChatOption?.id, 'think');
      expect(find.text('Think harder'), findsOneWidget);

      // Open options sheet -> tap Add photos.
      await tester.tap(find.byTooltip('Options'));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Add photos'));
      await tester.pumpAndSettle();
      expect(session.composer.attachments.map((a) => a.name), ['receipt.png']);

      await tester.tap(find.byTooltip('Dictate'));
      await tester.pump();
      expect(dictated, isTrue);

      // AIConversationView invokes uiBuilder for messages with uiDocument and onShare on replies.
      String? sharedText;
      final uiSession = AISessionController.preview(
        messages: [
          AIMessage(id: 'u1', role: AIMessageRole.user, text: 'Show flight card'),
          AIMessage(
            id: 'a1',
            role: AIMessageRole.assistant,
            text: 'Here is your flight.',
            uiDocument: const AIUIDocument(
              format: AIUIFormat.openUI,
              content: 'root = Card("Flight")',
            ),
          ),
        ],
      );

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: AIConversationView(
              controller: uiSession,
              uiBuilder: (_, doc, messageId, _) => Text('GenUI:$messageId:${doc.format}'),
              onShare: (message) => sharedText = message.text,
            ),
          ),
        ),
      );
      await tester.pump();

      expect(find.text('GenUI:a1:openui'), findsOneWidget);
      await tester.tap(find.byTooltip('Share'));
      await tester.pump();
      expect(sharedText, 'Here is your flight.');

      await tester.pumpWidget(const SizedBox.shrink());
      session.dispose();
      composer.dispose();
      uiSession.dispose();
    },
  );

  testWidgets(
    'AIMarkdownBody caches highlighted code fences, StreamingMessageView honors reduce-motion, '
    'and ChatComposer isolates keystroke rebuilds',
    (tester) async {
      // 1. AIMarkdownBody caches highlighted CodeBlockView across streaming updates.
      var highlightCalls = 0;
      TextSpan? highlighter(CodeHighlightRequest req) {
        highlightCalls++;
        return TextSpan(text: req.code, style: req.baseStyle);
      }

      const fence = '```dart\nfinal answer = 42;\n```\n\n';
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: AIMarkdownBody(data: '${fence}First sentence.', codeHighlighter: highlighter),
          ),
        ),
      );
      await tester.pump();
      expect(highlightCalls, 1);

      // Append streaming prose below the finished fence; fence must hit LRU cache without
      // re-highlighting.
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: AIMarkdownBody(
              data: '${fence}First sentence. Second sentence streaming in.',
              codeHighlighter: highlighter,
            ),
          ),
        ),
      );
      await tester.pump();
      expect(highlightCalls, 1);

      // 2. StreamingMessageView respects MediaQuery.disableAnimations by revealing immediately.
      await tester.pumpWidget(
        const MediaQuery(
          data: MediaQueryData(disableAnimations: true),
          child: MaterialApp(
            home: Scaffold(
              body: StreamingMessageView(
                text: 'Revealed immediately under reduce motion',
                expectMoreText: true,
              ),
            ),
          ),
        ),
      );
      expect(find.text('Revealed immediately under reduce motion'), findsOneWidget);

      // 3. ChatComposer isolates keystrokes so typing does not rebuild leading/trailing slots.
      final composerCtrl = ChatComposerController();
      addTearDown(composerCtrl.dispose);
      var slotBuilds = 0;

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: ChatComposer.standalone(
              controller: composerCtrl,
              trailing: Builder(
                builder: (_) {
                  slotBuilds++;
                  return const Icon(Icons.bolt_rounded);
                },
              ),
            ),
          ),
        ),
      );
      expect(slotBuilds, 1);

      composerCtrl.text = 'H';
      await tester.pump();
      composerCtrl.text = 'Hello world';
      await tester.pump();
      expect(slotBuilds, 1);
    },
  );

  testWidgets('AIToolApprovalCard and AIToolAuthorizationCard handle states and callbacks', (
    tester,
  ) async {
    // Null request renders SizedBox.shrink.
    await tester.pumpWidget(
      const MaterialApp(home: Scaffold(body: AIToolApprovalCard.fromRequest(request: null))),
    );
    expect(find.byType(FilledButton), findsNothing);
    expect(find.byType(OutlinedButton), findsNothing);

    var approveCount = 0;
    var declineCount = 0;
    const approval = AIToolApproval(
      title: 'Issue refund?',
      reason: 'to refund the damaged order',
      message: 'Refunds \$42.00 to the card on file.',
      allowTitle: 'Approve refund',
      declineTitle: 'Decline refund',
    );

    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: AIToolApprovalCard(
            approval: approval,
            onApprove: () => approveCount++,
            onDecline: () => declineCount++,
          ),
        ),
      ),
    );
    expect(find.text('Issue refund?'), findsOneWidget);
    expect(find.text('to refund the damaged order'), findsOneWidget);
    expect(find.text('Refunds \$42.00 to the card on file.'), findsOneWidget);

    await tester.tap(find.text('Approve refund'));
    await tester.tap(find.text('Decline refund'));
    await tester.pump();
    expect(approveCount, 1);
    expect(declineCount, 1);

    // Sending state disables buttons.
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: AIToolApprovalCard(
            approval: approval,
            state: const AIToolApprovalSending(AIToolApprovalDecision.allowed),
            onApprove: () => approveCount++,
            onDecline: () => declineCount++,
          ),
        ),
      ),
    );
    await tester.pump();
    expect(find.byType(CircularProgressIndicator), findsOneWidget);
    await tester.tap(find.text('Decline refund'));
    await tester.pump();
    expect(declineCount, 1);

    // Sent state shows Allowed indicator.
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: AIToolApprovalCard(
            approval: approval,
            state: const AIToolApprovalSent(AIToolApprovalDecision.allowed),
            onApprove: () => approveCount++,
            onDecline: () => declineCount++,
          ),
        ),
      ),
    );
    await tester.pump();
    expect(find.text('Allowed'), findsOneWidget);
    expect(find.text('Decline refund'), findsNothing);

    // Failed state shows retry message and re-enables buttons.
    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: AIToolApprovalCard(
            approval: approval,
            state: const AIToolApprovalFailed(AIToolApprovalDecision.allowed, 'offline'),
            onApprove: () => approveCount++,
            onDecline: () => declineCount++,
          ),
        ),
      ),
    );
    await tester.pump();
    expect(find.text('Could not send your response. Please try again.'), findsOneWidget);
    await tester.tap(find.text('Approve refund'));
    await tester.pump();
    expect(approveCount, 2);

    // AIToolAuthorizationCard handles connect, decline, and failed states.
    var connects = 0;
    var declines = 0;
    final auth = AIToolAuthorization(
      title: 'Connect Google Calendar',
      message: 'Sign in to check your availability.',
      url: Uri.parse('https://example.com/oauth'),
    );

    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: AIToolAuthorizationCard(
            authorization: auth,
            onConnect: () => connects++,
            onDecline: () => declines++,
          ),
        ),
      ),
    );
    expect(find.text('Connect Google Calendar'), findsOneWidget);
    await tester.tap(find.text('Connect'));
    await tester.tap(find.text('Not now'));
    await tester.pump();
    expect(connects, 1);
    expect(declines, 1);

    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: AIToolAuthorizationCard(
            authorization: auth,
            state: const AIToolAuthorizationFailed('denied'),
          ),
        ),
      ),
    );
    await tester.pump();
    expect(find.text('Connection did not finish. Please try again.'), findsOneWidget);
  });
}
