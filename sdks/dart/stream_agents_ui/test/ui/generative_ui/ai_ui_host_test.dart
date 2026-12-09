import 'dart:async';

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_ui/src/ui/generative_ui/openable_link.dart';
import 'package:stream_agents_ui/stream_agents_ui.dart';

// An engine that draws a document's text and records what the host gave it.
class _Engine extends AIUIEngine {
  _Engine({required this.showsNothing});

  final bool showsNothing;
  final received = <(String, AIUIDocument)>[];
  final removed = <String>[];
  final asked = <String>[];
  var disposed = false;

  @override
  void receive(AIUIDocument document, String messageId) => received.add((messageId, document));

  @override
  void remove(String messageId) => removed.add(messageId);

  @override
  Widget? view(AIUIDocument document, String messageId) {
    asked.add(messageId);
    return showsNothing ? null : Text(document.text ?? '');
  }

  @override
  void dispose() => disposed = true;
}

class _Renderer extends AIUIRenderer {
  _Renderer(this.format, {this.versions, this.showsNothing = false});

  @override
  final AIUIFormat format;
  final Set<String?>? versions;
  final bool showsNothing;
  final engines = <_Engine>[];

  @override
  bool supports(String? version) => versions == null || versions!.contains(version);

  @override
  Map<String, Object?> capabilities(
    List<AIUIComponent<Object?>> components,
    List<AIUIToolDefinition> tools,
  ) => {
    'components': [for (final component in components) component.name],
    'tools': [for (final tool in tools) tool.toJson()],
  };

  @override
  AIUIEngine createEngine(AIUIHosting host) {
    final engine = _Engine(showsNothing: showsNothing);
    engines.add(engine);
    return engine;
  }
}

// A renderer whose UI runs none of the app's tools, so it lists none.
class _ToolessRenderer extends AIUIRenderer {
  @override
  AIUIFormat get format => AIUIFormat.a2ui;

  @override
  Map<String, Object?> capabilities(
    List<AIUIComponent<Object?>> components,
    List<AIUIToolDefinition> tools,
  ) => {'components': components.length};

  @override
  AIUIEngine createEngine(AIUIHosting host) => _Engine(showsNothing: false);
}

class _PlaceCard extends AIUIComponent<String> {
  const _PlaceCard();

  @override
  AIUIComponentDefinition get definition =>
      const AIUIComponentDefinition(name: 'place_card', description: 'A place.');

  @override
  String readArguments(AIUIArguments arguments) => arguments.string('title');

  @override
  Widget build(BuildContext context, String arguments, AIUIComponentContext ui) => Text(arguments);
}

AgentTool _tool(
  String name, {
  List<String>? ran,
  Future<String> Function(Map<String, Object?>)? run,
}) => AgentTool(
  name: name,
  description: 'The $name.',
  parameters: const {'type': 'object'},
  run: (arguments) async {
    ran?.add(name);
    return run == null ? '{}' : run(arguments);
  },
);

AIUIDocument _document(String text, {AIUIFormat format = AIUIFormat.openUI, String? version}) =>
    AIUIDocument(format: format, version: version, content: text);

AIMessage _reply(String id, AIUIDocument? document, {MessageRole role = MessageRole.assistant}) =>
    AIMessage(id: id, role: role, text: '', uiDocument: document);

Future<void> _ignore(AIUIAction action) async {}

bool _shows(AIUIHost host, AIUIDocument document, String messageId) =>
    AIUIView(host: host, document: document, messageId: messageId).canShow;

Matcher _fails(String message) =>
    throwsA(isA<AIUIToolException>().having((error) => error.message, 'message', message));

