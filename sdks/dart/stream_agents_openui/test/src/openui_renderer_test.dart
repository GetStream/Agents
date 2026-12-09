import 'package:flutter/material.dart';
import 'package:flutter/scheduler.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_openui/src/library/controls/controls.dart';
import 'package:stream_agents_openui/stream_agents_openui.dart';
import 'package:stream_agents_ui/stream_agents_ui.dart';

import 'openui_test_app.dart';

// A host whose sends, links, tools and saved state the test reads.
final class _Host implements AIUIHosting {
  _Host({this.components = const [], this.tools = const {}, this.schemes = const {'http', 'https', 'mailto'}});

  @override
  final List<AIUIComponent<Object?>> components;

  /// The schemes of the links [canOpen] lets open.
  final Set<String> schemes;

  final Map<String, Object? Function(Map<String, Object?> arguments)> tools;
  final sent = <AIUIAction>[];
  final opened = <Uri>[];
  final calls = <({String name, Map<String, Object?> arguments, bool userInitiated})>[];
  final states = <String, Object?>{};

  /// The scheduler phase of each call of [setState].
  final statePhases = <SchedulerPhase>[];

  @override
  Future<void> send(AIUIAction action) async => sent.add(action);

  @override
  Future<Object?> runTool(String name, {Map<String, Object?> arguments = const {}, bool userInitiated = false}) async {
    calls.add((name: name, arguments: arguments, userInitiated: userInitiated));
    final tool = tools[name];
    if (tool == null) throw AIUIToolException('No tool named $name');
    return tool(arguments);
  }

  @override
  AIUIComponent<Object?>? component(String name) {
    for (final component in components) {
      if (component.definition.name == name) return component;
    }
    return null;
  }

  @override
  bool canOpen(Uri url) => schemes.contains(url.scheme);

  @override
  void open(Uri url) => opened.add(url);

  @override
  Object? state(String messageId) => states[messageId];

  @override
  void setState(String messageId, Object? state) {
    statePhases.add(SchedulerBinding.instance.schedulerPhase);
    states[messageId] = state;
  }
}

AIUIDocument _doc(String content, {bool isStreaming = false}) =>
    AIUIDocument(format: AIUIFormat.openUI, isStreaming: isStreaming, content: content);

// Pumps what [engine] builds for [document] of the reply `r1`, and returns
// whether it built anything.
Future<bool> _pump(WidgetTester tester, AIUIEngine engine, AIUIDocument document, {String id = 'r1'}) async {
  final view = engine.view(document, id);
  await tester.pumpWidget(testApp(view ?? const SizedBox.shrink()));
  await tester.pump();
  return view != null;
}

const _card = 'root = Card([CardHeader("Title"), TextContent("Body")])';

const _form = '''
root = Stack([form])
form = Form("contact", buttons, [name, pass])
name = FormControl("Name", Input("name", "", "text"))
pass = FormControl("Password", Input("secret", "", "password"))
buttons = Buttons([Button("Send", @ToAssistant("Send it", "ctx"))])
''';

// What the app's place card read from the agent.
typedef _Place = ({String title});

final class _PlaceCard extends AIUIComponent<_Place> {
  const _PlaceCard([this._name = 'place_card']);

  final String _name;

  @override
  AIUIComponentDefinition get definition => AIUIComponentDefinition(
    name: _name,
    description: 'A place.',
    parameters: const [AIUIParameter.required('title', AIUIParameterType.string)],
    events: const [AIUIComponentEvent(name: 'ask_about', description: 'Asks about the place.')],
  );

  @override
  _Place readArguments(AIUIArguments arguments) => (title: arguments.string('title'));

  @override
  Widget build(BuildContext context, _Place arguments, AIUIComponentContext ui) {
    return TextButton(
      onPressed: () => ui.emit('ask_about', label: 'About ${arguments.title}', payload: {'title': arguments.title}),
      child: Text('Place ${arguments.title}'),
    );
  }
}

// An app component that shows the arguments it is given, as JSON.
final class _Counter extends AIUIComponent<Map<String, Object?>> {
  const _Counter();

  @override
  AIUIComponentDefinition get definition => const AIUIComponentDefinition(
    name: 'counter',
    description: 'A count.',
    parameters: [AIUIParameter.required('count', AIUIParameterType.integer)],
  );

  @override
  Map<String, Object?> readArguments(AIUIArguments arguments) => arguments.json;

  @override
  Widget build(BuildContext context, Map<String, Object?> arguments, AIUIComponentContext ui) {
    return Text('count ${arguments['count']} ${arguments['count'].runtimeType}');
  }
}

