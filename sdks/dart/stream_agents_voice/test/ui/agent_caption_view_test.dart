// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_voice/src/rtc/rtc.dart';
import 'package:stream_agents_voice/src/state/state.dart';
import 'package:stream_agents_voice/src/ui/ui.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  group('AgentCaptionView', () {
    testWidgets(
      'handles null/empty captions, speaker/italics/visibility options, and controller binding',
      (tester) async {
        // Null and whitespace-only captions render SizedBox.shrink.
        await tester.pumpWidget(
          const MaterialApp(home: Scaffold(body: AgentCaptionView(caption: null))),
        );
        expect(find.byType(AnimatedOpacity), findsNothing);
        expect(find.byType(Text), findsNothing);

        await tester.pumpWidget(
          const MaterialApp(
            home: Scaffold(
              body: AgentCaptionView(caption: VoiceCaption(text: '   ', isUser: false)),
            ),
          ),
        );
        expect(find.byType(AnimatedOpacity), findsNothing);
        expect(find.byType(Text), findsNothing);

        // Agent caption shows speaker label and full opacity.
        await tester.pumpWidget(
          const MaterialApp(
            home: Scaffold(
              body: AgentCaptionView(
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
              body: AgentCaptionView(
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
              body: AgentCaptionView(
                caption: VoiceCaption(text: 'Hello there', isUser: false),
                showSpeaker: false,
              ),
            ),
          ),
        );
        expect(find.text('Agent'), findsNothing);
        expect(find.text('Hello there'), findsOneWidget);

        // AgentCaptionView.controller binds to AIVoiceController.caption and clears on leave.
        final voice = AIVoiceController.preview(
          isJoined: true,
          caption: const VoiceCaption(text: 'Live caption text', isUser: false),
        );
        addTearDown(voice.dispose);

        await tester.pumpWidget(
          MaterialApp(home: Scaffold(body: AgentCaptionView.controller(voice))),
        );
        expect(find.text('Live caption text'), findsOneWidget);

        await voice.leave();
        await tester.pump();
        expect(find.byType(Text), findsNothing);

        await tester.pumpWidget(const SizedBox.shrink());
      },
    );

    testWidgets('tail-fits overflowing captions in widget layout and via fitTail', (tester) async {
      const longCaption =
          'alpha bravo charlie delta echo foxtrot golf hotel india juliet kilo lima mike november';

      await tester.pumpWidget(
        const MaterialApp(
          home: Scaffold(
            body: Center(
              child: SizedBox(
                width: 200,
                child: AgentCaptionView(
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

      // fitTail returns original text when it fits and ellipses leading words when overflowing.
      const style = TextStyle(fontSize: 16);
      expect(AgentCaptionView.fitTail('short text', style: style, maxWidth: 400), 'short text');

      const longText =
          'one two three four five six seven eight nine ten eleven twelve thirteen fourteen';
      final fitted = AgentCaptionView.fitTail(longText, style: style, maxWidth: 160, maxLines: 2);
      expect(fitted, startsWith('…'));
      expect(fitted, endsWith('fourteen'));
      expect(fitted.length, lessThan(longText.length));

      // AgentCaptionStyle.fading renders centered ShaderMask transcript without the dark pill box
      // and defaults maxLines to 4.
      await tester.pumpWidget(
        const MaterialApp(
          home: Scaffold(
            body: Center(
              child: SizedBox(
                width: 240,
                child: AgentCaptionView(
                  caption: VoiceCaption(text: longCaption, isUser: false),
                  style: AgentCaptionStyle.fading,
                  showSpeaker: false,
                ),
              ),
            ),
          ),
        ),
      );

      final fadingWidget = tester.widget<AgentCaptionView>(find.byType(AgentCaptionView));
      expect(fadingWidget.maxLines, 4);
      expect(find.byType(ShaderMask), findsOneWidget);
      expect(find.byWidgetPredicate((w) => w is Container && w.decoration != null), findsNothing);
      final fadingText = tester.widget<Text>(find.byType(Text));
      expect(fadingText.textAlign, TextAlign.center);
      expect(fadingText.maxLines, 4);
    });
  });
}
