import 'dart:async';

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:stream_agents_ui/src/chat/chat.dart';
import 'package:stream_agents_ui/src/state/state.dart';
import 'package:url_launcher/url_launcher.dart';

import 'ai_markdown_body.dart';
import 'ai_message_parts_view.dart';
import 'ai_reply_actions_view.dart';
import 'sources_row.dart';
import 'user_message_item.dart';
import 'code_block_view.dart';
import 'generative_ui/ai_ui_host.dart';
import 'streaming_message_view.dart';

/// Builder slot for rendering a message's generated [AIUIDocument] (e.g. OpenUI or A2UI).
///
/// Returning a non-null widget replaces the plain markdown text of the reply with the interactive
/// UI surface. Returning `null` falls back to rendering the reply's markdown text.
typedef AIUIBuilder =
    Widget? Function(
      BuildContext context,
      AIUIDocument document,
      String messageId,
      Future<void> Function(AIUIAction action) sendAction,
    );

/// Displays an assistant reply: ordered AI steps ([AIMessagePartsView]), optional generated UI
/// ([uiBuilder], then [ui]) or streaming markdown ([StreamingMessageView]), media/audio attachments, cited
/// sources ([SourcesRow]), and reply actions ([AIReplyActionsView]).
class AssistantMessageItem extends StatelessWidget {
  /// Creates an [AssistantMessageItem] from an [AIMessage].
  const AssistantMessageItem({
    super.key,
    required this.message,
    this.controller,
    this.uiBuilder,
    this.ui,
    this.mathBuilder,
    this.fenceBuilder,
    this.codeHighlighter,
    this.useDollarDelimitersForMath = false,
    this.showToolCalls,
    this.showReplyActions = true,
    this.replyActionsBuilder,
    this.rating,
    this.onRate,
    this.onShare,
    this.onRegenerate,
    this.onAttachmentTap,
    this.onTapLink,
  });

  /// The assistant message to display.
  final AIMessage message;

  /// Optional session controller wiring tool approvals, connector sign-ins, ratings, and UI actions.
  final AgentSessionController? controller;

  /// Optional format-agnostic Generative UI builder, asked first. `null` falls through to [ui].
  final AIUIBuilder? uiBuilder;

  /// Optional host that draws the reply's generated UI with its renderers when [uiBuilder] builds
  /// nothing. When neither draws it, the reply's text shows.
  final AIUIHost? ui;

  /// Optional custom LaTeX renderer forwarded to [StreamingMessageView].
  final MathBuilder? mathBuilder;

  /// Optional custom code-fence renderer (for example charts) forwarded to [StreamingMessageView].
  final CodeFenceBuilder? fenceBuilder;

  /// Optional syntax highlighter forwarded to [StreamingMessageView].
  final CodeHighlighter? codeHighlighter;

  /// Whether `$…$` and `$$…$$` are recognized as LaTeX math delimiters.
  final bool useDollarDelimitersForMath;

  /// Optional override controlling non-approval tool-call visibility.
  final bool? showToolCalls;

  /// Whether to show [AIReplyActionsView] once the reply has finished generating.
  final bool showReplyActions;

  /// Optional custom builder replacing the default [AIReplyActionsView].
  final Widget Function(BuildContext context, AIMessage message)? replyActionsBuilder;

  /// Current rating for [message], falling back to `controller?.ratingOf(message.id)`.
  final AIMessageRating? rating;

  /// Optional rating callback, falling back to `controller?.rate`.
  final ValueChanged<AIMessageRating?>? onRate;

  /// Optional share callback forwarded to [AIReplyActionsView].
  final VoidCallback? onShare;

  /// Optional regenerate callback forwarded to [AIReplyActionsView].
  final VoidCallback? onRegenerate;

  /// Optional tap handler for attachments.
  final ValueChanged<MessageAttachment>? onAttachmentTap;

