import 'dart:async';

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:stream_agents/src/chat/chat.dart';
import 'package:stream_agents/src/state/state.dart';
import 'package:stream_agents_core/stream_agents_core.dart';

import 'ai_assistant_message_view.dart';
import 'ai_conversation_view.dart';
import 'ai_error_view.dart';
import 'ai_markdown_body.dart';
import 'ai_session_builder.dart';
import 'ai_suggestions_view.dart';
import 'ai_theme.dart';
import 'ai_tool_calls_panel.dart';
import 'ai_typing_indicator_view.dart';
import 'chat_composer.dart';
import 'code_block_view.dart';

/// Drop-in full chat screen powered by [AISessionController], [AIConversationView], and
/// [ChatComposer].
///
/// Handles initial connection loading, full-screen connection failure and offline banners,
/// reconnecting status banners, starter chips and rich [AIStarterGrid] onboarding cards, live
/// [AIToolCallsPanel] and [AITypingIndicatorView] footers, optional generative UI via [uiBuilder],
/// custom code fences via [fenceBuilder], pluggable attachment/dictation hooks, and an optional
/// voice handoff button — working out of the box inside any plain [MaterialApp].
class AIChatView extends StatelessWidget {
  /// Creates an [AIChatView] driven by [controller].
  const AIChatView({
    super.key,
    required this.controller,
    this.starters,
    this.startersBuilder,
    this.starterCards,
    this.backgroundColor,
    this.topBarBuilder,
    this.emptyBuilder,
    this.headerBuilder,
    this.footerBuilder,
    this.connectingBuilder,
    this.connectionFailedBuilder,
    this.errorBuilder,
    this.composerBuilder,
    this.reconnectingBuilder,
    this.onVoicePressed,
    this.onPickAttachments,
    this.onDictate,
    this.isDictating = false,
    this.uiBuilder,
    this.fenceBuilder,
    this.mathBuilder,
    this.codeHighlighter,
    this.useDollarDelimitersForMath = false,
    this.userMessageBuilder,
    this.assistantMessageBuilder,
    this.replyActionsBuilder,
    this.onShare,
    this.showReconnectingBanner = true,
    this.showErrorBanner = true,
    this.showToolCalls = true,
    this.showReplyActions = true,
    this.padding = const EdgeInsets.fromLTRB(16, 12, 16, 16),
    this.onAttachmentTap,
    this.onTapLink,
  });

  /// Session controller managing messages, composer, connection status, tool calls, and errors.
  final AISessionController controller;

  /// Optional quick-reply starter prompts shown above the composer while the conversation is empty.
  final List<String>? starters;

  /// Optional builder replacing the default [AISuggestionsView] strip for [starters].
  final Widget Function(BuildContext context, List<String> starters, ValueChanged<String> onSelect)?
  startersBuilder;

  /// Optional rich onboarding starter cards rendered via [AIStarterGrid] when [emptyBuilder] is
  /// `null`.
  final List<AIStarter>? starterCards;

  /// Optional background color wrapping the chat view.
  final Color? backgroundColor;

  /// Optional top bar widget placed at the top of the view above [headerBuilder].
  final Widget Function(BuildContext context, AISessionSnapshot snapshot)? topBarBuilder;

  /// Optional builder for the centered empty state when the conversation has no messages.
  final WidgetBuilder? emptyBuilder;

  /// Optional header widget placed above the conversation list.
  final Widget Function(BuildContext context, AISessionSnapshot snapshot)? headerBuilder;

  /// Optional footer widget placed beneath the latest turn inside [AIConversationView].
  final Widget Function(BuildContext context, AISessionSnapshot snapshot)? footerBuilder;

  /// Optional builder displayed while initially opening an existing session with no messages yet.
  final WidgetBuilder? connectingBuilder;

  /// Optional full-screen connection failure builder shown when initial open fails with zero
  /// messages.
  final Widget Function(BuildContext context, AgentsException error, VoidCallback retry)?
  connectionFailedBuilder;

  /// Optional inline error banner builder.
  final Widget Function(BuildContext context, AgentsException error, VoidCallback retry)?
  errorBuilder;

  /// Optional custom composer replacing the default [ChatComposer].
  final Widget Function(BuildContext context, AISessionSnapshot snapshot)? composerBuilder;

  /// Optional custom reconnecting banner builder.
  final Widget Function(BuildContext context, AISessionSnapshot snapshot)? reconnectingBuilder;

  /// Optional voice handoff callback. Shows a circular waveform button beside the composer when
  /// non-null.
  final VoidCallback? onVoicePressed;

  /// Optional pluggable attachment picker callback forwarded to [ChatComposer].
  final AIAttachmentPicker? onPickAttachments;

  /// Optional pluggable speech dictation callback forwarded to [ChatComposer].
  final VoidCallback? onDictate;

