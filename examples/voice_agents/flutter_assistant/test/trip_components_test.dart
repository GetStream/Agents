// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter_assistant/agent_chat.dart';
import 'package:flutter_assistant/brand_theme.dart';
import 'package:flutter_assistant/trip_components.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_voice/stream_agents_voice.dart';
import 'package:stream_core_flutter/core.dart';
import 'package:stream_agents_openui/stream_agents_openui.dart';

import 'support/ui_message.dart';

void main() {
  setUpAll(() async {
    TestWidgetsFlutterBinding.ensureInitialized();
    await TripComponents.load();
  });

  group('SeatSelectorComponent', () {
    const offered = '''
root = SeatSelector([{id: "T1", zone: "Cliff Terrace", seats: 2, available: true}, {id: "T4", zone: "Harbor Window", seats: 4, available: true}])
''';
    const others = '''
root = SeatSelector([{id: "T7", zone: "Garden", seats: 6, available: true}])
''';

    Future<void> show(WidgetTester tester, AgentChat chat, List<UIMessage> replies) async {
      final host = AIUIHost(
        components: TripComponents.all,
        renderers: [OpenUIRenderer()],
        send: (_) async {},
      );
      addTearDown(host.dispose);
      host.receive(replies);
      await tester.pumpWidget(
        MaterialApp(
          theme: ThemeData(extensions: [StreamTheme.light()]),
          home: Scaffold(
            body: AgentChatScope(
              chat: chat,
              child: BrandThemeScope(
                child: Column(
                  children: [
                    for (final reply in replies)
                      AIUIView(host: host, document: reply.uiDocument, messageId: reply.id),
                  ],
                ),
              ),
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();
    }

    testWidgets('can\'t be tapped while the agent is still writing it', (tester) async {
      final chat = AgentChat(null);
      addTearDown(chat.dispose);
      await show(tester, chat, [
        UIMessage(
          'm1',
          'root = SeatSelector([{id: "T1", zone: "Cliff Terrace", seats: 2, available: true}, '
              '{id: "T4", zone: "Harbor Window", seats: 4, available: true}])',
          isStreaming: true,
        ),
      ]);

      final chip = tester.widget<ChoiceChip>(
        find.ancestor(of: find.textContaining('T4 · Harbor'), matching: find.byType(ChoiceChip)),
      );
      expect(chip.onSelected, isNull);
    });

    testWidgets('starts with no table chosen', (tester) async {
      final chat = AgentChat(null);
      addTearDown(chat.dispose);
      await show(tester, chat, [UIMessage('m1', offered)]);

      final chips = tester.widgetList<ChoiceChip>(find.byType(ChoiceChip)).toList();
      expect(find.textContaining('T1 · Cliff Terrace'), findsOneWidget);
      expect(find.textContaining('T4 · Harbor Window'), findsOneWidget);
      expect(chips, hasLength(2));
      expect(chips.where((chip) => chip.selected), isEmpty);
    });

    testWidgets('shows the booking of one of its tables in place of the tables', (tester) async {
      final chat = AgentChat(null);
      addTearDown(chat.dispose);
      await show(tester, chat, [UIMessage('m1', offered), UIMessage('m2', others)]);
      expect(find.text('Select a table zone'), findsNWidgets(2));
      expect(find.textContaining('T4 · Harbor Window'), findsOneWidget);

      final reservation = chat.reserve('T4', 'Harbor Window', 'tonight at 8pm');
      await tester.pumpAndSettle();

      expect(find.text('Table T4 reserved'), findsOneWidget);
      expect(find.text('Harbor Window · 4 people · tonight at 8pm'), findsOneWidget);
      expect(find.text('Confirmation ${reservation.code}'), findsOneWidget);
      // The booked card no longer offers its tables.
      expect(find.textContaining('T1 · Cliff Terrace'), findsNothing);
      expect(find.textContaining('T4 · Harbor Window'), findsNothing);
      // The card of other tables still offers them.
      expect(find.text('Select a table zone'), findsOneWidget);
      expect(find.textContaining('T7 · Garden'), findsOneWidget);
    });
  });
  group('PlaceCard', () {
    tearDown(() => BrandProfile.active.value = BrandProfile.stream);

    Widget branded(Widget child) => MaterialApp(
      theme: ThemeData(
        extensions: [
          StreamTheme.light(),
          AITheme.light(primary: BrandProfile.ember.accent),
        ],
      ),
      home: Scaffold(body: BrandThemeScope(child: child)),
    );

    // In a column, as a reply's cards are: as tall as what it shows.
    Widget card(String title) => branded(
      Column(
        children: [
          PlaceCard(title: title, note: 'Take the morning boat', animates: false, onAsk: () {}),
        ],
      ),
    );

    // The card's padding and the space between its lines.
    double bare(WidgetTester tester) =>
        tester.getSize(find.text('Bay of Bones')).height +
        4 +
        tester.getSize(find.text('Take the morning boat')).height +
        20;

    testWidgets('writes its note in the brand\'s accent', (tester) async {
      BrandProfile.active.value = BrandProfile.ember;
      await tester.pumpWidget(card('Bay of Bones'));
      await tester.pumpAndSettle();

      final note = tester.widget<Text>(find.text('Take the morning boat'));
      expect(note.style?.color, BrandProfile.ember.accent);
    });

    testWidgets('keeps the lines of a summary while it loads', (tester) async {
      await tester.pumpWidget(card('Bay of Bones'));

      expect(tester.getSize(find.byType(PlaceCard)).height, greaterThan(bare(tester) + 20));
      await tester.pumpAndSettle();
    });

    testWidgets('gives up the lines of a summary that never comes', (tester) async {
      // A test's HTTP client answers every request with an error, as Wikipedia does for a place
      // it has no article about.
      await tester.pumpWidget(card('Bay of Bones'));
      await tester.pumpAndSettle();

      expect(tester.getSize(find.byType(PlaceCard)).height, lessThanOrEqualTo(bare(tester)));
    });
  });

  group('TripMap', () {
    tearDown(() => BrandProfile.active.value = BrandProfile.stream);

    testWidgets('marks its places in the brand\'s accent', (tester) async {
      BrandProfile.active.value = BrandProfile.ember;
      await tester.pumpWidget(
        MaterialApp(
          theme: ThemeData(
            extensions: [
              StreamTheme.light(),
              AITheme.light(primary: BrandProfile.ember.accent),
            ],
          ),
          home: Scaffold(
            body: BrandThemeScope(
              child: TripMap(
                places: const [(name: 'Bay of Bones', latitude: 42.4, longitude: 18.7)],
                dropsPins: false,
                onSelect: (_) {},
              ),
            ),
          ),
        ),
      );
      await tester.pump();

      final pin = tester.widget<Icon>(find.byIcon(Icons.location_on));
      expect(pin.color, BrandProfile.ember.accent);
    });
  });
}