// An app component whose build throws.
final class _Broken extends AIUIComponent<Object?> {
  const _Broken();

  @override
  AIUIComponentDefinition get definition => const AIUIComponentDefinition(name: 'broken', description: 'Breaks.');

  @override
  Object? readArguments(AIUIArguments arguments) => null;

  @override
  Widget build(BuildContext context, Object? arguments, AIUIComponentContext ui) => throw StateError('broken');
}

void main() {
  group('capabilities', () {
    test('give the fence and the instructions, with the app instructions first', () {
      final renderer = OpenUIRenderer(instructions: 'Answer trips as UI.');
      final capabilities = renderer.capabilities(const [], const [
        AIUIToolDefinition(name: 'list_trips', description: 'Lists trips.', isReadOnly: true),
        AIUIToolDefinition(name: 'book_trip', description: 'Books a trip.'),
      ]);

      expect(capabilities.keys, ['fence', 'instructions']);
      expect(capabilities['fence'], OpenUIRenderer.fence);
      final instructions = capabilities['instructions']! as String;
      expect(instructions, startsWith('Answer trips as UI.\n\n'));
      expect(instructions, contains('Lists trips. Read-only: use it in Query() or Mutation().'));
      expect(instructions, contains('Books a trip. It changes something: use it only in Mutation()'));
    });

    test("list the app's components the agent can place, but not one whose name is taken", () {
      final renderer = OpenUIRenderer();
      final instructions =
          renderer.capabilities(const [_PlaceCard(), _PlaceCard('card')], const [])['instructions']! as String;

      expect(instructions, contains('PlaceCard('));
      expect(RegExp(r'^Card\(', multiLine: true).allMatches(instructions), hasLength(1));
    });

    test('use the chat library by default', () {
      expect(OpenUIRenderer().library, OpenUILibrary.chat);
      expect(OpenUIRenderer().format, AIUIFormat.openUI);
    });
  });

  group('view', () {
    testWidgets('shows nothing while the program has no root, then draws it', (tester) async {
      final engine = OpenUIRenderer().createEngine(_Host());
      addTearDown(engine.dispose);

      expect(await _pump(tester, engine, _doc('root = Ca', isStreaming: true)), isFalse);
      expect(await _pump(tester, engine, _doc(_card)), isTrue);
      expect(find.text('Title'), findsOneWidget);
    });

    testWidgets('shows nothing for a reply that ends without a root, nor for content that is no text', (tester) async {
      final errors = <OpenUIErrorCode>[];
      final engine = OpenUIRenderer(onError: (error, _) => errors.add(error.code)).createEngine(_Host());
      addTearDown(engine.dispose);

      expect(engine.view(_doc('Sorry, I can only answer in words.'), 'r1'), isNull);
      expect(errors, [OpenUIErrorCode.parseFailed]);
      expect(engine.view(const AIUIDocument(format: AIUIFormat.openUI, content: {'root': 1}), 'r2'), isNull);
    });

    testWidgets('a button runs only once the reply is written', (tester) async {
      final host = _Host();
      final engine = OpenUIRenderer(library: OpenUILibrary.standard).createEngine(host);
      addTearDown(engine.dispose);
      const program = 'root = Stack([Button("Go", @ToAssistant("Go"))])';

      await _pump(tester, engine, _doc(program, isStreaming: true));
      await tester.tap(find.text('Go'));
      expect(host.sent, isEmpty);

      await _pump(tester, engine, _doc(program));
      await tester.tap(find.text('Go'));
      expect(host.sent.single.name, 'continue_conversation');
    });

    for (final (label, fence) in [
      ('```Enjoy!', '```Enjoy!'),
      ('four backticks', '````\n'),
      ('a tab-indented', '\t```\n'),
    ]) {
      testWidgets('a fence the backend never closed ($label) keeps the card', (tester) async {
        final engine = OpenUIRenderer().createEngine(_Host());
        addTearDown(engine.dispose);

        expect(await _pump(tester, engine, _doc('$_card\n$fence')), isTrue);
        expect(find.text('Title'), findsOneWidget);
      });
    }

    testWidgets('a fence the backend never closed keeps the card when the reply goes on after it', (tester) async {
      final engine = OpenUIRenderer().createEngine(_Host());
      addTearDown(engine.dispose);

      expect(await _pump(tester, engine, _doc('$_card\n```Enjoy!\n\nHave fun.')), isTrue);
      expect(find.text('Title'), findsOneWidget);
    });

    testWidgets('a document received while the conversation builds is applied after the frame, the latest winning', (
      tester,
    ) async {
      final engine = OpenUIRenderer().createEngine(_Host());
      addTearDown(engine.dispose);
      final view = engine.view(_doc('root = Card([CardHeader("One")])', isStreaming: true), 'r1')!;

      await tester.pumpWidget(
        testApp(
          Builder(
            builder: (context) {
              engine
                ..receive(_doc('root = Card([CardHeader("Two")])', isStreaming: true), 'r1')
                ..receive(_doc('root = Card([CardHeader("Three")])'), 'r1');
              return view;
            },
          ),
        ),
      );
      expect(find.text('One'), findsOneWidget);
      await tester.pump();

      expect(find.text('Three'), findsOneWidget);
      expect(find.text('Two'), findsNothing);
    });

    testWidgets('content in its own fenced block is read as before', (tester) async {
      final engine = OpenUIRenderer().createEngine(_Host());
      addTearDown(engine.dispose);

      expect(await _pump(tester, engine, _doc('```openui-lang\n$_card\n```')), isTrue);
      expect(find.text('Title'), findsOneWidget);
    });

    testWidgets('a fence inside a multi-line string keeps the rest of the card', (tester) async {
      final engine = OpenUIRenderer().createEngine(_Host());
      addTearDown(engine.dispose);
      const program =
          'root = Card([CardHeader("Title"), t, CardHeader("After")])\nt = TextContent("code:\n```\nx\n```\n")';

      expect(await _pump(tester, engine, _doc(program)), isTrue);
      expect(find.text('After'), findsOneWidget);
    });

    group('theme', () {
      const brand = Color(0xFF8E24AA);
      const program = 'root = Card([Buttons([Button("Send", @ToAssistant("Send"))])])';
      Color? buttonColor(WidgetTester tester) =>
          tester.widget<FilledButton>(find.byType(FilledButton)).style!.backgroundColor!.resolve({});

      Future<void> pumpUnder(WidgetTester tester, OpenUIRenderer renderer, ThemeData appTheme) async {
        final engine = renderer.createEngine(_Host());
        addTearDown(engine.dispose);
        await tester.pumpWidget(testApp(engine.view(_doc(program), 'r1')!, appTheme: appTheme));
      }

      testWidgets("draws with the app's AITheme without a theme of its own", (tester) async {
        await pumpUnder(tester, OpenUIRenderer(), AITheme.brand(primary: brand).toThemeData());

        expect(buttonColor(tester), brand);
      });

      testWidgets('draws with its own theme over the AITheme', (tester) async {
        const red = Color(0xFFFF0000);
        await pumpUnder(
          tester,
          OpenUIRenderer(theme: OpenUIThemeData(accent: red)),
          AITheme.brand(primary: brand).toThemeData(),
        );

        expect(buttonColor(tester), red);
      });
    });
  });

  group('actions', () {
    testWidgets('a button in a form sends its label, context, message, form and values without passwords', (
      tester,
    ) async {
      final host = _Host();
      final engine = OpenUIRenderer(library: OpenUILibrary.standard).createEngine(host);
      addTearDown(engine.dispose);
      await _pump(tester, engine, _doc(_form));

      await tester.enterText(find.byType(TextField).first, 'Ann');
      await tester.enterText(find.byType(TextField).last, 'hunter2');
      await tester.tap(find.text('Send'));
      await tester.pump();

      final action = host.sent.single;
      expect(action.messageId, 'r1');
      expect(action.format, AIUIFormat.openUI);
      expect(action.name, 'continue_conversation');
      expect(action.label, 'Send');
      expect(action.payload, {
        'context': 'ctx',
        'message': 'Send it',
        'form': 'contact',
        'values': {
          'contact': {
            'name': {'value': 'Ann', 'componentType': 'Input'},
          },
        },
      });
    });

    testWidgets('a button without a label sends Continue', (tester) async {
      final host = _Host();
      final engine = OpenUIRenderer(library: OpenUILibrary.standard).createEngine(host);
      addTearDown(engine.dispose);
      await _pump(tester, engine, _doc('root = Stack([Button("", @ToAssistant("Next"))])'));

      await tester.tap(find.byType(OpenUIButton).first);

      expect(host.sent.single.label, 'Continue');
      expect(host.sent.single.payload, {'message': 'Next'});
    });

    testWidgets("a button without a label sends the app's translation", (tester) async {
      final host = _Host();
      final engine = OpenUIRenderer(library: OpenUILibrary.standard).createEngine(host);
      addTearDown(engine.dispose);
      final view = engine.view(_doc('root = Stack([Button("", @ToAssistant("Next"))])'), 'r1')!;
      await tester.pumpWidget(testApp(OpenUITranslationsScope(translations: const _Dutch(), child: view)));

      await tester.tap(find.byType(OpenUIButton).first);

      expect(host.sent.single.label, 'Doorgaan');
    });

    testWidgets("a button without a label sends the app's translation after the app's language changes", (
      tester,
    ) async {
      final host = _Host();
      final engine = OpenUIRenderer(library: OpenUILibrary.standard).createEngine(host);
      addTearDown(engine.dispose);
      final document = _doc('root = Stack([Button("", @ToAssistant("Next"))])');
      Widget app(OpenUITranslations translations) => testApp(
        OpenUITranslationsScope(
          translations: translations,
          child: Builder(builder: (_) => engine.view(document, 'r1')!),
        ),
      );
      await tester.pumpWidget(app(const DefaultOpenUITranslations()));
      await tester.pumpWidget(app(const _Dutch()));

      await tester.tap(find.byType(OpenUIButton).first);

      expect(host.sent.single.label, 'Doorgaan');
    });

    testWidgets('a web or email link opens through the host, never as an action', (tester) async {
      final host = _Host();
      final engine = OpenUIRenderer(library: OpenUILibrary.standard).createEngine(host);
      addTearDown(engine.dispose);
      await _pump(
        tester,
        engine,
        _doc(
          'root = Stack([Button("Web", @OpenUrl("https://getstream.io")), Button("Mail", @OpenUrl("mailto:hi@getstream.io")), '
          'Button("Tel", @OpenUrl("tel:+1555")), Button("Bad", @OpenUrl("getstream.io")), '
          'Button("App", @OpenUrl("intent://x#Intent;end"))])',
        ),
      );

      await tester.tap(find.text('Web'));
      await tester.tap(find.text('Mail'));
      await tester.tap(find.text('Tel'));
      await tester.tap(find.text('Bad'));
      await tester.tap(find.text('App'));

      expect(host.opened, [Uri.parse('https://getstream.io'), Uri.parse('mailto:hi@getstream.io')]);
      expect(host.sent, isEmpty);
    });

    testWidgets("a link the host can't open isn't opened", (tester) async {
      final host = _Host(schemes: const {'mailto'});
      final engine = OpenUIRenderer(library: OpenUILibrary.standard).createEngine(host);
      addTearDown(engine.dispose);
      await _pump(tester, engine, _doc('root = Stack([Button("Web", @OpenUrl("https://getstream.io"))])'));

      await tester.tap(find.text('Web'));

      expect(host.opened, isEmpty);
      expect(host.sent, isEmpty);
    });

    testWidgets("a link of a scheme the host's linkSchemes adds opens from a button, markdown and a source", (
      tester,
    ) async {
      final opened = <Uri>[];
      final host = AIUIHost(
        renderers: [OpenUIRenderer()],
        linkSchemes: const {'https', 'tel'},
        open: opened.add,
        send: (_) async {},
      );
      addTearDown(host.dispose);
      final engine = OpenUIRenderer().createEngine(host);
      addTearDown(engine.dispose);
      await _pump(
        tester,
        engine,
        _doc(
          'root = Card([TextContent("[ring](tel:+1666)"), Buttons([Button("Call", @OpenUrl("tel:+1555"))])], '
          '[{url: "tel:+1777", title: "Desk", sourceName: "d"}])',
        ),
      );

      await tester.tap(find.text('Call'));
      await tester.tapOnText(find.textRange.ofSubstring('ring'));
      await tester.tap(find.text('Desk'));

      expect(opened, [Uri.parse('tel:+1555'), Uri.parse('tel:+1666'), Uri.parse('tel:+1777')]);
    });

    testWidgets("a removed reply's buttons and app components send nothing", (tester) async {
      final host = _Host(components: const [_PlaceCard()]);
      final engine = OpenUIRenderer().createEngine(host);
      addTearDown(engine.dispose);
      await _pump(
        tester,
        engine,
        _doc('root = Card([PlaceCard("Ohrid"), Buttons([Button("Go", @ToAssistant("Go"))])])'),
      );

      engine.remove('r1');
      await tester.tap(find.text('Place Ohrid'));
      await tester.tap(find.text('Go'));
      await tester.pump();

      expect(host.sent, isEmpty);
    });
  });

  group('tools and state', () {
    testWidgets('a query runs its tool once the reply is written, and a mutation as the person asked', (tester) async {
      final host = _Host(tools: {'list': (_) => <Object?>[], 'save': (_) => true});
      final engine = OpenUIRenderer(library: OpenUILibrary.standard).createEngine(host);
      addTearDown(engine.dispose);
      const program =
          'q = Query("list", {}, [])\nm = Mutation("save", {})\nroot = Stack([Button("Save", Action([@Run(m)]))])';

      await _pump(tester, engine, _doc(program, isStreaming: true));
      expect(host.calls, isEmpty);

      engine.view(_doc(program), 'r1');
      expect(host.calls, isEmpty, reason: "the app's tool doesn't run inside the conversation's build");
      await _pump(tester, engine, _doc(program));
      await tester.pump(const Duration(seconds: 1));
      await tester.tap(find.text('Save'));
      await tester.pump(const Duration(seconds: 1));

      expect([for (final call in host.calls) (call.name, call.userInitiated)], [('list', false), ('save', true)]);
    });

    testWidgets("a tool's arguments carry whole numbers as ints", (tester) async {
      final host = _Host(tools: {'save': (_) => true});
      final engine = OpenUIRenderer(library: OpenUILibrary.standard).createEngine(host);
      addTearDown(engine.dispose);
      const program =
          'm = Mutation("save", {page: 2, size: 2.5})\n'
          'root = Stack([Button("Save", Action([@Run(m)]))])';

      await _pump(tester, engine, _doc(program));
      await tester.tap(find.text('Save'));
      await tester.pump(const Duration(seconds: 1));

      final arguments = host.calls.single.arguments;
      expect(arguments['page'], isA<int>());
      expect(arguments['size'], 2.5);
    });

    testWidgets("the reply's state is saved in the host and given back to a new engine", (tester) async {
      final host = _Host();
      final renderer = OpenUIRenderer(library: OpenUILibrary.standard);
      const program =
          r'$n = "a"'
          '\nroot = Stack([Input("q", "", "text", null, \$n), Button("B", @Set(\$n, "b"))])';
      final engine = renderer.createEngine(host);
      await _pump(tester, engine, _doc(program));

      await tester.tap(find.text('B'));
      await tester.pump();
      expect(host.states['r1'], containsPair(r'$n', 'b'));
      engine.dispose();

      final again = renderer.createEngine(host);
      addTearDown(again.dispose);
      await _pump(tester, again, _doc(program));

      expect(find.widgetWithText(TextField, 'b'), findsOneWidget);
    });

    testWidgets('state the program sets while the host builds reaches the host after the frame', (tester) async {
      final host = _Host();
      final engine = OpenUIRenderer(library: OpenUILibrary.standard).createEngine(host);
      addTearDown(engine.dispose);
      // A field saves its default as it builds, once the reply is written.
      final document = _doc(
        'root = Stack([RadioGroup("plan", [RadioItem("Free", "", "free"), RadioItem("Pro", "", "pro")], "pro")])',
      );

      await tester.pumpWidget(testApp(Builder(builder: (_) => engine.view(document, 'r1') ?? const SizedBox.shrink())));
      await tester.pump();

      expect(host.states['r1'], containsPair('plan', containsPair('value', 'pro')));
      expect(host.statePhases, everyElement(isNot(SchedulerPhase.persistentCallbacks)));
    });

    testWidgets("a tool's output that isn't JSON reads as JSON, with other values as their text", (tester) async {
      final host = _Host(
        tools: {
          'list': (_) => {
            1: {'when', Uri.parse('https://a.dev')},
          },
        },
      );
      final engine = OpenUIRenderer(library: OpenUILibrary.standard).createEngine(host);
      addTearDown(engine.dispose);
      const program =
          'q = Query("list", {}, {})\n'
          'root = Stack([TextContent("" + @Count(q["1"])), TextContent(q["1"][1])])';

      await _pump(tester, engine, _doc(program));
      await tester.pump(const Duration(seconds: 1));

      expect(find.text('2'), findsOneWidget);
      expect(find.text('https://a.dev'), findsOneWidget);
    });

    testWidgets("declared defaults and kept state aren't given to the host as new state", (tester) async {
      final host = _Host()..states['r1'] = {r'$m': 'kept'};
      final engine = OpenUIRenderer(library: OpenUILibrary.standard).createEngine(host);
      addTearDown(engine.dispose);
      host.statePhases.clear();

      await _pump(tester, engine, _doc('\$n = "a"\n\$m = "b"\nroot = Stack([TextContent("Body")])'));

      expect(host.statePhases, isEmpty);
    });

    testWidgets('state kept as a map of any key type is given back', (tester) async {
      final host = _Host()..states['r1'] = <dynamic, dynamic>{r'$n': 'kept'};
      final engine = OpenUIRenderer(library: OpenUILibrary.standard).createEngine(host);
      addTearDown(engine.dispose);

      await _pump(
        tester,
        engine,
        _doc(
          r'$n = "a"'
          '\nroot = Stack([Input("q", "", "text", null, \$n)])',
        ),
      );

      expect(find.widgetWithText(TextField, 'kept'), findsOneWidget);
    });
  });

  testWidgets("a query's refresh pauses while the app is in the background", (tester) async {
    final host = _Host(tools: {'list': (_) => <Object?>[]});
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    final engine = OpenUIRenderer().createEngine(host);
    await _pump(tester, engine, _doc('q = Query("list", {}, [], 10)\nroot = Card([CardHeader("Title")])'));
    await tester.pump(const Duration(seconds: 1));
    expect(host.calls, hasLength(1));

    // The states an app goes through to the background and back.
    void moveTo(List<AppLifecycleState> states) => states.forEach(tester.binding.handleAppLifecycleStateChanged);
    moveTo(const [AppLifecycleState.inactive, AppLifecycleState.hidden, AppLifecycleState.paused]);
    await tester.pump(const Duration(seconds: 30));
    expect(host.calls, hasLength(1));

    moveTo(const [AppLifecycleState.hidden, AppLifecycleState.inactive, AppLifecycleState.resumed]);
    await tester.pump(const Duration(seconds: 11));
    expect(host.calls, hasLength(2));
    // Disposed here, as its refresh timer must stop before the test ends.
    engine.dispose();
  });

  testWidgets('a written reply without a root or queries is dropped, so showing it again starts fresh', (tester) async {
    final errors = <OpenUIErrorCode>[];
    final engine = OpenUIRenderer(onError: (error, _) => errors.add(error.code)).createEngine(_Host());
    addTearDown(engine.dispose);
    final document = _doc('x = Nope("a")');

    expect(await _pump(tester, engine, document), isFalse);
    final first = [...errors];
    expect(first, isNotEmpty);

    expect(await _pump(tester, engine, document), isFalse);
    expect(errors, [...first, ...first]);
  });

  testWidgets('a written reply whose root waits on a query draws it once the result lands', (tester) async {
    final host = _Host(
      tools: {
        'search': (_) => {
          'items': ['a'],
        },
      },
    );
    // Before the result lands the root picks no component, which is reported.
    final engine = OpenUIRenderer(onError: (_, _) {}).createEngine(host);
    addTearDown(engine.dispose);
    const program =
        'data = Query("search", {}, {items: []})\n'
        'root = data.items.length > 0 ? Card([TextContent("Found")]) : null';

    // The host keeps the one view it got for the written reply.
    final view = engine.view(_doc(program), 'r1');
    expect(view, isNotNull);
    await tester.pumpWidget(testApp(view!));
    // The queries run once the view has shown for a frame, then land.
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));

    expect(find.text('Found'), findsOneWidget);
    expect(host.calls.map((call) => call.name), ['search']);
  });

  for (final (name, program) in [
    ('no entry', 'data = Query("search", {}, {items: []})\ntext = TextContent("hi")'),
    ('a root the library does not have', 'data = Query("search", {}, {items: []})\nroot = Nope("x")'),
  ]) {
    testWidgets('a written reply with queries and $name shows its text', (tester) async {
      final engine = OpenUIRenderer(onError: (_, _) {}).createEngine(_Host());
      addTearDown(engine.dispose);

      expect(engine.view(_doc(program), 'r1'), isNull);
    });
  }

  group('errors', () {
    testWidgets("the program's problems reach onError once, after the reply is written", (tester) async {
      final errors = <(OpenUIErrorCode, String)>[];
      final engine = OpenUIRenderer(
        onError: (error, messageId) => errors.add((error.code, messageId)),
      ).createEngine(_Host());
      addTearDown(engine.dispose);
      const program = 'root = Card([CardHeader("Title"), Nope("x")])';

      await _pump(tester, engine, _doc(program, isStreaming: true));
      expect(errors, isEmpty);

      await _pump(tester, engine, _doc(program));
      // More text, whose root has the same problem and a new one.
      await _pump(tester, engine, _doc('$program\nroot = Card([CardHeader("Title"), Nope("x"), Nada("y")])'));

      expect(errors, [(OpenUIErrorCode.unknownComponent, 'r1'), (OpenUIErrorCode.unknownComponent, 'r1')]);
    });

    testWidgets('a reply the agent writes again gives its problems again', (tester) async {
      final errors = <OpenUIErrorCode>[];
      final engine = OpenUIRenderer(onError: (error, _) => errors.add(error.code)).createEngine(_Host());
      addTearDown(engine.dispose);

      await _pump(tester, engine, _doc('root = Card([CardHeader("Title"), Nope("x")])'));
      await _pump(tester, engine, _doc('root = Card([CardHeader("Again"), Nope("x")])'));

      expect(find.text('Again'), findsOneWidget);
      expect(errors, [OpenUIErrorCode.unknownComponent, OpenUIErrorCode.unknownComponent]);
    });

    testWidgets("a tool the host can't run reaches onError with the host's message", (tester) async {
      final errors = <OpenUIError>[];
      final engine = OpenUIRenderer(onError: (error, _) => errors.add(error)).createEngine(_Host());
      addTearDown(engine.dispose);

      await _pump(tester, engine, _doc('q = Query("nope", {}, [])\nroot = Card([CardHeader("Title")])'));
      await tester.pump(const Duration(seconds: 1));

      expect(errors.single.code, OpenUIErrorCode.toolError);
      expect(errors.single.message, contains('No tool named nope'));
      expect(errors.single.message, isNot(contains('AIUIToolException')));
    });

    testWidgets('a builder that throws reaches onError as a render error', (tester) async {
      final errors = <OpenUIError>[];
      final engine = OpenUIRenderer(
        onError: (error, _) => errors.add(error),
      ).createEngine(_Host(components: const [_Broken()]));
      addTearDown(engine.dispose);
      final reported = <FlutterErrorDetails>[];
      final onFlutterError = FlutterError.onError;
      FlutterError.onError = reported.add;

      const program = 'root = Card([CardHeader("Title"), b])\nb = Broken()';
      await _pump(tester, engine, _doc(program, isStreaming: true));
      expect(errors, isEmpty);
      await _pump(tester, engine, _doc(program));
      await _pump(tester, engine, _doc('$program\n'));
      FlutterError.onError = onFlutterError;

      expect(reported, isNotEmpty, reason: 'it reaches FlutterError too, while streaming as well');
      expect(
        reported,
        everyElement(predicate<FlutterErrorDetails>((d) => d.exception is StateError && d.stack != null)),
      );
      expect(errors.single.code, OpenUIErrorCode.renderError);
      expect(errors.single.component, 'Broken');
      expect(errors.single.statementId, 'b');
      expect(find.text('Title'), findsOneWidget);
    });

    testWidgets('a builder that throws goes to FlutterError without onError', (tester) async {
      final engine = OpenUIRenderer().createEngine(_Host(components: const [_Broken()]));
      addTearDown(engine.dispose);

      await _pump(tester, engine, _doc('root = Card([CardHeader("Title"), Broken()])'));

      expect(tester.takeException(), isA<StateError>());
    });
  });

  group('app components', () {
    testWidgets('are drawn with their arguments, and their events name them', (tester) async {
      final host = _Host(components: const [_PlaceCard()]);
      final engine = OpenUIRenderer().createEngine(host);
      addTearDown(engine.dispose);

      await _pump(tester, engine, _doc('root = Card([PlaceCard("Ohrid")])'));
      await tester.tap(find.text('Place Ohrid'));

      expect(
        host.sent.single,
        const AIUIAction(
          messageId: 'r1',
          format: AIUIFormat.openUI,
          name: 'ask_about',
          label: 'About Ohrid',
          payload: {'title': 'Ohrid', 'component': 'place_card'},
        ),
      );
    });

    testWidgets('get a whole number as an int', (tester) async {
      final engine = OpenUIRenderer().createEngine(_Host(components: const [_Counter()]));
      addTearDown(engine.dispose);

      await _pump(tester, engine, _doc('root = Card([Counter(2)])'));

      expect(find.text('count 2 int'), findsOneWidget);
    });

    testWidgets('draw nothing while their values are still arriving', (tester) async {
      final engine = OpenUIRenderer().createEngine(_Host(components: const [_PlaceCard()]));
      addTearDown(engine.dispose);

      await _pump(tester, engine, _doc('root = Card([CardHeader("Title"), PlaceCard(1)])', isStreaming: true));

      expect(find.textContaining('Place'), findsNothing);
      expect(tester.takeException(), isNull);
    });

    testWidgets('one whose name the library has is left out, and the built-in one is drawn', (tester) async {
      final reported = <FlutterErrorDetails>[];
      final previous = FlutterError.onError;
      FlutterError.onError = reported.add;
      final engine = OpenUIRenderer().createEngine(_Host(components: const [_PlaceCard('card_header')]));
      FlutterError.onError = previous;
      addTearDown(engine.dispose);

      await _pump(tester, engine, _doc('root = Card([CardHeader("Title")])'));

      expect(find.text('Title'), findsOneWidget);
      expect(find.textContaining('Place'), findsNothing);
      expect(reported.single.exception.toString(), contains("'card_header'"));
    });
  });

  group('in a conversation', () {
    // A conversation of 100 turns, each reply refreshing a query that names
    // it every 5 seconds, shown by a host whose tool records the replies that
    // ask.
    Future<List<int>> openHistory(WidgetTester tester) async {
      final replies = <int>[];
      final tool = AgentTool(
        name: 'list',
        description: 'Lists',
        run: (arguments) async {
          replies.add((arguments['reply']! as num).toInt());
          return '[]';
        },
      );
      final host = AIUIHost(renderers: [OpenUIRenderer()], tools: [tool], readOnlyTools: {'list'}, send: (_) async {});
      addTearDown(host.dispose);
      final messages = <AIMessage>[
        for (var i = 0; i < 100; i++) ...[
          AIMessage(id: 'u$i', role: MessageRole.user, text: 'Question $i'),
          AIMessage(
            id: 'r$i',
            role: MessageRole.assistant,
            text: 'Here is the list.',
            uiDocument: AIUIDocument(
              format: AIUIFormat.openUI,
              content: 'q = Query("list", {"reply": $i}, [], 5)\nroot = Card([CardHeader("Reply $i")])',
            ),
          ),
        ],
      ];
      host.receive(messages);
      // The newest message first, at the bottom, as a conversation lists them.
      final newestFirst = messages.reversed.toList();
      await tester.pumpWidget(
        testApp(
          SizedBox(
            height: 600,
            child: ListView.builder(
              reverse: true,
              itemCount: newestFirst.length,
              itemBuilder: (context, index) {
                final message = newestFirst[index];
                final document = message.uiDocument;
                if (document == null) return SizedBox(height: 48, child: Text(message.text));
                return AIUIView(host: host, document: document, messageId: message.id);
              },
            ),
          ),
        ),
      );
      // The conversation opens at its end once its turns are laid out.
      await tester.pumpAndSettle();
      await tester.pump(const Duration(seconds: 1));
      return replies;
    }

    // The replies whose view is in the tree, on screen or about to be.
    Set<int> built() => {
      for (var i = 0; i < 100; i++)
        if (find.text('Reply $i', skipOffstage: false).evaluate().isNotEmpty) i,
    };

    testWidgets('only the replies that show run their queries when it opens', (tester) async {
      final replies = await openHistory(tester);

      expect(built(), hasLength(lessThan(10)));
      expect(built(), contains(99));
      expect(replies.toSet(), built());
      expect(replies, hasLength(built().length));
    });

    testWidgets('only the replies that show refresh their queries', (tester) async {
      final replies = await openHistory(tester);
      final shown = built();
      replies.clear();
      await tester.pump(const Duration(seconds: 21));

      expect(replies.toSet(), shown);
      expect(replies, hasLength(shown.length * 4));
    });

    testWidgets('a reply scrolled into view runs its queries, and one scrolled away stops', (tester) async {
      final replies = await openHistory(tester);
      final atEnd = built();
      replies.clear();

      final list = find.byType(Scrollable).first;
      final position = tester.state<ScrollableState>(list).position;
      // The list is reversed, so its first turns are at its far end, whose
      // extent grows as the turns before it are laid out.
      for (var i = 0; i < 100 && find.text('Reply 0', skipOffstage: false).evaluate().isEmpty; i++) {
        position.jumpTo(position.maxScrollExtent);
        await tester.pump();
      }
      position.jumpTo(position.maxScrollExtent);
      await tester.pumpAndSettle();
      await tester.pump(const Duration(seconds: 1));
      final atStart = built();
      expect(atStart, contains(0));
      expect(atStart.intersection(atEnd), isEmpty);
      expect(replies.toSet(), atStart);

      replies.clear();
      await tester.pump(const Duration(seconds: 20));
      expect(replies.toSet(), atStart);
    });

    testWidgets('only the replies that show run their queries again once the app is back', (tester) async {
      tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
      final replies = await openHistory(tester);
      final shown = built();
      replies.clear();

      // The states an app goes through to the background and back.
      void moveTo(List<AppLifecycleState> states) => states.forEach(tester.binding.handleAppLifecycleStateChanged);
      moveTo(const [AppLifecycleState.inactive, AppLifecycleState.hidden, AppLifecycleState.paused]);
      await tester.pump(const Duration(seconds: 30));
      expect(replies, isEmpty);

      moveTo(const [AppLifecycleState.hidden, AppLifecycleState.inactive, AppLifecycleState.resumed]);
      await tester.pump(const Duration(seconds: 6));
      expect(replies.toSet(), shown);
      expect(replies, hasLength(shown.length));
    });
  });
}

// Dutch, for the label of a control without one; every other string is English.
final class _Dutch extends DefaultOpenUITranslations {
  const _Dutch();

  @override
  String get uiActionUntitled => 'Doorgaan';
}
