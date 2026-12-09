import 'dart:async';
import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_a2ui/stream_agents_a2ui.dart';
import 'package:stream_agents_ui/stream_agents_ui.dart';

// The message that creates surface [surfaceId] with [components] and [data].
String surfaceMessage(
  List<Map<String, Object?>> components, {
  String surfaceId = 's',
  Map<String, Object?> data = const {},
  bool sendDataModel = false,
}) {
  return jsonEncode({
    'version': '1.0',
    'createSurface': {
      'surfaceId': surfaceId,
      'catalogId': A2UIRenderer.defaultCatalogId,
      'dataModel': data,
      if (sendDataModel) 'sendDataModel': true,
      if (components.isNotEmpty) 'components': components,
    },
  });
}

// The message that adds [components] to surface [surfaceId].
String componentsMessage(List<Map<String, Object?>> components, {String surfaceId = 's'}) {
  return jsonEncode({
    'version': '1.0',
    'updateComponents': {'surfaceId': surfaceId, 'components': components},
  });
}

// The message that deletes surface [surfaceId].
String deleteMessage({String surfaceId = 's'}) {
  return jsonEncode({
    'version': '1.0',
    'deleteSurface': {'surfaceId': surfaceId},
  });
}

// A reply's A2UI document of [messages], one per line.
AIUIDocument a2uiDocument(List<String> messages, {bool isStreaming = false}) {
  return AIUIDocument(format: AIUIFormat.a2ui, version: '1.0', isStreaming: isStreaming, content: messages.join('\n'));
}

// A button `go` saying [text], whose action names [event].
List<Map<String, Object?>> buttonSaying(
  String text, {
  String event = 'book',
  Map<String, Object?> context = const {},
  String? userMessage,
}) {
  return [
    {
      'id': 'root',
      'component': 'Button',
      'child': 'label',
      'action': {
        'event': {'name': event, 'context': context, 'userMessage': ?userMessage},
      },
    },
    {'id': 'label', 'component': 'Text', 'text': text},
  ];
}

// An agent's reply whose UI is [uiDocument].
final class TestReply {
  TestReply(this.id, this.uiDocument);

  final String id;

  final AIUIDocument? uiDocument;
}

// What one of the app's tools answered: an output, or why it failed.
sealed class TestToolResult {
  const TestToolResult();
}

// A tool that answered [output].
final class TestToolCompleted extends TestToolResult {
  const TestToolCompleted(this.output);

  final Object? output;
}

// A tool that failed, saying [reason].
final class TestToolFailed extends TestToolResult {
  const TestToolFailed(this.reason);

  final String reason;
}

// One of the app's tools, as a [TestHost] runs it.
abstract class TestHostTool {
  AIUIToolDefinition get definition;

  Future<TestToolResult> run(Map<String, Object?> arguments);
}

// One of the app's tools, which records the arguments of each run. One that
// [holds] answers only when the test completes [pending].
final class TestTool implements TestHostTool {
  TestTool(this.name, {this.isReadOnly = true, this.output, this.holds = false});

  final String name;
  final bool isReadOnly;
  final Object? output;
  final bool holds;
  final runs = <Map<String, Object?>>[];
  Completer<TestToolResult>? pending;

  @override
  AIUIToolDefinition get definition =>
      AIUIToolDefinition(name: name, description: 'A test tool', isReadOnly: isReadOnly);

  @override
  Future<TestToolResult> run(Map<String, Object?> arguments) {
    runs.add(arguments);
    if (holds) return (pending = Completer()).future;
    return Future.value(TestToolCompleted(output));
  }
}

// A conversation's host with one A2UI [renderer], as the SDK's `AIUIHost`
// behaves: actions are sent in order, a tool that isn't read-only runs only
// when the person asks, a link opens only when [canOpen] lets it, and each
// reply's widget is asked of the engine once per document.
final class TestHost implements AIUIHosting {
  TestHost({
    required this.renderer,
    this.components = const [],
    List<TestHostTool> tools = const [],
    required this._send,
    void Function(Uri url)? open,
  }) : _tools = {for (final tool in tools.reversed) tool.definition.name: tool},
       _open = open ?? ((_) {});

  final A2UIRenderer renderer;

  @override
  final List<AIUIComponent<Object?>> components;

  final Map<String, TestHostTool> _tools;
  final Future<void> Function(AIUIAction action) _send;
  final void Function(Uri url) _open;
  final _states = <String, Object?>{};
  final _received = <String, AIUIDocument>{};
  final _built = <String, (AIUIDocument, Widget?)>{};
  Future<void> _lastSend = Future<void>.value();
  AIUIEngine? _engine;
  bool _isDisposed = false;

  AIUIEngine get _engineOrNew => _engine ??= renderer.createEngine(this);

  @override
  AIUIComponent<Object?>? component(String name) {
    for (final component in components) {
      if (component.name == name) return component;
    }
    return null;
  }

  @override
  Future<void> send(AIUIAction action) {
    if (_isDisposed) return Future<void>.value();
    final sent = _lastSend.then((_) => _send(action));
    _lastSend = sent.then<void>((_) {}, onError: (Object error, StackTrace stack) {});
    return sent;
  }

