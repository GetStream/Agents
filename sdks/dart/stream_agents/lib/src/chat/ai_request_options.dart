import 'package:flutter/foundation.dart';
import 'package:flutter/widgets.dart';
import 'package:stream_agents_core/stream_agents_core.dart';

import 'ai_message.dart';
import 'ai_message_parts.dart';

/// A photo or file queued in `ChatComposer` to be sent with the user's next message.
///
/// Decoupled from any native picker plugin so apps can supply attachments from `image_picker`,
/// `file_picker`, camera captures, or in-memory bytes.
@immutable
final class ComposerAttachment {
  /// Creates a [ComposerAttachment] backed by in-memory [bytes].
  const ComposerAttachment.fromBytes({
    required this.name,
    required Uint8List this.bytes,
    this.path = '',
    this.mimeType,
  }) : _readBytes = null;

  /// Creates a [ComposerAttachment] backed by a lazy [readBytes] loader (for example wrapping an
  /// `XFile.readAsBytes` call without forcing a `cross_file` dependency).
  const ComposerAttachment.fromLoader({
    required this.name,
    required Future<Uint8List> Function() this._readBytes,
    this.path = '',
    this.mimeType,
    this.bytes,
  });

  /// Display filename, e.g. `'photo.jpg'`.
  final String name;

  /// Optional platform file path.
  final String path;

  /// Optional MIME type, e.g. `'image/jpeg'`.
  final String? mimeType;

  /// Optional preloaded bytes for immediate thumbnail preview.
  final Uint8List? bytes;

  final Future<Uint8List> Function()? _readBytes;

  /// Reads the attachment bytes, returning [bytes] immediately if already in memory.
  Future<Uint8List> readAsBytes() async {
    if (bytes case final cached?) return cached;
    if (_readBytes case final loader?) return loader();
    return Uint8List(0);
  }

  /// Converts this queued attachment into an optimistic [AIMessageAttachment] for display while
  /// sending.
  AIMessageAttachment toMessageAttachment() =>
      AIMessageAttachment.image(bytes: bytes, name: name.isEmpty ? null : name, mimeType: mimeType);

  @override
  bool operator ==(Object other) =>
      identical(this, other) ||
      other is ComposerAttachment &&
          other.name == name &&
          other.path == path &&
          other.mimeType == mimeType &&
          listEquals(other.bytes, bytes) &&
          other._readBytes == _readBytes;

  @override
  int get hashCode =>
      Object.hash(name, path, mimeType, bytes == null ? null : Object.hashAll(bytes!), _readBytes);

  @override
  String toString() => 'ComposerAttachment(name: $name, path: $path, mimeType: $mimeType)';
}

/// Selectable mode or modifier chip displayed in `ChatComposer` (for example `"Think harder"`).
@immutable
final class ChatOption {
  /// Creates a [ChatOption].
  const ChatOption({required this.id, required this.text, this.description, this.icon});

  /// Stable option identifier inspected by request builders (e.g. `'think_harder'`).
  final String id;

  /// Short label shown on the chip and picker row.
  final String text;

  /// Optional subtitle explaining what the option does.
  final String? description;

  /// Optional leading icon shown on the chip and picker row.
  final IconData? icon;

  @override
  bool operator ==(Object other) =>
      identical(this, other) ||
      other is ChatOption &&
          other.id == id &&
          other.text == text &&
          other.description == description &&
          other.icon == icon;

  @override
  int get hashCode => Object.hash(id, text, description, icon);

  @override
  String toString() => 'ChatOption(id: $id, text: $text)';
}

/// Context passed to `AISessionController`'s `requestBuilder` when sending a prompt.
@immutable
final class AIRequestContext {
  /// Creates an [AIRequestContext].
  const AIRequestContext({
    required this.text,
    this.attachments = const [],
    this.chatOption,
    this.isRegenerate = false,
  });

  /// Message text being sent.
  final String text;

  /// Attachments included with the prompt.
  final List<ComposerAttachment> attachments;

  /// Selected [ChatOption] active when the user sent the message, if any.
  final ChatOption? chatOption;

  /// Whether this request was triggered by regenerating an earlier reply.
  final bool isRegenerate;
}