void main() {
  group('AIUIHost', () {
    test("the first renderer that reads a document's format and version shows it", () {
      final old = _Renderer(AIUIFormat.openUI, versions: {'0.4'});
      final current = _Renderer(AIUIFormat.openUI);
      final a2ui = _Renderer(AIUIFormat.a2ui);
      final host = AIUIHost(renderers: [old, current, a2ui], send: _ignore);

      expect(_shows(host, _document('x', version: '1.0'), 'm1'), isTrue);
      expect(_shows(host, _document('x', format: AIUIFormat.a2ui), 'm2'), isTrue);
      expect(_shows(host, _document('x', version: '0.4'), 'm3'), isTrue);

      expect(old.engines.single.asked, ['m3']);
      expect(current.engines.single.asked, ['m1']);
      expect(a2ui.engines.single.asked, ['m2']);
    });

    test("a document no renderer reads, or one whose renderer shows nothing, shows the reply's "
        'text', () {
      final host = AIUIHost(
        renderers: [_Renderer(AIUIFormat.openUI, showsNothing: true)],
        send: _ignore,
      );

      expect(host.canShow(_document('x', format: const AIUIFormat('acme'))), isFalse);
      expect(_shows(host, _document('x', format: const AIUIFormat('acme')), 'm1'), isFalse);
      expect(host.canShow(_document('x')), isTrue);
      expect(_shows(host, _document('x'), 'm1'), isFalse);
    });

    test('each renderer gets one engine, made the first time it is needed and kept', () {
      final renderer = _Renderer(AIUIFormat.openUI);
      final host = AIUIHost(renderers: [renderer], send: _ignore);

      expect(renderer.engines, isEmpty);
      _shows(host, _document('a'), 'm1');
      host.receive([_reply('m2', _document('b'))]);
      _shows(host, _document('c'), 'm3');

      expect(renderer.engines, hasLength(1));
    });

    test('the engine is asked once per document', () {
      final renderer = _Renderer(AIUIFormat.openUI);
      final host = AIUIHost(renderers: [renderer], send: _ignore);

      _shows(host, _document('a'), 'm1');
      _shows(host, _document('a'), 'm1');
      _shows(host, _document('b'), 'm1');

      expect(renderer.engines.single.asked, ['m1', 'm1']);
    });

    test("engines receive every reply's document oldest first, and again only when it changes", () {
      final renderer = _Renderer(AIUIFormat.openUI);
      final host = AIUIHost(renderers: [renderer], send: _ignore);
      final question = _reply('q1', _document('from the person'), role: MessageRole.user);

      host.receive([
        question,
        _reply('m1', _document('a')),
        _reply('m2', null),
        _reply('m3', _document('b')),
      ]);
      host.receive([question, _reply('m1', _document('a')), _reply('m3', _document('b2'))]);

      expect(renderer.engines.single.received, [
        ('m1', _document('a')),
        ('m3', _document('b')),
        ('m3', _document('b2')),
      ]);
    });

    test('a reply that leaves the conversation, or whose UI does, is forgotten', () {
      final renderer = _Renderer(AIUIFormat.openUI);
      final host = AIUIHost(renderers: [renderer], send: _ignore);
      host.receive([
        _reply('m1', _document('a')),
        _reply('m2', _document('b')),
        _reply('m3', _document('c')),
      ]);
      host.setState('m1', {'name': 'Ana'});

      host.receive([_reply('m2', null), _reply('m3', _document('c'))]);
      host.receive([_reply('m1', _document('a')), _reply('m3', _document('c'))]);

      final engine = renderer.engines.single;
      expect(engine.removed, ['m1', 'm2']);
      expect(host.state('m1'), isNull);
      expect([for (final (id, _) in engine.received) id], ['m1', 'm2', 'm3', 'm1']);
    });

    test('an engine that throws is reported, and the reply shows its text', () {
      final errors = <FlutterErrorDetails>[];
      final previous = FlutterError.onError;
      FlutterError.onError = errors.add;
      addTearDown(() => FlutterError.onError = previous);
      final host = AIUIHost(renderers: [_ThrowingRenderer()], send: _ignore);

      host.receive([_reply('m1', _document('a'))]);

      expect(_shows(host, _document('a'), 'm1'), isFalse);
      expect(
        [for (final error in errors) '${error.exception}'],
        ['Bad state: receive', 'Bad state: view'],
      );
    });

    test('the host keeps its own copy of the renderers and components', () {
      final renderers = <AIUIRenderer>[_Renderer(AIUIFormat.openUI)];
      final components = <AIUIComponent<Object?>>[const _PlaceCard()];
      final host = AIUIHost(renderers: renderers, components: components, send: _ignore);

      renderers.clear();
      components.clear();

      expect(host.canShow(_document('x')), isTrue);
      expect(host.component('place_card'), isNotNull);
    });

    test('a tool that throws fails with its reason, and one that answers in words gives its '
        'words', () async {
      final host = AIUIHost(
        renderers: const [],
        tools: [
          _tool('contacts', run: (_) => throw Exception('No access')),
          _tool('silent', run: (_) => throw Exception()),
          _tool('state', run: (_) => throw StateError('Signed out')),
          _tool('status', run: (_) async => 'ok'),
          _tool('nothing', run: (_) async => ''),
        ],
        send: _ignore,
      );

      await expectLater(host.runTool('contacts', userInitiated: true), _fails('No access'));
      await expectLater(host.runTool('silent', userInitiated: true), _fails('silent failed'));
      await expectLater(host.runTool('state', userInitiated: true), _fails('Signed out'));
      expect(await host.runTool('status', userInitiated: true), 'ok');
      expect(await host.runTool('nothing', userInitiated: true), isNull);
    });

    test("a reply's state is kept while the host is", () {
      final host = AIUIHost(renderers: const [], send: _ignore);

      host.setState('m1', {'name': 'Ana'});

      expect(host.state('m1'), {'name': 'Ana'});
      expect(host.state('m2'), isNull);
      host.setState('m1', null);
      expect(host.state('m1'), isNull);
    });

    test('actions go where the app sends them, in order, also after one fails', () async {
      final errors = <FlutterErrorDetails>[];
      final previous = FlutterError.onError;
      FlutterError.onError = errors.add;
      addTearDown(() => FlutterError.onError = previous);
      final sent = <String>[];
      final first = Completer<void>();
      final host = AIUIHost(
        renderers: const [],
        send: (action) async {
          if (action.name == 'first') await first.future;
          if (action.name == 'fails') throw StateError('offline');
          sent.add(action.name);
        },
      );
      AIUIAction action(String name) =>
          AIUIAction(messageId: 'm1', format: AIUIFormat.openUI, name: name, label: name);

      final sending = [
        host.send(action('first')),
        host.send(action('fails')).then<void>((_) {}, onError: (Object _) {}),
        host.send(action('third')),
      ];
      await pumpEventQueue();
      expect(sent, isEmpty);
      first.complete();
      await Future.wait(sending);

      expect(sent, ['first', 'third']);
      expect([for (final error in errors) '${error.exception}'], ['Bad state: offline']);
    });

    test("tools run on the device with the arguments a reply's UI gives them", () async {
      final calls = <Map<String, Object?>>[];
      final host = AIUIHost(
        renderers: const [],
        tools: [
          _tool(
            'calendar',
            run: (arguments) async {
              calls.add(arguments);
              return '{"events":["Lunch"]}';
            },
          ),
          _tool('location', run: (_) => throw StateError('Location not shared')),
        ],
        readOnlyTools: {'calendar'},
        send: _ignore,
      );

      final output = await host.runTool('calendar', arguments: {'day': '2026-11-14'});

      expect(output, {
        'events': ['Lunch'],
      });
      expect(calls.single, {'day': '2026-11-14'});
      await expectLater(
        host.runTool('location', userInitiated: true),
        _fails('Location not shared'),
      );
      await expectLater(host.runTool('weather'), _fails('No tool named weather'));
    });

    test(
      'a read-only tool runs whenever the UI asks, any other only when the person asks',
      () async {
        final ran = <String>[];
        final host = AIUIHost(
          renderers: const [],
          tools: [
            _tool('calendar', ran: ran),
            _tool('book', ran: ran),
          ],
          readOnlyTools: {'calendar'},
          send: _ignore,
        );

        expect(await host.runTool('calendar'), <String, Object?>{});
        await expectLater(
          host.runTool('book'),
          _fails("book isn't read-only, so it runs only when the person asks for it"),
        );
        expect(ran, ['calendar']);

        expect(await host.runTool('book', userInitiated: true), <String, Object?>{});
        expect(ran, ['calendar', 'book']);
      },
    );

    test('web and email links open, unless the app picks other schemes', () {
      final host = AIUIHost(renderers: const [], send: _ignore);
      final httpsOnly = AIUIHost(renderers: const [], linkSchemes: {'HTTPS'}, send: _ignore);
      bool canOpen(AIUIHost host, String url) => host.canOpen(Uri.parse(url));

      expect(canOpen(host, 'https://en.wikipedia.org/wiki/Ohrid'), isTrue);
      expect(canOpen(host, 'HTTPS://example.com'), isTrue);
      expect(canOpen(host, 'http://example.com'), isTrue);
      expect(canOpen(host, 'mailto:ana@example.com'), isTrue);
      expect(canOpen(host, 'javascript:alert(1)'), isFalse);
      expect(canOpen(host, 'intent://scan/#Intent;scheme=zxing;end'), isFalse);
      expect(canOpen(host, 'file:///sdcard/secret.txt'), isFalse);
      expect(canOpen(host, 'https:example.com'), isFalse);
      expect(canOpen(host, 'https:///path'), isFalse);
      expect(canOpen(host, 'https://:443/path'), isFalse);
      expect(canOpen(host, 'https://ana@:443'), isFalse);
      expect(canOpen(host, 'https://example.com:8443/path'), isTrue);
      expect(canOpen(host, 'https://[::1]:8443/'), isTrue);
      expect(canOpen(host, 'https://exa mple.com'), isFalse);
      expect(canOpen(host, '/relative'), isFalse);
      expect(canOpen(httpsOnly, 'https://example.com'), isTrue);
      expect(canOpen(httpsOnly, 'http://example.com'), isFalse);
      expect(canOpen(httpsOnly, 'mailto:ana@example.com'), isFalse);
      expect(isOpenableLink(Uri.parse('https://example.com')), isTrue);
      expect(isOpenableLink(Uri.parse('tel:+15551234')), isFalse);
      expect(isOpenableLink(Uri.parse('tel:+15551234'), schemes: {'tel'}), isTrue);
    });

    test("the app's open takes only the links the host lets open", () {
      final routed = <Uri>[];
      final host = AIUIHost(renderers: const [], open: routed.add, send: _ignore);
      final context = AIUIComponentContext(
        messageId: 'm1',
        isStreaming: false,
        host: host,
        emit: (_, _, _) async {},
      );

      host.open(Uri.parse('https://example.com/menu'));
      host.open(Uri.parse('javascript:alert(1)'));
      expect(context.openUrl(Uri.parse('https://example.com/map')), isTrue);
      expect(context.openUrl(Uri.parse('file:///etc/passwd')), isFalse);

      expect(routed, [Uri.parse('https://example.com/menu'), Uri.parse('https://example.com/map')]);
    });

    test("capabilities name each format with what its renderer adds, and the app's components", () {
      final host = AIUIHost(
        renderers: [_Renderer(AIUIFormat.openUI), _ToolessRenderer()],
        components: const [_PlaceCard()],
        tools: [_tool('weather'), _tool('contacts'), _tool('weather')],
        readOnlyTools: {'weather'},
        send: _ignore,
      );

      expect(host.capabilities, {
        'v': 1,
        'renderers': [
          // The renderer gets the host's tools, each once, by name, with their definitions.
          {
            'components': ['place_card'],
            'tools': [
              {
                'name': 'contacts',
                'description': 'The contacts.',
                'inputSchema': {'type': 'object'},
                'annotations': {'readOnlyHint': false},
              },
              {
                'name': 'weather',
                'description': 'The weather.',
                'inputSchema': {'type': 'object'},
                'annotations': {'readOnlyHint': true},
              },
            ],
            'format': 'openui',
          },
          {'components': 1, 'format': 'a2ui'},
        ],
        'components': [const _PlaceCard().definition.toJson()],
      });
      expect(host.component('place_card'), isNotNull);
      expect(host.component('map'), isNull);
    });

    test(
      'a disposed host frees its engines and saved state, and draws, sends and runs nothing',
      () async {
        final renderer = _Renderer(AIUIFormat.openUI);
        final sent = <AIUIAction>[];
        final host = AIUIHost(
          renderers: [renderer],
          tools: [_tool('calendar')],
          readOnlyTools: {'calendar'},
          send: (action) async => sent.add(action),
        );
        host.receive([_reply('m1', _document('a'))]);
        host.setState('m1', {'name': 'Ana'});

        host.dispose();

        expect(host.state('m1'), isNull);
        expect(renderer.engines.single.disposed, isTrue);
        expect(_shows(host, _document('a'), 'm1'), isFalse);
        await host.send(
          const AIUIAction(messageId: 'm1', format: AIUIFormat.openUI, name: 'x', label: 'x'),
        );
        expect(sent, isEmpty);
        await expectLater(host.runTool('calendar'), throwsA(isA<AIUIToolException>()));
      },
    );
  });

  group('AIUIComponentDefinition', () {
    test('of two parameters of one name keeps the first, as Kotlin does', () {
      const definition = AIUIComponentDefinition(
        name: 'place_card',
        description: 'A place.',
        parameters: [
          AIUIParameter.required('title', AIUIParameterType.string, description: 'First'),
          AIUIParameter.optional('rating', AIUIParameterType.number),
          AIUIParameter.optional('title', AIUIParameterType.integer, description: 'Second'),
        ],
      );

      expect(definition.parametersSchema, {
        'type': 'object',
        'properties': {
          'title': {'type': 'string', 'description': 'First'},
          'rating': {'type': 'number'},
        },
        'required': ['title'],
        'x-order': ['title', 'rating'],
      });
    });
  });
}

class _ThrowingRenderer extends AIUIRenderer {
  @override
  AIUIFormat get format => AIUIFormat.openUI;

  @override
  AIUIEngine createEngine(AIUIHosting host) => _ThrowingEngine();
}

class _ThrowingEngine extends AIUIEngine {
  @override
  void receive(AIUIDocument document, String messageId) => throw StateError('receive');

  @override
  Widget? view(AIUIDocument document, String messageId) => throw StateError('view');
}
