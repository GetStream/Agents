import 'dart:async';

import 'package:flutter/foundation.dart';
// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:stream_agents_ui/src/chat/chat.dart';
import 'package:stream_agents_ui/src/state/state.dart';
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
///
/// Each region subscribes narrowly to the slice of [controller] state it renders, so streaming
/// tokens never rebuild banners, starters, or [ChatComposer].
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

  bool _isConnectionFailed(AISessionController ctrl) {
    final activeError = ctrl.error.value;
    final canShowConnectionFailed =
        showErrorBanner &&
        activeError != null &&
        ctrl.messages.value.isEmpty &&
        ctrl.pendingMessage.value == null &&
        !ctrl.isOpening.value;
    return canShowConnectionFailed &&
        (connectionFailedBuilder != null ||
            (errorBuilder == null &&
                (!ctrl.canSend ||
                    !ctrl.isConnected.value ||
                    ctrl.isOffline.value ||
                    ctrl.status.value != AIConversationStatus.error)));
  }

  @override
  Widget build(BuildContext context) {
    final aiTheme = AITheme.of(context);
    final effectiveStarters = starters;
    final effectiveStarterCards = starterCards;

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

    final Widget conversationFooter = footerBuilder != null
        ? AISessionBuilder(
            controller: controller,
            builder: (context, snapshot, _) => footerBuilder!(context, snapshot),
          )
        : _DefaultConversationFooter(controller: controller, showToolCalls: showToolCalls);

    final conversationView = AIConversationView(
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

    final body =
        _SessionSelector<({bool loading, bool failed, AgentsException? error, bool offline})>(
          controller: controller,
          select: (ctrl) {
            final hasMessages = ctrl.messages.value.isNotEmpty;
            final loading = ctrl.isOpening.value && !hasMessages && !ctrl.canSend;
            final failed = !loading && _isConnectionFailed(ctrl);
            return (
              loading: loading,
              failed: failed,
              error: failed ? ctrl.error.value : null,
              offline: failed && ctrl.isOffline.value,
            );
          },
          child: conversationView,
          builder: (context, state, conversationChild) {
            if (state.loading) {
              return connectingBuilder?.call(context) ??
                  const Center(child: CircularProgressIndicator.adaptive());
            }
            if (state.failed && state.error != null) {
              return connectionFailedBuilder?.call(context, state.error!, _retry) ??
                  AIErrorView(
                    error: state.error!,
                    isOffline: state.offline ? true : null,
                    onRetry: _retry,
                  );
            }
            return conversationChild!;
          },
        );

    final layout = Column(
      children: [
        if (topBarBuilder case final buildTopBar?)
          AISessionBuilder(
            controller: controller,
            builder: (context, snapshot, _) => buildTopBar(context, snapshot),
          ),
        if (headerBuilder case final buildHeader?)
          AISessionBuilder(
            controller: controller,
            builder: (context, snapshot, _) => buildHeader(context, snapshot),
          ),
        if (showReconnectingBanner)
          ValueListenableBuilder<bool>(
            valueListenable: controller.isReconnecting,
            builder: (context, reconnecting, _) {
              if (!reconnecting) return const SizedBox.shrink();
              if (reconnectingBuilder case final buildReconnecting?) {
                return AISessionBuilder(
                  controller: controller,
                  builder: (context, snapshot, _) => buildReconnecting(context, snapshot),
                );
              }
              return const _DefaultReconnectingBanner();
            },
          ),
        Expanded(child: body),
        if (effectiveStarters != null && effectiveStarters.isNotEmpty)
          _SessionSelector<bool>(
            controller: controller,
            select: (ctrl) =>
                ctrl.messages.value.isEmpty &&
                ctrl.pendingMessage.value == null &&
                !ctrl.isOpening.value &&
                ctrl.canSend &&
                !_isConnectionFailed(ctrl),
            builder: (context, show, _) {
              if (!show) return const SizedBox.shrink();
              if (startersBuilder case final buildStarters?) {
                return buildStarters(context, effectiveStarters, _sendStarter);
              }
              return AISuggestionsView(
                suggestions: effectiveStarters,
                onSuggestionSelected: _sendStarter,
              );
            },
          ),
        if (showErrorBanner)
          _SessionSelector<({bool suppressed, AgentsException? error, bool offline})>(
            controller: controller,
            select: (ctrl) {
              final suppressed = _isConnectionFailed(ctrl);
              final err = ctrl.error.value;
              final offline = ctrl.isOffline.value || (err != null && isOfflineError(err));
              return (
                suppressed: suppressed,
                error: suppressed ? null : err,
                offline: !suppressed && offline,
              );
            },
            builder: (context, state, _) {
              if (state.suppressed) return const SizedBox.shrink();
              final activeError = state.error;
              if (activeError != null && errorBuilder != null) {
                return errorBuilder!(context, activeError, _retry);
              }
              if (errorBuilder == null && state.offline) {
                return AIOfflineBanner(onRetry: _retry);
              }
              if (activeError != null) {
                return AIStatusBanner(
                  icon: Icons.error_outline_rounded,
                  message: activeError.message,
                  onAction: _retry,
                );
              }
              return const SizedBox.shrink();
            },
          ),
        if (composerBuilder case final buildComposer?)
          AISessionBuilder(
            controller: controller,
            builder: (context, snapshot, _) => buildComposer(context, snapshot),
          )
        else
          ChatComposer(
            session: controller,
            onVoicePressed: onVoicePressed,
            onPickAttachments: onPickAttachments,
            onDictate: onDictate,
            isDictating: isDictating,
          ),
      ],
    );

    final effectiveBg =
        backgroundColor ?? aiTheme.backgroundColor ?? Theme.of(context).scaffoldBackgroundColor;
    return ColoredBox(color: effectiveBg, child: layout);
  }
}

