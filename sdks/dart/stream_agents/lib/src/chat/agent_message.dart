import 'package:meta/meta.dart';
import 'package:stream_agents_core/stream_agents_core.dart';
import 'package:stream_chat/stream_chat.dart' as stream;
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';

import 'session_chat.dart';

/// A verified web search or knowledge source cited by an [AgentMessage].
@immutable
final class AgentSource {
  /// Creates an [AgentSource].
  const AgentSource({required this.id, required this.title, required this.url, this.citation});

  /// Stable identifier used to deduplicate sources within a message.
  final String id;

  /// Display title for the source, falling back to [url] when omitted.
  final String title;

  /// Trimmed destination URL for the source.
  final String url;

  /// Optional citation marker or snippet associated with the source.
  final String? citation;

  /// Returns a copy of this source with the given fields replaced.
  AgentSource copyWith({String? id, String? title, String? url, String? citation}) => AgentSource(
    id: id ?? this.id,
    title: title ?? this.title,
    url: url ?? this.url,
    citation: citation ?? this.citation,
  );

  @override
  bool operator ==(Object other) =>
      identical(this, other) ||
      other is AgentSource &&
          other.id == id &&
          other.title == title &&
          other.url == url &&
          other.citation == citation;

  @override
  int get hashCode => Object.hash(id, title, url, citation);

  @override
  String toString() =>
      'AgentSource(id: $id, title: $title, url: $url'
      '${citation == null ? '' : ', citation: $citation'})';
}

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
           if (attachment.rawType case final type? when !_isSourceType(type))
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
  /// the channel catches up. Blank string content is ignored, and an omitted format defaults to
  /// [TurnUI.openUI].
  @override
  late final AIUIDocument? uiDocument = _parseUIDocument(_live ?? customData);

  /// The reply's steps, in the order they happened: each round of reasoning and each tool call.
  ///
  /// Read once, when the message is made, since a streaming reply is read on every update.
  /// Source attachments (`ai_source` / `source`) are excluded here and exposed via [sources].
  @override
  final List<AIMessagePart> parts;

  /// Deduplicated search and knowledge sources cited by this message, in order.
  ///
  /// Combines `ai_source` / `source` attachments with `support_message.sources` (or top-level
  /// `sources`) in [customData], deduplicated by [AgentSource.id].
  late final List<AgentSource> sources = message == null
      ? const <AgentSource>[]
      : _parseSources(message!);

  /// The media and file attachments on the message (images, audio/voice recordings, videos, and
  /// files). The photos asked with an incognito question don't show.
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

bool _isSourceType(String? type) => type == 'ai_source' || type == 'source';

String? _trimmedString(Object? value) {
  if (value is! String) return null;
  final trimmed = value.trim();
  return trimmed.isEmpty ? null : trimmed;
}

AgentSource? _parseSourceFields(
  Map<Object?, Object?> fields, {
  required String fallbackId,
  String? fallbackTitle,
  String? fallbackUrl,
}) {
  final url = _trimmedString(fields['url']) ?? _trimmedString(fallbackUrl);
  if (url == null) return null;
  return AgentSource(
    id: _trimmedString(fields['id']) ?? fallbackId,
    title: _trimmedString(fields['title']) ?? _trimmedString(fallbackTitle) ?? url,
    url: url,
    citation: _trimmedString(fields['citation']),
  );
}

List<AgentSource> _parseSources(stream.Message message) {
  final result = <AgentSource>[];
  final seen = <String>{};

  void add(AgentSource? source) {
    if (source != null && seen.add(source.id)) {
      result.add(source);
    }
  }

  for (var i = 0; i < message.attachments.length; i++) {
    final attachment = message.attachments[i];
    if (!_isSourceType(attachment.rawType)) continue;
    add(
      _parseSourceFields(
        attachment.extraData,
        fallbackId: _trimmedString(attachment.id) ?? 'source-$i',
        fallbackTitle: attachment.title,
        fallbackUrl: attachment.titleLink,
      ),
    );
  }

  final rawSources = switch (message.extraData) {
    {'support_message': {'sources': final List<Object?> list}} => list,
    {'sources': final List<Object?> list} => list,
    _ => null,
  };
  if (rawSources != null) {
    for (var i = 0; i < rawSources.length; i++) {
      if (rawSources[i] case final Map<Object?, Object?> entry) {
        add(_parseSourceFields(entry, fallbackId: 'source-$i'));
      }
    }
  }

  return result.isEmpty ? const <AgentSource>[] : List<AgentSource>.unmodifiable(result);
}