  @override
  Future<Object?> runTool(String name, {Map<String, Object?> arguments = const {}, bool userInitiated = false}) async {
    if (_isDisposed) throw AIUIToolException("Can't run $name: the host was disposed");
    final tool = _tools[name];
    if (tool == null) throw AIUIToolException('No tool named $name');
    if (!userInitiated && !tool.definition.isReadOnly) {
      throw AIUIToolException("$name isn't read-only, so it runs only when the person asks for it");
    }
    final TestToolResult result;
    try {
      result = await tool.run(Map.unmodifiable(arguments));
    } on Object catch (error, stack) {
      FlutterError.reportError(FlutterErrorDetails(exception: error, stack: stack, library: 'a2ui test host'));
      throw AIUIToolException('$name failed');
    }
    return switch (result) {
      TestToolCompleted(:final output) => output,
      TestToolFailed(:final reason) => throw AIUIToolException(reason),
    };
  }

  @override
  bool canOpen(Uri url) {
    final scheme = url.scheme.toLowerCase();
    return scheme == 'mailto' || ((scheme == 'http' || scheme == 'https') && url.host.isNotEmpty);
  }

  @override
  void open(Uri url) {
    if (canOpen(url)) _open(url);
  }

  @override
  Object? state(String messageId) => _states[messageId];

  @override
  void setState(String messageId, Object? state) {
    if (state == null) {
      _states.remove(messageId);
    } else {
      _states[messageId] = state;
    }
  }

  // Passes the UI of [replies] to the engine, and tells it about the replies
  // that are gone, as the SDK's host does.
  void receive(List<TestReply> replies) {
    if (_isDisposed) return;
    final documents = [
      for (final reply in replies)
        if (reply.uiDocument case final document?) (reply.id, document),
    ];
    final current = {for (final (id, _) in documents) id};
    for (final MapEntry(key: messageId, value: document) in _received.entries.toList()) {
      if (current.contains(messageId)) continue;
      _received.remove(messageId);
      _built.remove(messageId);
      _states.remove(messageId);
      if (_reads(document)) _engineOrNew.remove(messageId);
    }
    for (final (messageId, document) in documents) {
      final previous = _received[messageId];
      if (previous == document) continue;
      _received[messageId] = document;
      if (previous != null && _reads(previous) && !_reads(document)) _engineOrNew.remove(messageId);
      if (_reads(document)) _engineOrNew.receive(document, messageId);
    }
  }

  // The widget of the reply [messageId]'s [document], asked of the engine
  // once per document.
  Widget? view(AIUIDocument document, String messageId) {
    if (_isDisposed) return null;
    if (_built[messageId] case (final built, final content) when built == document) return content;
    final content = _reads(document) ? _engineOrNew.view(document, messageId) : null;
    _built[messageId] = (document, content);
    return content;
  }

  void dispose() {
    _isDisposed = true;
    _engine?.dispose();
    _engine = null;
    _built.clear();
  }

  bool _reads(AIUIDocument document) => renderer.format == document.format && renderer.supports(document.version);
}

// One reply's UI through a [TestHost], as the SDK's `AIUIView` shows it.
class TestReplyView extends StatelessWidget {
  TestReplyView({super.key, required TestHost host, required AIUIDocument document, required String messageId})
    : _content = host.view(document, messageId);

  final Widget? _content;

  // Whether the reply shows UI instead of its text.
  bool get canShow => _content != null;

  @override
  Widget build(BuildContext context) {
    final content = _content;
    if (content == null) return const SizedBox.shrink();
    return Align(alignment: AlignmentDirectional.topStart, heightFactor: 1, child: content);
  }
}

// What a conversation's host got from the replies' UI.
final class ReplyHarness {
  ReplyHarness(this.host);

  final TestHost host;
  final actions = <AIUIAction>[];
  final links = <Uri>[];
  final errors = <(A2UIError, String)>[];
}

// Shows [replies] through a host with [renderer]'s format, the way a
// conversation shows them: each with a [TestReplyView] built while the screen
// builds. Without [renderer], errors go to the harness. The host is disposed
// when the test ends.
Future<ReplyHarness> pumpReplies(
  WidgetTester tester,
  List<TestReply> replies, {
  A2UIRenderer Function(A2UIErrorHandler onError)? renderer,
  List<TestHostTool> tools = const [],
  List<AIUIComponent<Object?>> components = const [],
}) async {
  late final ReplyHarness harness;
  void onError(A2UIError error, String messageId) => harness.errors.add((error, messageId));
  final host = TestHost(
    renderer: renderer?.call(onError) ?? A2UIRenderer(onError: onError),
    tools: tools,
    components: components,
    send: (action) async => harness.actions.add(action),
    open: (url) => harness.links.add(url),
  );
  harness = ReplyHarness(host);
  addTearDown(host.dispose);
  await showReplies(tester, harness, replies);
  return harness;
}

// Shows [replies] again in [harness], as a conversation does when they
// change.
Future<void> showReplies(WidgetTester tester, ReplyHarness harness, List<TestReply> replies) async {
  await tester.pumpWidget(
    MaterialApp(
      home: Material(
        child: SingleChildScrollView(
          child: Builder(
            builder: (context) {
              harness.host.receive(replies);
              return Column(
                children: [
                  for (final reply in replies)
                    if (reply.uiDocument case final document?)
                      Builder(
                        builder: (context) {
                          final view = TestReplyView(host: harness.host, document: document, messageId: reply.id);
                          if (!view.canShow) return Text('text of ${reply.id}');
                          return view;
                        },
                      ),
                ],
              );
            },
          ),
        ),
      ),
    ),
  );
  await tester.pump();
}