/// Per-request options forwarded to [Responses.create] when sending a message.
@immutable
final class AgentRequestOptions {
  /// Creates options for a single request.
  const AgentRequestOptions({
    this.maxOutputTokens,
    this.reasoningEffort,
    this.uiAction,
    this.audio,
  });

  /// Caps the answer, reasoning included. Left null, the session's own applies.
  final int? maxOutputTokens;

  /// How long the model may think first, e.g. `'high'`.
  final String? reasoningEffort;

  /// Structured interaction payload from a reply's generated UI (such as [AIUIAction.toJson]).
  final Map<String, Object?>? uiAction;

  /// Optional voice note sent alongside or instead of text.
  final AgentAudio? audio;

  /// Returns a copy of these options with the given fields replaced.
  AgentRequestOptions copyWith({
    int? maxOutputTokens,
    String? reasoningEffort,
    Map<String, Object?>? uiAction,
    AgentAudio? audio,
  }) => AgentRequestOptions(
    maxOutputTokens: maxOutputTokens ?? this.maxOutputTokens,
    reasoningEffort: reasoningEffort ?? this.reasoningEffort,
    uiAction: uiAction ?? this.uiAction,
    audio: audio ?? this.audio,
  );

  @override
  bool operator ==(Object other) =>
      identical(this, other) ||
      other is AgentRequestOptions &&
          other.maxOutputTokens == maxOutputTokens &&
          other.reasoningEffort == reasoningEffort &&
          deepJsonEquals(other.uiAction, uiAction) &&
          other.audio == audio;

  @override
  int get hashCode => Object.hash(maxOutputTokens, reasoningEffort, deepJsonHash(uiAction), audio);

  @override
  String toString() =>
      'AgentRequestOptions(maxOutputTokens: $maxOutputTokens, '
      'reasoningEffort: $reasoningEffort, uiAction: $uiAction, audio: $audio)';
}

/// Optimistic user message displayed immediately before the server/channel echoes it back.
@immutable
final class AIPendingMessage {
  /// Creates an [AIPendingMessage].
  const AIPendingMessage({
    required this.id,
    required this.text,
    this.attachments = const [],
    required this.createdAt,
  });

  /// Client-generated correlation identifier.
  final String id;

  /// Prompt text submitted by the user.
  final String text;

  /// Attachments displayed optimistically alongside [text].
  final List<AIMessageAttachment> attachments;

  /// Local timestamp when the user tapped send.
  final DateTime createdAt;

  @override
  bool operator ==(Object other) =>
      identical(this, other) ||
      other is AIPendingMessage &&
          other.id == id &&
          other.text == text &&
          listEquals(other.attachments, attachments) &&
          other.createdAt == createdAt;

  @override
  int get hashCode => Object.hash(id, text, Object.hashAll(attachments), createdAt);
}

/// High-level turn status of a conversation with an agent.
enum AIConversationStatus {
  /// Idle and ready for the next message.
  ready,

  /// A user message was submitted and the agent has not started streaming a reply yet.
  submitted,

  /// The agent is actively streaming a reply.
  streaming,

  /// The latest exchange failed.
  error;

  /// Whether the agent is currently working on a reply ([submitted] or [streaming]).
  bool get isAnswering => this == submitted || this == streaming;
}

/// Coarse activity state reported by the agent while working on a reply.
enum AIAgentActivityState {
  /// The model is thinking before emitting text.
  thinking,

  /// The agent is running skills or checking external sources.
  checkingExternalSources,

  /// The model failed to produce a reply.
  error,
}

/// Live activity status reported by the agent while answering a turn.
@immutable
final class AIAgentActivity {
  /// Creates an [AIAgentActivity].
  const AIAgentActivity({required this.state, this.text});

  /// High-level activity category.
  final AIAgentActivityState state;

  /// Optional human-readable status message, e.g. `'Working on search'`.
  final String? text;

  @override
  bool operator ==(Object other) =>
      identical(this, other) ||
      other is AIAgentActivity && other.state == state && other.text == text;

  @override
  int get hashCode => Object.hash(state, text);

  @override
  String toString() => 'AIAgentActivity(state: $state, text: $text)';
}

/// Thrown when an in-flight session or send operation is cancelled because the user stopped it or
/// closed the controller.
final class AIConversationCancelledException implements Exception {
  /// Creates an [AIConversationCancelledException].
  const AIConversationCancelledException();

  @override
  String toString() => 'AIConversationCancelledException';
}
