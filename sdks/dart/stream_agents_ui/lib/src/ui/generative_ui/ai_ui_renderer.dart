import 'package:flutter/widgets.dart';
import 'package:stream_agents_ui/src/chat/chat.dart';

import 'ai_ui_component.dart';
import 'ai_ui_host.dart';
import 'ai_ui_tool_definition.dart';

/// Draws the generated UI of one [format], such as OpenUI or A2UI, in an agent's replies.
///
/// A renderer is a description; the [AIUIEngine] it creates for an [AIUIHost] holds the state of
/// the replies it draws.
abstract class AIUIRenderer {
  /// Creates an [AIUIRenderer].
  const AIUIRenderer();

  /// The format this renderer reads.
  AIUIFormat get format;

  /// Whether this renderer reads a document of [version]. Every version by default.
  bool supports(String? version) => true;

  /// What this renderer tells the agent it can draw, given the app's [components] and [tools],
  /// sent in [AIUIHost.capabilities] under its format. Nothing by default.
  Map<String, Object?> capabilities(
    List<AIUIComponent<Object?>> components,
    List<AIUIToolDefinition> tools,
  ) => const {};

  /// Creates the engine that draws this renderer's replies for [host].
  AIUIEngine createEngine(AIUIHosting host);
}

/// The state of one renderer's replies, made by [AIUIRenderer.createEngine].
abstract class AIUIEngine {
  /// Creates an [AIUIEngine].
  AIUIEngine();

  /// A reply's [document] arrived or changed.
  void receive(AIUIDocument document, String messageId) {}

  /// The reply [messageId] is gone, or another renderer reads it now.
  void remove(String messageId) {}

  /// The widget of a reply's [document], or `null` to show the reply's text instead.
  Widget? view(AIUIDocument document, String messageId);

  /// Frees what the engine holds, such as controllers and media players.
  void dispose() {}
}
