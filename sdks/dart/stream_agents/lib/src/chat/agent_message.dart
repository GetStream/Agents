import 'package:meta/meta.dart';
import 'package:stream_chat/stream_chat.dart' as stream;
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';
import 'package:stream_agents_core/stream_agents_core.dart';

import 'session_chat.dart';

/// A message of a conversation with an agent, as Stream Chat's AI components show it.
///
/// One of the Stream Chat channel the session is kept in, or, for an incognito session, which
/// keeps none, one of its turns. [AgentTransport] makes them, for an `AIConversation`.
///
/// Two of them are equal when they show the same: a reply that changed, or whose streamed UI
/// changed, is a different message, so the conversation draws it again.
final class AgentMessage with AIMessage {
  /// One of the channel's messages.
  ///
  /// `live` is its custom data with the UI the session's socket streamed for it, while it is written.
  @internal
  AgentMessage.fromMessage(
    stream.Message this.message,
    LiveReasoning this._reasoning, {
    this._live,
    this._reasoningRevision = 0,
  }) : turn = null,
       parts = AIMessagePart.parseAll([
         for (final attachment in message.attachments)
           if (attachment.rawType case final type?)
             // Stream Chat lifts a step's `id` out of the attachment's custom data.
             (type: type, payload: {'id': attachment.id, ...attachment.extraData}),
       ]);

  /// One of an incognito session's messages, whose steps and thinking are the session's own.
  @internal
  AgentMessage.fromTurn(TurnMessage this.turn)
    : message = null,
      _reasoning = null,
      _live = null,
      _reasoningRevision = 0,
      parts = AIMessagePart.parseAll(turn.steps);

  /// The channel's message this is, or null for an incognito session's turn.
  final stream.Message? message;

  /// The incognito session's turn this is, or null for one of the channel's messages.
  final TurnMessage? turn;

  /// Each reply's thinking in full, from the channel's live updates.
  final LiveReasoning? _reasoning;

  /// The message's custom data with the UI the socket streamed for it, while it is written.
  final Map<String, Object?>? _live;

  /// The revision of [_reasoning] for this message when this snapshot was built.
  final int _reasoningRevision;

  @override
  String get id => message?.id ?? turn!.id;

  /// [AIMessageRole.assistant] for the agent's replies, which the router marks `ai_generated`,
  /// and [AIMessageRole.user] for the person's messages.
  @override
  AIMessageRole get role =>
      (message?.isAgentReply ?? turn!.isAgentReply) ? AIMessageRole.assistant : AIMessageRole.user;

  @override
  String get text => message != null ? message!.text ?? '' : turn!.text;

  @override
  bool get isGenerating => switch (message) {
    final message? => message.extraData['generating'] == true,
    null => turn!.isGenerating,
  };

  /// The message's custom data as Stream Chat keeps it.
  ///
  /// Such as `interrupted` on a reply the person cut off, for a view of your own to show such a
  /// message differently. An incognito session's turns hold only their UI.
  Map<String, Object?> get customData => message?.extraData ?? turn!.customData;

  /// The UI the agent wrote for the reply, its `ai_ui`.
  ///
  /// While the reply is written, the UI the session's socket streamed for it, which comes before
  /// the channel catches up.
  @override
  late final AIUIDocument? uiDocument = AIUIDocument.fromCustomData(_live ?? customData);

  /// The reply's steps, in the order they happened: each round of reasoning and each tool call.
  ///
  /// Read once, when the message is made, since a streaming reply is read on every update.
  @override
  final List<AIMessagePart> parts;

  /// The photos and files on the message. The photos asked with an incognito question don't
  /// show.
  @override
  late final List<AIMessageAttachment> attachments = [
    for (final attachment in message?.attachments ?? const <stream.Attachment>[])
      ?_shown(attachment),
  ];

  /// The turn a reply belongs to, as the router writes it on the message, or null.
  ///
  /// An incognito session's turns have their UI from the socket already, so they need none.
  String? get turnId {
    final custom = message?.extraData;
    if (custom == null) return null;
    if (custom['turn_id'] case final String id when id.isNotEmpty) return id;
    if (custom['support_runtime'] case {'turn_id': final String id} when id.isNotEmpty) {
      return id;
    }
    return null;
  }

  /// The whole of a round of thinking.
  ///
  /// A stored step keeps only its opening; the rest came with the live updates while the reply
  /// was written, or, for an incognito reply, with its turns.
  @override
  String? reasoningText(AIReasoningPart step) =>
      turn?.reasoning[step.id] ?? _reasoning?[(message: id, step: step.id)];

  /// Equal when it shows the same: the same message or turn, read with the same thinking and
  /// with the same streamed UI, so a reply whose streamed UI or thinking changed is drawn again.
  @override
  bool operator ==(Object other) =>
      other is AgentMessage &&
      other.message == message &&
      other.turn == turn &&
      identical(other._reasoning, _reasoning) &&
      other._reasoningRevision == _reasoningRevision &&
      _sameLive(other._live, _live);

  @override
  int get hashCode => Object.hash(message, turn, _reasoningRevision);
}

/// [attachment] as a photo or a file the conversation shows, or null for any other kind, and for
/// one whose URL doesn't read.
AIMessageAttachment? _shown(stream.Attachment attachment) {
  switch (attachment.type) {
    case 'image':
      final url = _url(attachment.imageUrl ?? attachment.assetUrl);
      return url == null ? null : AIMessageAttachment.image(url, name: attachment.title);
    case 'file':
      final url = _url(attachment.assetUrl);
      return url == null
          ? null
          : AIMessageAttachment.file(
              url,
              name: attachment.title,
              size: switch (attachment.fileSize) {
                final size? when size > 0 => size,
                _ => null,
              },
              mimeType: attachment.mimeType,
            );
  }
  return null;
}

Uri? _url(String? value) => value == null ? null : Uri.tryParse(value);

/// Whether the agent wrote this channel message, which the router marks `ai_generated`.
extension on stream.Message {
  bool get isAgentReply =>
      extraData['ai_generated'] == true ||
      switch (extraData['support_runtime']) {
        {'role': 'assistant'} => true,
        _ => false,
      };
}

/// Whether two streamed UIs are the same: the overlay hands back the same map while neither the
/// message nor its turn's UI changes.
bool _sameLive(Map<String, Object?>? a, Map<String, Object?>? b) =>
    identical(a, b) || (a != null && b != null && a['ai_ui'] == b['ai_ui']);
