// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:stream_agents_ui/src/chat/chat.dart';

import 'ai_audio_note_bubble.dart';
import 'ai_theme.dart';

/// Displays a user message bubble aligned to the trailing edge, with automatic rendering for image,
/// audio-note ([AIAudioNoteBubble]), and file attachments.
class AIUserMessageView extends StatelessWidget {
  /// Creates an [AIUserMessageView].
  const AIUserMessageView({
    super.key,
    required this.text,
    this.attachments = const [],
    this.onAttachmentTap,
  });

  /// User message body text.
  final String text;

  /// Optional media and file attachments sent with the message.
  final List<AIMessageAttachment> attachments;

  /// Optional tap handler for non-audio attachments (and audio attachments when supplied).
  final ValueChanged<AIMessageAttachment>? onAttachmentTap;

  @override
  Widget build(BuildContext context) {
    final aiTheme = AITheme.of(context);
    final bubbleColor =
        aiTheme.userBubbleColor ?? Theme.of(context).colorScheme.surfaceContainerLow;
    final textStyle =
        aiTheme.userBubbleTextStyle ??
        TextStyle(color: aiTheme.textPrimaryColor, fontSize: 15, height: 1.45);
    final maxBubbleWidth = MediaQuery.sizeOf(context).width * 0.8;

    return Align(
      alignment: AlignmentDirectional.centerEnd,
      child: ConstrainedBox(
        constraints: BoxConstraints(maxWidth: maxBubbleWidth),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.end,
          spacing: 8,
          children: [
            if (attachments.isNotEmpty)
              AIAttachmentsView(attachments: attachments, onAttachmentTap: onAttachmentTap),
            if (text.trim().isNotEmpty)
              DecoratedBox(
                decoration: BoxDecoration(
                  color: bubbleColor,
                  borderRadius: const BorderRadius.only(
                    topLeft: Radius.circular(18),
                    topRight: Radius.circular(18),
                    bottomLeft: Radius.circular(18),
                    bottomRight: Radius.circular(6),
                  ),
                ),
                child: Padding(
                  padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 10),
                  child: SelectableText(text, style: textStyle),
                ),
              ),
          ],
        ),
      ),
    );
  }
}

/// Renders a list of [AIMessageAttachment] items (images, [AIAudioNoteBubble] for audio, and file
/// chips).
class AIAttachmentsView extends StatelessWidget {
  /// Creates an [AIAttachmentsView].
  const AIAttachmentsView({super.key, required this.attachments, this.onAttachmentTap});

  /// Attachments to render.
  final List<AIMessageAttachment> attachments;

  /// Optional tap callback for attachments.
  final ValueChanged<AIMessageAttachment>? onAttachmentTap;

  @override
  Widget build(BuildContext context) {
    if (attachments.isEmpty) return const SizedBox.shrink();

    final aiTheme = AITheme.of(context);
    return Wrap(
      spacing: 8,
      runSpacing: 8,
      children: [
        for (final attachment in attachments) _buildAttachment(context, attachment, aiTheme),
      ],
    );
  }

  Widget _buildAttachment(BuildContext context, AIMessageAttachment attachment, AITheme aiTheme) {
    if (AIAudioNote.tryFromAttachment(attachment) case final audioNote?) {
      return AIAudioNoteBubble(
        note: audioNote,
        onPlayToggle: onAttachmentTap == null ? null : () => onAttachmentTap!(attachment),
      );
    }

    if (attachment.kind == AIMessageAttachmentKind.image) {
      final Widget image;
      if (attachment.bytes case final bytes?) {
        image = Image.memory(bytes, width: 140, height: 140, fit: BoxFit.cover);
      } else if (attachment.url case final url?) {
        image = Image.network(
          url.toString(),
          width: 140,
          height: 140,
          fit: BoxFit.cover,
          errorBuilder: (_, _, _) => _brokenImage(aiTheme),
        );
      } else {
        image = _brokenImage(aiTheme);
      }

      return GestureDetector(
        onTap: onAttachmentTap == null ? null : () => onAttachmentTap!(attachment),
        child: ClipRRect(borderRadius: BorderRadius.circular(12), child: image),
      );
    }

    final label = attachment.name?.trim().isNotEmpty == true
        ? attachment.name!.trim()
        : (attachment.url?.pathSegments.lastOrNull ?? 'Attachment');

    return Material(
      color: aiTheme.surfaceSubtleColor,
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(10),
        side: BorderSide(color: aiTheme.borderSubtleColor ?? Colors.transparent),
      ),
      clipBehavior: Clip.antiAlias,
      child: InkWell(
        onTap: onAttachmentTap == null ? null : () => onAttachmentTap!(attachment),
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
          child: Row(
            mainAxisSize: MainAxisSize.min,
            spacing: 6,
            children: [
              Icon(
                attachment.kind == AIMessageAttachmentKind.video
                    ? Icons.videocam_outlined
                    : Icons.insert_drive_file_outlined,
                size: 16,
                color: aiTheme.textSecondaryColor,
              ),
              ConstrainedBox(
                constraints: const BoxConstraints(maxWidth: 180),
                child: Text(
                  label,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(color: aiTheme.textPrimaryColor, fontSize: 13),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }

  Widget _brokenImage(AITheme aiTheme) => Container(
    width: 140,
    height: 140,
    color: aiTheme.surfaceSubtleColor,
    alignment: Alignment.center,
    child: Icon(Icons.broken_image_outlined, color: aiTheme.textTertiaryColor),
  );
}