  /// Whether [onDictate] is actively recording dictation.
  final bool isDictating;

  /// Optional format-agnostic Generative UI builder forwarded to [AIConversationView].
  final AIUIBuilder? uiBuilder;

  /// Optional custom code-fence builder (e.g. charts) forwarded to [AIConversationView].
  final CodeFenceBuilder? fenceBuilder;

  /// Optional custom LaTeX renderer forwarded to [AIConversationView].
  final MathBuilder? mathBuilder;

  /// Optional syntax highlighter forwarded to [AIConversationView].
  final CodeHighlighter? codeHighlighter;

  /// Whether `$…$` and `$$…$$` are recognized as math delimiters.
  final bool useDollarDelimitersForMath;

  /// Optional custom user message builder forwarded to [AIConversationView].
  final Widget Function(BuildContext context, AIMessage message)? userMessageBuilder;

  /// Optional custom assistant message builder forwarded to [AIConversationView].
  final Widget Function(BuildContext context, AIMessage message, Widget defaultView)?
  assistantMessageBuilder;

  /// Optional custom reply actions builder forwarded to [AIConversationView].
  final Widget Function(BuildContext context, AIMessage message)? replyActionsBuilder;

  /// Optional share callback forwarded to [AIConversationView].
  final ValueChanged<AIMessage>? onShare;

  /// Whether to show a reconnecting status banner when the socket drops. Defaults to `true`.
  final bool showReconnectingBanner;

  /// Whether to display error and offline feedback. Defaults to `true`.
  final bool showErrorBanner;

  /// Whether to display tool-call panels and inline non-approval tool calls. Defaults to `true`.
  final bool showToolCalls;

  /// Whether to display reply action bars under finished assistant replies. Defaults to `true`.
  final bool showReplyActions;

  /// Content padding forwarded to [AIConversationView].
  final EdgeInsets padding;

  /// Optional attachment tap handler forwarded to [AIConversationView].
  final ValueChanged<AIMessageAttachment>? onAttachmentTap;

  /// Optional markdown link tap handler forwarded to [AIConversationView].
  final MarkdownTapLinkCallback? onTapLink;

  void _sendStarter(String text) => unawaited(controller.send(text));

  void _retry() => unawaited(controller.retry());

  List<AIToolCallUIState> _pendingFooterToolCalls(AISessionSnapshot snapshot) {
    if (!showToolCalls || snapshot.activeToolCalls.isEmpty) return const [];
    final latestMessage = snapshot.messages.lastOrNull;
    if (latestMessage == null || latestMessage.parts.isEmpty) {
      return snapshot.activeToolCalls;
    }
    final renderedIds = <String>{
      for (final part in latestMessage.parts)
        if (part.toolCall case final call?) call.id,
    };
    if (renderedIds.isEmpty) return snapshot.activeToolCalls;
    return [
      for (final call in snapshot.activeToolCalls)
        if (!renderedIds.contains(call.id)) call,
    ];
  }

