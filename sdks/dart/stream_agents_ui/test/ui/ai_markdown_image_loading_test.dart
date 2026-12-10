// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_ui/src/chat/chat.dart';
import 'package:stream_agents_ui/src/state/state.dart';
import 'package:stream_agents_ui/src/ui/ui.dart';

void main() {
  group('AIMarkdownImageLoading', () {
    final taps = <String?>[];
    setUp(taps.clear);

    Future<void> pumpReply(
      WidgetTester tester,
      String reply, [
      AIMarkdownImageLoading loading = AIMarkdownImageLoading.never,
    ]) => tester.pumpWidget(
      MaterialApp(
        home: Scaffold(
          body: AIMarkdownBody(
            data: reply,
            imageLoading: loading,
            onTapLink: (_, href, _) => taps.add(href),
          ),
        ),
      ),
    );

    Finder networkImage(String url) => find.byWidgetPredicate(
      (widget) =>
          widget is Image &&
          widget.image is NetworkImage &&
          (widget.image as NetworkImage).url == url,
    );

    testWidgets('loads no image by default, and shows a link to its address instead', (
      tester,
    ) async {
      await pumpReply(tester, '![a chart](https://images.example.com/chart.png)');

      expect(find.byType(Image), findsNothing);
      await tester.tap(find.text('Image: a chart', findRichText: true));
      expect(taps, ['https://images.example.com/chart.png']);
    });

    testWidgets('names the host when the image has no description', (tester) async {
      await pumpReply(tester, '![](https://images.example.com/chart.png)');

      expect(find.byType(Image), findsNothing);
      expect(find.text('Image: images.example.com', findRichText: true), findsOneWidget);
    });

    testWidgets('loads only the HTTPS images of the hosts it names', (tester) async {
      await pumpReply(
        tester,
        '![allowed](https://images.example.com/a.png)\n\n'
        '![plain](http://images.example.com/b.png)\n\n'
        '![elsewhere](https://tracker.example.net/c.png)',
        AIMarkdownImageLoading.hosts(const {'Images.Example.com'}),
      );

      expect(find.byType(Image), findsOneWidget);
      expect(networkImage('https://images.example.com/a.png'), findsOneWidget);
      expect(find.text('Image: plain', findRichText: true), findsOneWidget);
      expect(find.text('Image: elsewhere', findRichText: true), findsOneWidget);
    });

    testWidgets('never loads a file, an asset or inline data, even when told to load anything', (
      tester,
    ) async {
      await pumpReply(
        tester,
        '![path](/data/user/0/app/secret.png)\n\n'
        '![file](file:///tmp/secret.png)\n\n'
        '![asset](resource:assets/logo.png)\n\n'
        '![inline](data:image/gif;base64,R0lGODlhAQABAAAAACw=)',
        AIMarkdownImageLoading.custom((_) => true),
      );

      expect(find.byType(Image), findsNothing);
      for (final label in ['path', 'file', 'asset', 'inline']) {
        await tester.tap(find.text('Image: $label', findRichText: true));
      }
      expect(taps, isEmpty);
    });

    testWidgets('shows the description as it was written', (tester) async {
      await pumpReply(
        tester,
        '![Today\'s "forecast" <v2> & more](https://images.example.com/a.png)',
      );

      expect(
        find.text('Image: Today\'s "forecast" <v2> & more', findRichText: true),
        findsOneWidget,
      );
    });

    testWidgets('opens the link an image sits in, not the image', (tester) async {
      await pumpReply(
        tester,
        '[![build](https://badges.example.com/build.svg)](https://github.com/acme/repo)',
      );

      await tester.tap(find.text('Image: build', findRichText: true));
      expect(taps, ['https://github.com/acme/repo']);
    });

    testWidgets('blocks a reference-style image too', (tester) async {
      await pumpReply(tester, '![a chart][chart]\n\n[chart]: https://images.example.com/chart.png');

      expect(find.byType(Image), findsNothing);
      expect(find.text('Image: a chart', findRichText: true), findsOneWidget);
    });

    testWidgets('loads the HTTPS images its own check accepts, and no others', (tester) async {
      await pumpReply(
        tester,
        '![public](https://images.example.com/public/a.png)\n\n'
        '![private](https://images.example.com/private/b.png)',
        AIMarkdownImageLoading.custom((url) => url.path.startsWith('/public/')),
      );

      expect(find.byType(Image), findsOneWidget);
      expect(networkImage('https://images.example.com/public/a.png'), findsOneWidget);
      expect(find.text('Image: private', findRichText: true), findsOneWidget);
    });
  });

  group('AgentSessionView', () {
    testWidgets('loads the images of replies that imageLoading allows, as soon as it changes', (
      tester,
    ) async {
      final session = AgentSessionController.preview(
        messages: [
          AIMessage(
            id: 'a1',
            role: MessageRole.assistant,
            text: '![a chart](https://images.example.com/chart.png)',
          ),
        ],
      );
      addTearDown(session.dispose);
      Widget buildChat(AIMarkdownImageLoading loading) => MaterialApp(
        home: Scaffold(
          body: AgentSessionView(controller: session, imageLoading: loading),
        ),
      );
      final chart = find.byWidgetPredicate(
        (widget) =>
            widget is Image &&
            widget.image is NetworkImage &&
            (widget.image as NetworkImage).url == 'https://images.example.com/chart.png',
      );

      await tester.pumpWidget(buildChat(AIMarkdownImageLoading.never));
      await tester.pump();
      expect(chart, findsNothing);
      expect(find.text('Image: a chart', findRichText: true), findsOneWidget);

      await tester.pumpWidget(
        buildChat(AIMarkdownImageLoading.hosts(const {'images.example.com'})),
      );
      await tester.pump();
      expect(chart, findsOneWidget);
    });
  });
}