class _DefaultConversationFooter extends StatelessWidget {
  const _DefaultConversationFooter({required this.controller, required this.showToolCalls});

  final AISessionController controller;
  final bool showToolCalls;

  @override
  Widget build(BuildContext context) {
    return _SessionSelector<({List<AIToolCallUIState> calls, String? typingText})>(
      controller: controller,
      equals: (a, b) => a.typingText == b.typingText && listEquals(a.calls, b.calls),
      select: (ctrl) {
        final calls = _pendingFooterToolCalls(ctrl);
        String? activityText;
        if (ctrl.status.value.isAnswering) {
          activityText = ctrl.activity.value?.text;
          if (activityText == null && calls.isEmpty && !_latestTurnHasVisibleAssistant(ctrl)) {
            activityText = 'Thinking…';
          }
        }
        return (calls: calls, typingText: activityText);
      },
      builder: (context, state, _) {
        final hasCalls = state.calls.isNotEmpty;
        final typingText = state.typingText;
        if (hasCalls && typingText != null) {
          return Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              AIToolCallsPanel(toolCalls: state.calls, padding: const EdgeInsets.only(bottom: 8)),
              AITypingIndicatorView(text: typingText),
            ],
          );
        }
        if (hasCalls) {
          return AIToolCallsPanel(toolCalls: state.calls, padding: EdgeInsets.zero);
        }
        if (typingText != null) {
          return AITypingIndicatorView(text: typingText);
        }
        return const SizedBox.shrink();
      },
    );
  }

  List<AIToolCallUIState> _pendingFooterToolCalls(AISessionController ctrl) {
    final activeToolCalls = ctrl.activeToolCalls.value;
    if (!showToolCalls || activeToolCalls.isEmpty) return const [];
    final latestMessage = ctrl.messages.value.lastOrNull;
    if (latestMessage == null || latestMessage.parts.isEmpty) return activeToolCalls;
    final renderedIds = <String>{
      for (final part in latestMessage.parts)
        if (part.toolCall case final call?) call.id,
    };
    if (renderedIds.isEmpty) return activeToolCalls;
    return [
      for (final call in activeToolCalls)
        if (!renderedIds.contains(call.id)) call,
    ];
  }

  bool _latestTurnHasVisibleAssistant(AISessionController ctrl) {
    if (ctrl.pendingMessage.value != null) return false;
    final messages = ctrl.messages.value;
    for (var i = messages.length - 1; i >= 0; i--) {
      final msg = messages[i];
      if (msg.role == AIMessageRole.user) return false;
      if (msg.hasVisibleContent) return true;
    }
    return false;
  }
}

class _SessionSelector<T> extends StatefulWidget {
  const _SessionSelector({
    required this.controller,
    required this.select,
    required this.builder,
    this.equals,
    this.child,
  });

  final AISessionController controller;
  final T Function(AISessionController controller) select;
  final bool Function(T a, T b)? equals;
  final Widget Function(BuildContext context, T value, Widget? child) builder;
  final Widget? child;

  @override
  State<_SessionSelector<T>> createState() => _SessionSelectorState<T>();
}

class _SessionSelectorState<T> extends State<_SessionSelector<T>> {
  late T _value;

  @override
  void initState() {
    super.initState();
    _value = widget.select(widget.controller);
    widget.controller.addListener(_onChanged);
  }

  @override
  void didUpdateWidget(_SessionSelector<T> oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (!identical(oldWidget.controller, widget.controller)) {
      oldWidget.controller.removeListener(_onChanged);
      widget.controller.addListener(_onChanged);
    }
    _value = widget.select(widget.controller);
  }

  @override
  void dispose() {
    widget.controller.removeListener(_onChanged);
    super.dispose();
  }

  void _onChanged() {
    final next = widget.select(widget.controller);
    final same = widget.equals?.call(_value, next) ?? (_value == next);
    if (!same && mounted) {
      setState(() => _value = next);
    }
  }

  @override
  Widget build(BuildContext context) => widget.builder(context, _value, widget.child);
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
