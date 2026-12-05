// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents/src/state/state.dart';
import 'package:stream_agents/src/ui/agent_audio_note_bubble.dart';
import 'package:stream_agents/src/ui/agent_error_view.dart';
import 'package:stream_agents/src/ui/agent_math_view.dart';
import 'package:stream_agents/src/ui/agent_starter_grid.dart';
import 'package:stream_agents/src/ui/agent_tool_calls_panel.dart';
import 'package:stream_agents/src/ui/agent_voice_theme.dart';
import 'package:stream_agents/src/ui/stream_agents_theme.dart';
import 'package:stream_agents_core/stream_agents_core.dart';
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';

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
    'StreamAgentsTheme propagates light, dark, brand themes, component builders, and preserves extensions',
    (tester) async {
      // toThemeData preserves unrelated extensions.
      const marker = _MarkerExtension('keep-me');
      final brand = StreamAgentsThemeData.brand(
        primary: const Color(0xFF6C5CE7),
        secondary: const Color(0xFF00CEC9),
        brightness: Brightness.dark,
        voiceUserColors: const [Color(0xFFFF7675)],
      );
      final merged = brand.toThemeData(
        base: ThemeData(brightness: Brightness.dark, extensions: const [marker]),
      );
      expect(merged.extension<_MarkerExtension>()?.tag, 'keep-me');
      expect(merged.extension<StreamTheme>()?.colorScheme.accentPrimary, const Color(0xFF6C5CE7));
      expect(merged.extension<AITheme>(), isNotNull);
      expect(merged.extension<AgentVoiceTheme>()?.agentColors, const [
        Color(0xFF6C5CE7),
        Color(0xFF00CEC9),
      ]);
      expect(merged.extension<AgentVoiceTheme>()?.userColors, const [Color(0xFFFF7675)]);
      expect(merged.colorScheme.primary, const Color(0xFF6C5CE7));
      expect(merged.brightness, Brightness.dark);

      // light and dark factories expose Stream Monochrome + Blue Spark defaults cleanly.
      final light = StreamAgentsThemeData.light();
      final dark = StreamAgentsThemeData.dark();
      expect(light.extensions.length, 3);
      expect(light.resolvedStreamTheme.colorScheme.accentPrimary, const Color(0xFF005FFF));
      expect(
        light.resolvedAiTheme.conversationTheme.userMessageBackgroundColor,
        const Color(0xFFF6F8FA),
      );
      expect(dark.resolvedStreamTheme.colorScheme.accentPrimary, const Color(0xFF4586FF));
      expect(dark.resolvedStreamTheme.colorScheme.backgroundApp, const Color(0xFF000000));
      expect(
        dark.resolvedAiTheme.conversationTheme.userMessageBackgroundColor,
        const Color(0xFF1C1C1C),
      );

      // StreamAgentsTheme widget merges onto ambient Theme and registers componentBuilders.
      late StreamTheme readStreamTheme;
      late AITheme readAiTheme;
      late AgentVoiceTheme readVoiceTheme;
      late Color readPrimary;
      StreamComponentBuilder<AIMathProps>? mathBuilder;

      await tester.pumpWidget(
        MaterialApp(
          theme: ThemeData(extensions: const [marker]),
          home: StreamAgentsTheme(
            data: brand,
            componentBuilders: streamAIComponentBuilders(
              math: (context, props) => AgentMathView(tex: props.tex, isDisplay: !props.inline),
            ),
            child: Builder(
              builder: (context) {
                readStreamTheme = StreamTheme.of(context);
                readAiTheme = AITheme.of(context);
                readVoiceTheme = AgentVoiceTheme.of(context);
                readPrimary = Theme.of(context).colorScheme.primary;
                mathBuilder = StreamComponentFactory.of(context).extension<AIMathProps>();
                expect(Theme.of(context).extension<_MarkerExtension>()?.tag, 'keep-me');
                return const SizedBox.shrink();
              },
            ),
          ),
        ),
      );

      expect(readStreamTheme.colorScheme.accentPrimary, const Color(0xFF6C5CE7));
      expect(readAiTheme, brand.resolvedAiTheme);
      expect(readVoiceTheme.agentColors, const [Color(0xFF6C5CE7), Color(0xFF00CEC9)]);
      expect(readPrimary, const Color(0xFF6C5CE7));
      expect(mathBuilder, isNotNull);
    },
  );

  testWidgets('AgentOfflineBanner and AgentErrorView render offline vs generic errors and retry', (
    tester,
  ) async {
    var bannerRetries = 0;
    var viewRetries = 0;

    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: Column(
            children: [
              AgentOfflineBanner(onRetry: () => bannerRetries++),
              Expanded(
                child: AgentErrorView(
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
          body: AgentErrorView(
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
    'AgentToolCallsPanel renders statuses, ticks while running, and respects visibility',
    (tester) async {
      var now = DateTime(2026, 1, 1, 12, 0, 0);
      final runningCall = AgentToolCallUIState(
        id: '1',
        name: 'search_docs',
        detail: 'Querying index',
        status: AgentToolCallUIStatus.running,
        startedAt: now,
      );
      final completedCall = AgentToolCallUIState(
        id: '2',
        name: 'fetch_profile',
        status: AgentToolCallUIStatus.completed,
        duration: const Duration(milliseconds: 250),
      );
      final failedCall = AgentToolCallUIState(
        id: '3',
        name: 'send_webhook',
        detail: 'HTTP 500',
        status: AgentToolCallUIStatus.failed,
        duration: const Duration(milliseconds: 42),
      );

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: AgentToolCallsPanel(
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

      // AgentShowToolCalls(showToolCalls: false) hides panel and cancels ticker cleanly.
      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: AgentShowToolCalls(
              showToolCalls: false,
              child: AgentToolCallsPanel(toolCalls: [runningCall, completedCall], clock: () => now),
            ),
          ),
        ),
      );
      expect(find.text('Search docs'), findsNothing);
      expect(find.byType(CircularProgressIndicator), findsNothing);
    },
  );

  testWidgets('AgentAudioNote round-trips attachments and AgentAudioNoteBubble handles playback', (
    tester,
  ) async {
    const note = AgentAudioNote(
      duration: Duration(minutes: 1, seconds: 24),
      waveform: [0.2, 0.6, 1.0, 0.5, 0.8],
      url: 'https://cdn.example.com/note.m4a',
      mimeType: 'audio/mp4',
      title: 'Voice memo',
    );

    expect(AgentAudioNote.formatDuration(const Duration(seconds: 5)), '0:05');
    expect(AgentAudioNote.formatDuration(note.duration), '1:24');

    final attachment = note.toAttachment();
    expect(attachment.kind, kAgentAudioNoteAttachmentKind);
    expect(AgentAudioNote.tryFromAttachment(attachment), note);
    expect(
      AgentAudioNote.tryFromAttachment(
        AIMessageAttachment.image(Uri.parse('https://example.com/pic.png')),
      ),
      isNull,
    );

    var playing = false;
    var toggles = 0;

    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: StatefulBuilder(
            builder: (context, setState) => AgentAudioNoteBubble(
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
    'AgentStarterGrid renders 2x2 starter cards, invokes onSelected, and supports itemBuilder',
    (tester) async {
      const starters = [
        AgentStarter(
          title: 'Summarize',
          subtitle: 'TL;DR in 3 bullets',
          prompt: 'Summarize this thread',
          icon: Icons.summarize_rounded,
        ),
        AgentStarter(
          title: 'Analyze chart',
          subtitle: 'Spot key trends',
          prompt: 'Analyze the revenue chart',
          icon: Icons.show_chart_rounded,
        ),
        AgentStarter(
          title: 'Draft reply',
          prompt: 'Draft a concise follow-up',
          icon: Icons.edit_note_rounded,
        ),
        AgentStarter(
          title: 'Brainstorm',
          subtitle: 'Explore options',
          prompt: 'Brainstorm 5 ideas',
          icon: Icons.lightbulb_outline_rounded,
        ),
      ];

      AgentStarter? selected;

      await tester.pumpWidget(
        MaterialApp(
          home: Scaffold(
            body: AgentStarterGrid(starters: starters, onSelected: (s) => selected = s),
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
            body: AgentStarterGrid(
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

  testWidgets('AgentMathView formats TeX expressions and renders inline and display modes', (
    tester,
  ) async {
    expect(AgentMathView.formatTeX(r'\alpha + \beta \leq \infty'), 'α + β ≤ ∞');
    expect(AgentMathView.formatTeX(r'\frac{a + b}{c}'), '(a + b)/c');
    expect(AgentMathView.formatTeX(r'\sqrt{x^2 + y_0}'), '√(x² + y₀)');
    expect(AgentMathView.formatTeX(r'\sum_{i=1}^{n} x_i \rightarrow \pi'), '∑ᵢ₌₁ⁿ xᵢ → π');
    expect(AgentMathView.formatTeX(r'a \pm b \times c \neq d \approx e'), 'a ± b × c ≠ d ≈ e');

    await tester.pumpWidget(
      const MaterialApp(
        home: Scaffold(
          body: Column(
            children: [
              AgentMathView(tex: r'E = mc^2'),
              AgentMathView(tex: r'\int_0^\infty e^{-x} dx = 1', isDisplay: true),
            ],
          ),
        ),
      ),
    );

    expect(find.text('E = mc²'), findsOneWidget);
    expect(find.text('∫₀^∞ e⁻ˣ dx = 1'), findsOneWidget);
    expect(find.byType(SingleChildScrollView), findsOneWidget);
  });
}