AIUIDocument? _parseUIDocument(Map<String, Object?> customData) {
  if (customData[AIUIDocument.customDataKey] case final Map<Object?, Object?> raw) {
    final content = raw['content'];
    if (content == null || (content is String && content.trim().isEmpty)) return null;

    final format = _trimmedString(raw['format']) ?? TurnUI.openUI;
    final rawStatus = raw['status'];
    final normalizedStatus = rawStatus is String && rawStatus.toLowerCase() == 'streaming'
        ? 'streaming'
        : rawStatus;
    if (raw['format'] == format && rawStatus == normalizedStatus) {
      return AIUIDocument.fromCustomData(customData);
    }

    return AIUIDocument.fromCustomData({
      ...customData,
      AIUIDocument.customDataKey: <String, Object?>{
        for (final MapEntry(:key, :value) in raw.entries)
          if (key is String) key: value,
        'format': format,
        if (rawStatus != normalizedStatus) 'status': normalizedStatus,
      },
    });
  }
  return null;
}

Map<String, Object?> _durationFields(Map<String, Object?> extra) => {
  if (extra['duration_ms'] case final num ms) 'duration_ms': ms,
  if (extra['duration'] case final num seconds) 'duration': seconds,
};

/// [attachment] as a media or file attachment the conversation shows, or null for AI step
/// attachments, unsupported kinds, and entries whose URL doesn't read.
AIMessageAttachment? _shown(stream.Attachment attachment) {
  final extra = attachment.extraData;
  if (extra['tool_call_id'] != null) return null;
  if (attachment.rawType
      case 'ai_reasoning' ||
          'reasoning' ||
          'ai_tool_call' ||
          'tool_call' ||
          'ai_source' ||
          'source') {
    return null;
  }

  final type = attachment.type;
  final mime = _trimmedString(extra['mime_type']);
  final lowerMime = mime?.toLowerCase();
  final size = switch (extra['file_size']) {
    final num bytes when bytes > 0 => bytes.toInt(),
    _ => null,
  };
  final name = attachment.title;

  if (type == stream.AttachmentType.audio ||
      type == stream.AttachmentType.voiceRecording ||
      lowerMime?.startsWith('audio/') == true) {
    final url = _url(attachment.assetUrl) ?? _url(attachment.titleLink);
    if (url == null) return null;
    final waveform = extra['waveform'] ?? extra['waveform_data'];
    return AIMessageAttachment(
      kind: const AIMessageAttachmentKind('audio'),
      url: url,
      name: name,
      size: size,
      mimeType: mime ?? 'audio/mp4',
      extraData: {..._durationFields(extra), if (waveform is List<Object?>) 'waveform': waveform},
    );
  }

  if (type == stream.AttachmentType.image || lowerMime?.startsWith('image/') == true) {
    final url = _url(attachment.imageUrl) ?? _url(attachment.thumbUrl) ?? _url(attachment.assetUrl);
    if (url == null) return null;
    return AIMessageAttachment(
      kind: AIMessageAttachmentKind.image,
      url: url,
      name: name,
      size: size,
      mimeType: mime,
    );
  }

  if (type == stream.AttachmentType.video || lowerMime?.startsWith('video/') == true) {
    final url =
        _url(attachment.assetUrl) ?? _url(attachment.titleLink) ?? _url(attachment.thumbUrl);
    if (url == null) return null;
    return AIMessageAttachment(
      kind: const AIMessageAttachmentKind('video'),
      url: url,
      name: name,
      size: size,
      mimeType: mime ?? 'video/*',
      extraData: {'thumb_url': ?_trimmedString(attachment.thumbUrl), ..._durationFields(extra)},
    );
  }

  if (type == stream.AttachmentType.file) {
    final url = _url(attachment.assetUrl) ?? _url(attachment.titleLink);
    if (url == null) return null;
    return AIMessageAttachment.file(url, name: name, size: size, mimeType: mime);
  }

  return null;
}

Uri? _url(String? value) {
  final trimmed = _trimmedString(value);
  return trimmed == null ? null : Uri.tryParse(trimmed);
}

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
