import 'package:stream_agents_voice/stream_agents_voice.dart';

/// A reply whose UI is the OpenUI [program], finished unless [isStreaming].
extension type UIMessage._(AIMessage _message) implements AIMessage {
  UIMessage(String id, String program, {bool isStreaming = false})
    : this._(
        AIMessage(
          id: id,
          role: MessageRole.assistant,
          text: '',
          isGenerating: isStreaming,
          uiDocument: AIUIDocument(
            format: AIUIFormat.openUI,
            isStreaming: isStreaming,
            content: program,
          ),
        ),
      );

  /// The reply's UI, which it always has.
  AIUIDocument get uiDocument => _message.uiDocument!;
}
