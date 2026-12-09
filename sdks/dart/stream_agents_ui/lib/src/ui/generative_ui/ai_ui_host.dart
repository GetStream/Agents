import 'package:flutter/widgets.dart';
import 'package:stream_agents_core/stream_agents_core.dart';
import 'package:stream_agents_ui/src/chat/chat.dart';

import 'ai_ui_component.dart';
import 'ai_ui_renderer.dart';

/// Sends what the person did in a reply's UI to the agent, as their next message.
typedef AIUIActionSender = Future<void> Function(AIUIAction action);

/// Opens a link from a reply's UI.
typedef AIUILinkOpener = void Function(Uri url);

/// What a renderer and an app's components reach of the [AIUIHost] drawing a reply.
///
/// Renderers depend on this interface, so their tests can run on a small host of their own.
abstract interface class AIUIHosting {
  /// The app's views the agent can place.
  List<AIUIComponent<Object?>> get components;

  /// The app's component the agent places by [name], or `null` when there is none.
  AIUIComponent<Object?>? component(String name);

  /// Sends [action] to the agent as the person's next message. Actions are sent in order.
  Future<void> send(AIUIAction action);

  /// Runs one of the app's tools on this device and returns what it said, decoded from JSON when
  /// it is JSON.
  ///
  /// A tool that is not read-only runs only when [userInitiated] is true.
  ///
  /// Throws an [AIUIToolException] when there is no such tool, it may not run, or it fails.
  Future<Object?> runTool(
    String name, {
    Map<String, Object?> arguments = const {},
    bool userInitiated = false,
  });

  /// Whether a reply's UI may open [url]: a link of one of the host's link schemes, with a host
  /// of its own when it is a web link.
  bool canOpen(Uri url);

  /// Opens [url] from a reply's UI, when [canOpen] lets it.
  void open(Uri url);

  /// The state a reply's UI was left in, such as a form's values, kept while the host is.
  Object? state(String messageId);

  /// Keeps [state] for the reply [messageId]; `null` forgets it.
  void setState(String messageId, Object? state);
}

/// Draws the generated UI of an agent's replies with its [renderers], and sends what the person
/// does in it back to the agent.
///
/// Pass one to `AgentSessionView(ui:)`. It holds each reply's state, so it lives as long as the
/// conversation's screen, and [dispose] frees it.
final class AIUIHost implements AIUIHosting {
  /// Creates an [AIUIHost].
  ///
  /// [renderers] are asked in order. [tools] are the app's tools a reply's UI can run; only those
  /// [readOnlyTools] names run without the person asking. [linkSchemes] are the kinds of link a
  /// reply's UI may open, web and email links by default. [open] opens them, by default in another
  /// app. [send] sends what the person did to the agent.
  AIUIHost({
    required List<AIUIRenderer> renderers,
    List<AIUIComponent<Object?>> components = const [],
    List<AgentTool> tools = const [],
    Set<String> readOnlyTools = const {},
    Set<String> linkSchemes = defaultLinkSchemes,
    AIUILinkOpener? open,
    required AIUIActionSender send,
  }) : renderers = List.unmodifiable(renderers),
       components = List.unmodifiable(components) {
    throw UnimplementedError();
  }

  /// The link schemes a reply's UI opens by default: web and email links.
  static const defaultLinkSchemes = {'http', 'https', 'mailto'};

  /// The renderer of each format the agent writes, the first one listed asked first.
  final List<AIUIRenderer> renderers;

  @override
  final List<AIUIComponent<Object?>> components;

  @override
  AIUIComponent<Object?>? component(String name) => throw UnimplementedError();

  /// Whether one of the [renderers] reads [document]'s format and version.
  bool canShow(AIUIDocument document) => throw UnimplementedError();

  @override
  Future<void> send(AIUIAction action) => throw UnimplementedError();

  @override
  Future<Object?> runTool(
    String name, {
    Map<String, Object?> arguments = const {},
    bool userInitiated = false,
  }) => throw UnimplementedError();

  @override
  bool canOpen(Uri url) => throw UnimplementedError();

  @override
  void open(Uri url) => throw UnimplementedError();

  @override
  Object? state(String messageId) => throw UnimplementedError();

  @override
  void setState(String messageId, Object? state) => throw UnimplementedError();

  /// Passes the conversation's [messages] to the renderers, so each reply's engine knows its
  /// document and forgets the replies that are gone.
  void receive(List<AIMessage> messages) => throw UnimplementedError();

  /// What the app draws, for the agent's instructions:
  /// `{v: 1, renderers: [...], components: [...]}`.
  Map<String, Object?> get capabilities => throw UnimplementedError();

  /// Frees every engine. The host draws nothing afterwards.
  void dispose() => throw UnimplementedError();
}

/// Why [AIUIHosting.runTool] did not run a tool, or the tool failed.
final class AIUIToolException implements Exception {
  /// Creates an [AIUIToolException].
  const AIUIToolException(this.message);

  /// What went wrong.
  final String message;

  @override
  String toString() => 'AIUIToolException: $message';
}

/// The generated UI of one reply, drawn by the [AIUIHost]'s renderer for its format.
class AIUIView extends StatelessWidget {
  /// Creates an [AIUIView].
  const AIUIView({super.key, required this.host, required this.document, required this.messageId});

  /// The host that draws it.
  final AIUIHost host;

  /// The reply's generated UI.
  final AIUIDocument document;

  /// The reply's id.
  final String messageId;

  /// Whether the host draws something for the reply; when not, the reply's text shows instead.
  bool get canShow => throw UnimplementedError();

  @override
  Widget build(BuildContext context) => throw UnimplementedError();
}