  @override
  Widget build(BuildContext context) {
    return AISessionBuilder(
      controller: controller,
      builder: (context, snapshot, _) {
        final aiTheme = AITheme.of(context);
        final activeError = snapshot.error;
        final activity = snapshot.activity;
        final effectiveStarters = starters;
        final effectiveStarterCards = starterCards;

        final showStarters =
            effectiveStarters != null &&
            effectiveStarters.isNotEmpty &&
            !snapshot.hasMessages &&
            snapshot.pendingMessage == null &&
            !snapshot.isOpening &&
            snapshot.canSend;

        final footerToolCalls = _pendingFooterToolCalls(snapshot);
        final showTyping = snapshot.status.isAnswering && activity?.text != null;

        final Widget? conversationFooter;
        if (footerBuilder case final buildFooter?) {
          conversationFooter = buildFooter(context, snapshot);
        } else if (footerToolCalls.isNotEmpty && showTyping) {
          conversationFooter = Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              AIToolCallsPanel(
                toolCalls: footerToolCalls,
                padding: const EdgeInsets.only(bottom: 8),
              ),
              AITypingIndicatorView(text: activity!.text!),
            ],
          );
        } else if (footerToolCalls.isNotEmpty) {
          conversationFooter = AIToolCallsPanel(
            toolCalls: footerToolCalls,
            padding: EdgeInsets.zero,
          );
        } else if (showTyping) {
          conversationFooter = AITypingIndicatorView(text: activity!.text!);
        } else {
          conversationFooter = null;
        }

        final showInitialLoader = snapshot.isOpening && !snapshot.hasMessages && !snapshot.canSend;

        final canShowConnectionFailed =
            showErrorBanner &&
            activeError != null &&
            !snapshot.hasMessages &&
            snapshot.pendingMessage == null &&
            !snapshot.isOpening;
        final showConnectionFailed =
            canShowConnectionFailed &&
            (connectionFailedBuilder != null ||
                (errorBuilder == null &&
                    (!snapshot.canSend ||
                        !snapshot.isConnected ||
                        snapshot.isOffline ||
                        snapshot.status != AIConversationStatus.error)));

        final Widget? emptyContent;
        if (emptyBuilder case final buildEmpty?) {
          emptyContent = buildEmpty(context);
        } else if (effectiveStarterCards != null && effectiveStarterCards.isNotEmpty) {
          emptyContent = Center(
            child: SingleChildScrollView(
              child: AIStarterGrid(
                starters: effectiveStarterCards,
                onSelected: (starter) => unawaited(controller.send(starter.prompt)),
              ),
            ),
          );
        } else {
          emptyContent = null;
        }

        final Widget bodyContent;
        if (showInitialLoader) {
          bodyContent =
              connectingBuilder?.call(context) ??
              const Center(child: CircularProgressIndicator.adaptive());
        } else if (showConnectionFailed) {
          bodyContent =
              connectionFailedBuilder?.call(context, activeError, _retry) ??
              AIErrorView(
                error: activeError,
                isOffline: snapshot.isOffline ? true : null,
                onRetry: _retry,
              );
        } else {
          bodyContent = AIConversationView(
            controller: controller,
            uiBuilder: uiBuilder,
            fenceBuilder: fenceBuilder,
            mathBuilder: mathBuilder,
            codeHighlighter: codeHighlighter,
            useDollarDelimitersForMath: useDollarDelimitersForMath,
            userMessageBuilder: userMessageBuilder,
            assistantMessageBuilder: assistantMessageBuilder,
            replyActionsBuilder: replyActionsBuilder,
            onShare: onShare,
            showToolCalls: showToolCalls,
            showReplyActions: showReplyActions,
            footer: conversationFooter,
            emptyContent: emptyContent,
            padding: padding,
            onAttachmentTap: onAttachmentTap,
            onTapLink: onTapLink,
          );
        }

        final Widget? errorBanner;
        if (!showErrorBanner || showConnectionFailed) {
          errorBanner = null;
        } else if (activeError != null && errorBuilder != null) {
          errorBanner = errorBuilder!(context, activeError, _retry);
        } else if (errorBuilder == null &&
            (snapshot.isOffline || (activeError != null && isOfflineError(activeError)))) {
          errorBanner = AIOfflineBanner(onRetry: _retry);
        } else if (activeError != null) {
          errorBanner = AIStatusBanner(
            icon: Icons.error_outline_rounded,
            message: activeError.message,
            onAction: _retry,
          );
        } else {
          errorBanner = null;
        }

        final layout = Column(
          children: [
            if (topBarBuilder case final buildTopBar?) buildTopBar(context, snapshot),
            if (headerBuilder case final buildHeader?) buildHeader(context, snapshot),
            if (showReconnectingBanner && snapshot.isReconnecting)
              reconnectingBuilder?.call(context, snapshot) ?? const _DefaultReconnectingBanner(),
            Expanded(child: bodyContent),
            if (showStarters && !showConnectionFailed)
              if (startersBuilder case final buildStarters?)
                buildStarters(context, effectiveStarters, _sendStarter)
              else
                AISuggestionsView(
                  suggestions: effectiveStarters,
                  onSuggestionSelected: _sendStarter,
                ),
            ?errorBanner,
            if (composerBuilder case final buildComposer?)
              buildComposer(context, snapshot)
            else
              ChatComposer(
                session: controller,
                onVoicePressed: onVoicePressed,
                onPickAttachments: onPickAttachments,
                onDictate: onDictate,
                isDictating: isDictating,
                enabled: snapshot.canSend,
              ),
          ],
        );

        final effectiveBg =
            backgroundColor ?? aiTheme.backgroundColor ?? Theme.of(context).scaffoldBackgroundColor;
        return ColoredBox(color: effectiveBg, child: layout);
      },
    );
  }
}

class _DefaultReconnectingBanner extends StatelessWidget {
  const _DefaultReconnectingBanner();

  @override
  Widget build(BuildContext context) {
    final aiTheme = AITheme.of(context);
    return Semantics(
      liveRegion: true,
      child: Container(
        width: double.infinity,
        color: aiTheme.surfaceSubtleColor,
        padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 8),
        child: Row(
          mainAxisAlignment: MainAxisAlignment.center,
          spacing: 8,
          children: [
            const SizedBox.square(
              dimension: 14,
              child: CircularProgressIndicator.adaptive(strokeWidth: 2),
            ),
            Text(
              'Reconnecting…',
              style: TextStyle(color: aiTheme.textSecondaryColor, fontSize: 12),
            ),
          ],
        ),
      ),
    );
  }
}