  /// Optional markdown link tap handler. Defaults to launching safe URLs externally.
  final MarkdownTapLinkCallback? onTapLink;

  void _handleLink(String text, String? href, String title) {
    if (onTapLink case final custom?) {
      custom(text, href, title);
      return;
    }
    if (href == null || href.trim().isEmpty) return;
    final uri = Uri.tryParse(href.trim());
    if (uri == null || !uri.hasScheme) return;
    final scheme = uri.scheme.toLowerCase();
    if (scheme != 'http' && scheme != 'https' && scheme != 'mailto') return;
    unawaited(launchUrl(uri, mode: LaunchMode.externalApplication));
  }

  @override
  Widget build(BuildContext context) {
    final doc = message.uiDocument;
    Widget? generatedUI;
    if (doc != null && uiBuilder != null) {
      generatedUI = uiBuilder!(
        context,
        doc,
        message.id,
        (action) => controller?.sendUIAction(action) ?? Future<void>.value(),
      );
    }
    if (doc != null && generatedUI == null) {
      if (ui case final host?) {
        final view = AIUIView(host: host, document: doc, messageId: message.id);
        if (view.canShow) generatedUI = view;
      }
    }

    final ValueChanged<AIMessageRating?>? effectiveOnRate =
        onRate ?? (controller != null ? (r) => unawaited(controller!.rate(message, r)) : null);

    // Once the reply has words, its calls that are over go, but a failure stays in its history.
    final toolCalls = AIToolCallPart.shown(
      [for (final part in message.parts) ?part.toolCall],
      saying: message.text,
      keepingFailures: true,
    );
    final parts = [
      for (final part in message.parts)
        if (part.toolCall == null || toolCalls.contains(part.toolCall)) part,
    ];

    final showActions =
        showReplyActions &&
        !message.isGenerating &&
        (message.text.trim().isNotEmpty || generatedUI != null);

    Widget buildActions() {
      if (replyActionsBuilder case final custom?) {
        return custom(context, message);
      }
      if (rating == null && controller != null) {
        return ValueListenableBuilder<Map<String, AIMessageRating>>(
          valueListenable: controller!.ratings,
          builder: (context, ratings, _) => AIReplyActionsView(
            text: message.text,
            rating: ratings[message.id],
            onRate: effectiveOnRate,
            onShare: onShare,
            onRegenerate: onRegenerate,
          ),
        );
      }
      return AIReplyActionsView(
        text: message.text,
        rating: rating,
        onRate: effectiveOnRate,
        onShare: onShare,
        onRegenerate: onRegenerate,
      );
    }

    return Column(
      mainAxisSize: MainAxisSize.min,
      crossAxisAlignment: CrossAxisAlignment.start,
      spacing: 8,
      children: [
        if (parts.isNotEmpty)
          AIMessagePartsView(
            parts: parts,
            canAsk: message.canAsk,
            controller: controller,
            reasoningText: message.reasoningText,
            showToolCalls: showToolCalls,
            onTapLink: _handleLink,
          ),
        if (generatedUI != null)
          generatedUI
        else if (message.text.isNotEmpty)
          StreamingMessageView(
            text: message.text,
            expectMoreText: message.isGenerating,
            onTapLink: _handleLink,
            mathBuilder: mathBuilder,
            fenceBuilder: fenceBuilder,
            useDollarDelimitersForMath: useDollarDelimitersForMath,
            codeHighlighter: codeHighlighter,
          ),
        if (message.attachments.isNotEmpty)
          MessageAttachmentsView(
            attachments: message.attachments,
            onAttachmentTap: onAttachmentTap,
          ),
        if (message.sources.isNotEmpty)
          SourcesRow(
            sources: message.sources,
            onSourceTap: onTapLink == null
                ? null
                : (source) => onTapLink!(source.title, source.url, source.citation ?? source.title),
          ),
        if (showActions) buildActions(),
      ],
    );
  }
}
