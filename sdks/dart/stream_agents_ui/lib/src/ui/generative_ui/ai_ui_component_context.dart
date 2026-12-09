import 'ai_ui_host.dart';

/// Sends what the person did in a component, as [AIUIComponentContext.emit] is given it.
typedef AIUIEventEmitter =
    Future<void> Function(String event, String label, Map<String, Object?> payload);

/// What an app's component placed in a reply knows of the reply, and how it answers the agent.
final class AIUIComponentContext {
  /// Creates an [AIUIComponentContext].
  const AIUIComponentContext({
    required this.messageId,
    required this.isStreaming,
    required this.host,
    required this._emit,
  });

  /// The id of the reply the component is in.
  final String messageId;

  /// Whether the agent is still writing the reply.
  final bool isStreaming;

  /// The host drawing the reply.
  final AIUIHosting host;

  final AIUIEventEmitter _emit;

  /// Sends [event], one of the component's events, to the agent as the person's next message,
  /// shown as [label].
  Future<void> emit(
    String event, {
    required String label,
    Map<String, Object?> payload = const {},
  }) => _emit(event, label, payload);

  /// Opens [url] with the host when [AIUIHosting.canOpen] lets it, and says whether it did.
  bool openUrl(Uri url) {
    if (!host.canOpen(url)) return false;
    host.open(url);
    return true;
  }

  @override
  String toString() => 'AIUIComponentContext(messageId: $messageId, isStreaming: $isStreaming)';
}
