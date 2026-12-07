import 'dart:async';

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:stream_agents/src/chat/chat.dart';
import 'package:stream_agents/src/state/state.dart';
import 'package:stream_agents_core/stream_agents_core.dart';
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';

import '_stream_theme_scope.dart';
import 'agent_builders.dart';
import 'agent_error_view.dart';
import 'agent_math_view.dart';
import 'agent_sources_row.dart';
import 'agent_starter_grid.dart';
import 'agent_tool_calls_panel.dart';

Widget _defaultMathBuilder(BuildContext context, AIMathProps props) =>
    AgentMathView(tex: props.tex, isDisplay: !props.inline, style: props.style);

Widget _defaultAssistantMessageBuilder(BuildContext context, AIAssistantMessageProps props) {
  final view = AIAssistantMessageView(
    text: props.text,
    isGenerating: props.isGenerating,
    parts: props.parts,
    attachments: props.attachments,
    approver: props.approver,
    reasoningText: props.message.reasoningText,
    onAttachmentTap: props.onAttachmentTap,
    onTapLink: props.onTapLink,
  );
  if (props.message case final AgentMessage agentMessage when agentMessage.sources.isNotEmpty) {
    final onTapLink = props.onTapLink;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      mainAxisSize: MainAxisSize.min,
      spacing: 8,
      children: [
        view,
        AgentSourcesRow(
          sources: agentMessage.sources,
          onSourceTap: onTapLink == null
              ? null
              : (source) => onTapLink(source.title, source.url, source.citation ?? source.title),
        ),
      ],
    );
  }
  return view;
}

Widget _hiddenToolCallBuilder(BuildContext context, AIToolCallProps props) {
  final status = props.call.status;
  if (status == AIToolCallStatus.awaitingApproval ||
      status == AIToolCallStatus.awaitingAuthorization) {
    return AIToolCallView(call: props.call);
  }
  return AIMessagePartsView.hidden;
}

final List<StreamComponentBuilderExtension<Object>> _defaultComponentBuilders =
    streamAIComponentBuilders(
      math: _defaultMathBuilder,
      assistantMessage: _defaultAssistantMessageBuilder,
    ).toList(growable: false);

final List<StreamComponentBuilderExtension<Object>> _hiddenToolCallBuilders =
    streamAIComponentBuilders(toolCall: _hiddenToolCallBuilder).toList(growable: false);

/// Drop-in chat screen powered by an [AISessionController] and [AIConversationView].
///
/// Renders the conversation transcript, typing activity, live tool calls, optional starter
/// suggestions or starter cards, reconnecting/offline/error views, and a message composer with an
/// optional voice handoff button. Every visual region can be customized via slot builders while
/// keeping state management inside [controller].
///
/// Works out of the box inside a plain [MaterialApp] without requiring manual [StreamTheme]
/// registration.
class AgentChatView extends StatelessWidget {
  /// Creates an [AgentChatView] driven by [controller].
  const AgentChatView({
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
    this.uiHost,
    this.showReconnectingBanner = true,
    this.showErrorBanner = true,
    this.showToolCalls = true,
    this.componentBuilders,
    this.enableSpeechToText = false,
    this.padding = const EdgeInsets.fromLTRB(16, 0, 16, 16),
    this.onAttachmentTap,
    this.onTapLink,
  });

  /// Session controller managing the conversation, composer, connection status, and errors.
  final AISessionController controller;

  /// Optional quick-reply starter prompts shown above the composer while the conversation is
  /// empty. Tapping a starter sends it through [AISessionController.send].
  final List<String>? starters;

  /// Optional builder replacing the default [AISuggestionsView] strip shown for [starters].
  ///
  /// Receives the current [starters] list and a callback that sends the chosen prompt through
  /// [AISessionController.send].
  final Widget Function(BuildContext context, List<String> starters, ValueChanged<String> onSelect)?
  startersBuilder;

  /// Optional rich onboarding starter cards rendered inside the empty conversation area via
  /// [AgentStarterGrid] when [emptyBuilder] is `null`.
  ///
  /// Tapping a starter card sends [AgentStarter.prompt] through [AISessionController.send].
  final List<AgentStarter>? starterCards;

  /// Optional background color wrapping the chat view.
  ///
  /// When non-null, wraps the view in a [ColoredBox] (supporting [Colors.transparent] cleanly over
  /// custom gradients or backdrops).
  final Color? backgroundColor;

  /// Optional top bar widget placed at the very top of the chat view above [headerBuilder].
  ///
  /// Receives the live [AISessionSnapshot] (including [AISessionSnapshot.hasMessages]).
  final Widget Function(BuildContext context, AISessionSnapshot snapshot)? topBarBuilder;

  /// Optional builder for the centered empty state when the conversation has no messages.
  final WidgetBuilder? emptyBuilder;

  /// Optional header widget placed above the conversation list.
  final Widget Function(BuildContext context, AISessionSnapshot snapshot)? headerBuilder;

  /// Optional footer widget placed beneath the latest turn (or empty state) inside
  /// [AIConversationView].
  ///
  /// When omitted, displays [AgentToolCallsPanel] for active tool calls not yet rendered on the
  /// latest message and [AITypingIndicatorView] while the agent reports live activity.
  final Widget Function(BuildContext context, AISessionSnapshot snapshot)? footerBuilder;

  /// Optional builder displayed while the initial session is opening with no messages yet.
  ///
  /// Defaults to a centered [CircularProgressIndicator.adaptive].
  final WidgetBuilder? connectingBuilder;

  /// Optional full-screen connection failure builder shown when initial session open fails with
  /// zero messages and [showErrorBanner] is `true`.
  final Widget Function(BuildContext context, AgentsException error, VoidCallback retry)?
  connectionFailedBuilder;

  /// Optional custom error banner builder invoked when [showErrorBanner] is `true` and an error
  /// is active.
  final Widget Function(BuildContext context, AgentsException error, VoidCallback retry)?
  errorBuilder;

  /// Optional custom composer replacing the default [AgentComposer] bar.
  final Widget Function(BuildContext context, AISessionSnapshot snapshot)? composerBuilder;

  /// Optional custom reconnecting banner builder invoked when [showReconnectingBanner] is `true`
  /// and [AISessionSnapshot.isReconnecting] is `true`.
  final Widget Function(BuildContext context, AISessionSnapshot snapshot)? reconnectingBuilder;

  /// Optional callback invoked when the user taps the voice handoff button beside the composer.
  ///
  /// When `null`, no voice button is shown.
  final VoidCallback? onVoicePressed;

  /// Optional generated UI host forwarded to [AIConversationView].
  ///
  /// Defaults to [AISessionController.uiHost].
  final AIUIHost? uiHost;

  /// Whether to display a reconnecting status banner when the session socket drops.
  final bool showReconnectingBanner;

  /// Whether to display error and offline feedback when session or send errors occur.
  final bool showErrorBanner;

  /// Whether to render tool-call panels and non-approval tool-call rows in the transcript.
  ///
  /// Defaults to `true`. When `false`, hides [AgentToolCallsPanel] via [AgentShowToolCalls] and
  /// omits non-approval [AIToolCallView] rows while preserving approval and authorization prompts.
  final bool showToolCalls;

  /// Optional Stream component builder extensions merged with SDK defaults (`AgentMathView`,
  /// [AgentSourcesRow], and [showToolCalls]) and any enclosing [StreamComponentFactory].
  final Iterable<StreamComponentBuilderExtension<Object>>? componentBuilders;

  /// Whether the default [AgentComposer] enables built-in speech-to-text dictation.
  final bool enableSpeechToText;

  /// Content padding forwarded to [AIConversationView].
  final EdgeInsets padding;

  /// Optional attachment tap handler forwarded to [AIConversationView].
  final ValueChanged<AIMessageAttachment>? onAttachmentTap;

  /// Optional markdown link tap handler forwarded to [AIConversationView].
  final MarkdownTapLinkCallback? onTapLink;

  AgentsException? _resolveError(AISessionSnapshot snapshot) {
    if (snapshot.error case final sessionError?) return sessionError;
    final conversationError = snapshot.conversation.error;
    if (conversationError == null) return null;
    // ignore: invalid_use_of_internal_member
    return AgentsException.reporting(conversationError);
  }

  void _sendStarter(String text) => unawaited(controller.send(text));

  void _retry(AISessionSnapshot snapshot) {
    if (snapshot.conversation.error != null) {
      snapshot.conversation.retry();
      return;
    }
    unawaited(controller.retryOpen());
  }

  List<AgentToolCallUIState> _pendingFooterToolCalls(AISessionSnapshot snapshot) {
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
    return EnsureStreamTheme(
      child: _AgentComponentScope(
        showToolCalls: showToolCalls,
        componentBuilders: componentBuilders,
        child: AgentSessionBuilder(
          controller: controller,
          builder: (context, snapshot, _) {
            final conversation = snapshot.conversation;
            final activeError = _resolveError(snapshot);
            final activity = conversation.activity;
            final effectiveStarters = starters;
            final effectiveStarterCards = starterCards;
            final showStarters =
                effectiveStarters != null &&
                effectiveStarters.isNotEmpty &&
                !snapshot.hasMessages &&
                conversation.pendingMessage == null &&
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
                  AgentToolCallsPanel(
                    toolCalls: footerToolCalls,
                    padding: const EdgeInsets.only(bottom: 8),
                  ),
                  AITypingIndicatorView(text: activity!.text!),
                ],
              );
            } else if (footerToolCalls.isNotEmpty) {
              conversationFooter = AgentToolCallsPanel(
                toolCalls: footerToolCalls,
                padding: EdgeInsets.zero,
              );
            } else if (showTyping) {
              conversationFooter = AITypingIndicatorView(text: activity!.text!);
            } else {
              conversationFooter = null;
            }

            final showInitialLoader =
                snapshot.isOpening && !snapshot.hasMessages && !snapshot.canSend;

            final canShowConnectionFailed =
                showErrorBanner &&
                activeError != null &&
                !snapshot.hasMessages &&
                conversation.pendingMessage == null &&
                !snapshot.isOpening;
            final showConnectionFailed =
                canShowConnectionFailed &&
                (connectionFailedBuilder != null ||
                    (errorBuilder == null &&
                        (!snapshot.canSend ||
                            !snapshot.isConnected ||
                            snapshot.isOffline ||
                            (snapshot.error != null && conversation.error == null))));

            final Widget? emptyContent;
            if (emptyBuilder case final buildEmpty?) {
              emptyContent = buildEmpty(context);
            } else if (effectiveStarterCards != null && effectiveStarterCards.isNotEmpty) {
              emptyContent = Center(
                child: SingleChildScrollView(
                  child: AgentStarterGrid(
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
                  connectionFailedBuilder?.call(context, activeError, () => _retry(snapshot)) ??
                  AgentErrorView(
                    error: activeError,
                    isOffline: snapshot.isOffline ? true : null,
                    onRetry: () => _retry(snapshot),
                  );
            } else {
              bodyContent = AIConversationView.conversation(
                conversation: conversation,
                ui: uiHost ?? controller.uiHost,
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
              errorBanner = errorBuilder!(context, activeError, () => _retry(snapshot));
            } else if (errorBuilder == null &&
                (snapshot.isOffline || (activeError != null && isOfflineError(activeError)))) {
              errorBanner = AgentOfflineBanner(onRetry: () => _retry(snapshot));
            } else if (activeError != null) {
              errorBanner = AgentStatusBanner(
                icon: Icons.error_outline_rounded,
                message: activeError.message,
                onAction: () => _retry(snapshot),
              );
            } else {
              errorBanner = null;
            }

            Widget layout = Column(
              children: [
                if (topBarBuilder case final buildTopBar?) buildTopBar(context, snapshot),
                if (headerBuilder case final buildHeader?) buildHeader(context, snapshot),
                if (showReconnectingBanner && snapshot.isReconnecting)
                  reconnectingBuilder?.call(context, snapshot) ??
                      const _DefaultReconnectingBanner(),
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
                  AgentComposer(
                    controller: controller,
                    enableSpeechToText: enableSpeechToText,
                    onVoicePressed: onVoicePressed,
                    enabled: snapshot.canSend,
                  ),
              ],
            );

            final effectiveBg = backgroundColor ?? context.streamColorScheme.backgroundApp;
            return ColoredBox(color: effectiveBg, child: layout);
          },
        ),
      ),
    );
  }
}

/// Standalone composable message list backed by [AISessionController] and [AIConversationView].
///
/// Wraps [AIConversationView.conversation] with [EnsureStreamTheme], [AgentShowToolCalls], and
/// merged SDK component builders (`AgentMathView`, [AgentSourcesRow], and [showToolCalls]) so
/// custom chat screens can compose their own chrome around the transcript without duplicating
/// Stream theme or component wiring.
class AgentMessageList extends StatelessWidget {
  /// Creates an [AgentMessageList] bound to [controller].
  const AgentMessageList({
    super.key,
    required this.controller,
    this.uiHost,
    this.footer,
    this.emptyContent,
    this.padding = const EdgeInsets.fromLTRB(16, 0, 16, 16),
    this.showToolCalls = true,
    this.componentBuilders,
    this.onAttachmentTap,
    this.onTapLink,
  });

  /// Session controller whose [AISessionController.conversation] provides the transcript.
  final AISessionController controller;

  /// Optional generated UI host forwarded to [AIConversationView].
  ///
  /// Defaults to [AISessionController.uiHost].
  final AIUIHost? uiHost;

  /// Optional footer widget displayed beneath the latest message (or empty state).
  final Widget? footer;

  /// Optional widget displayed when the conversation has no messages.
  final Widget? emptyContent;

  /// Content padding forwarded to [AIConversationView].
  final EdgeInsets padding;

  /// Whether to render tool-call panels and non-approval tool-call rows in the transcript.
  final bool showToolCalls;

  /// Optional Stream component builder extensions merged with SDK defaults and any ancestor
  /// [StreamComponentFactory].
  final Iterable<StreamComponentBuilderExtension<Object>>? componentBuilders;

  /// Optional attachment tap handler forwarded to [AIConversationView].
  final ValueChanged<AIMessageAttachment>? onAttachmentTap;

  /// Optional markdown link tap handler forwarded to [AIConversationView].
  final MarkdownTapLinkCallback? onTapLink;

  @override
  Widget build(BuildContext context) {
    return EnsureStreamTheme(
      child: _AgentComponentScope(
        showToolCalls: showToolCalls,
        componentBuilders: componentBuilders,
        child: AIConversationView.conversation(
          conversation: controller.conversation,
          ui: uiHost ?? controller.uiHost,
          footer: footer,
          emptyContent: emptyContent,
          padding: padding,
          onAttachmentTap: onAttachmentTap,
          onTapLink: onTapLink,
        ),
      ),
    );
  }
}

/// Standalone composable chat composer backed by [AISessionController] and [ChatComposer].
///
/// Pairs [ChatComposer.conversation] with an optional circular voice handoff button and
/// [EnsureStreamTheme] so custom screens can embed the standard Stream Agents composer anywhere.
class AgentComposer extends StatelessWidget {
  /// Creates an [AgentComposer] bound to [controller].
  const AgentComposer({
    super.key,
    required this.controller,
    this.enableSpeechToText = false,
    this.onVoicePressed,
    this.leading,
    this.trailing,
    this.hintText,
    this.focusNode,
    this.minLines = 1,
    this.maxLines = 8,
    this.textInputAction = TextInputAction.newline,
    this.allowSendWhileGenerating = false,
    this.enabled,
    this.safeArea = true,
  });

  /// Session controller whose [AISessionController.conversation] powers sending and stopping.
  final AISessionController controller;

  /// Whether the underlying [ChatComposer] enables built-in speech-to-text dictation.
  final bool enableSpeechToText;

  /// Optional callback invoked when the user taps the circular voice handoff button.
  ///
  /// When `null`, no voice button is shown.
  final VoidCallback? onVoicePressed;

  /// Optional widget placed before the composer input row.
  final Widget? leading;

  /// Optional widget placed after the composer input row and before the optional voice button.
  final Widget? trailing;

  /// Optional placeholder hint text forwarded to [ChatComposer.conversation].
  final String? hintText;

  /// Optional focus node forwarded to [ChatComposer.conversation].
  final FocusNode? focusNode;

  /// Minimum visible text lines. Defaults to `1`.
  final int minLines;

  /// Maximum visible text lines. Defaults to `8`.
  final int maxLines;

  /// Keyboard action button type. Defaults to [TextInputAction.newline].
  final TextInputAction textInputAction;

  /// Whether sending is allowed while the agent is still generating a reply.
  final bool allowSendWhileGenerating;

  /// Optional explicit enabled override.
  ///
  /// When `null`, automatically follows [AISessionController.canSend].
  final bool? enabled;

  /// Whether to wrap the composer in a bottom [SafeArea]. Defaults to `true`.
  final bool safeArea;

  Widget _buildRow(BuildContext context, bool isEnabled) {
    final composer = ChatComposer.conversation(
      conversation: controller.conversation,
      focusNode: focusNode,
      hintText: hintText,
      minLines: minLines,
      maxLines: maxLines,
      textInputAction: textInputAction,
      enableSpeechToText: enableSpeechToText,
      allowSendWhileGenerating: allowSendWhileGenerating,
    );

    final Widget row;
    if (leading == null && trailing == null && onVoicePressed == null) {
      row = composer;
    } else {
      row = Row(
        crossAxisAlignment: CrossAxisAlignment.center,
        children: [
          ?leading,
          Expanded(child: composer),
          ?trailing,
          if (onVoicePressed case final voiceCallback?) _buildVoiceButton(context, voiceCallback),
        ],
      );
    }

    Widget content = IgnorePointer(
      ignoring: !isEnabled,
      child: Opacity(opacity: isEnabled ? 1 : 0.5, child: row),
    );
    if (safeArea) {
      content = SafeArea(top: false, child: content);
    }
    return content;
  }

  Widget _buildVoiceButton(BuildContext context, VoidCallback onPressed) {
    final isDark = Theme.of(context).brightness == Brightness.dark;
    return Padding(
      padding: EdgeInsets.only(right: context.streamSpacing.md),
      child: Material(
        color: isDark ? const Color(0xFFFFFFFF) : const Color(0xFF1A1B25),
        shape: const CircleBorder(),
        clipBehavior: Clip.antiAlias,
        child: IconButton(
          tooltip: 'Start voice',
          icon: Icon(
            Icons.graphic_eq_rounded,
            color: isDark ? const Color(0xFF000000) : const Color(0xFFFFFFFF),
          ),
          onPressed: onPressed,
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    return EnsureStreamTheme(
      child: enabled != null
          ? Builder(builder: (context) => _buildRow(context, enabled!))
          : ListenableBuilder(
              listenable: controller,
              builder: (context, _) => _buildRow(context, controller.canSend),
            ),
    );
  }
}

class _AgentComponentScope extends StatelessWidget {
  const _AgentComponentScope({
    required this.showToolCalls,
    required this.componentBuilders,
    required this.child,
  });

  final bool showToolCalls;
  final Iterable<StreamComponentBuilderExtension<Object>>? componentBuilders;
  final Widget child;

  @override
  Widget build(BuildContext context) {
    final overrides = [if (!showToolCalls) ..._hiddenToolCallBuilders, ...?componentBuilders];
    return AgentShowToolCalls(
      showToolCalls: showToolCalls,
      child: wrapMergedComponentFactory(
        context,
        defaults: _defaultComponentBuilders,
        overrides: overrides,
        child: child,
      ),
    );
  }
}

class _DefaultReconnectingBanner extends StatelessWidget {
  const _DefaultReconnectingBanner();

  @override
  Widget build(BuildContext context) {
    final colors = context.streamColorScheme;
    final textTheme = context.streamTextTheme;
    return Semantics(
      liveRegion: true,
      child: Container(
        width: double.infinity,
        color: colors.backgroundSurfaceSubtle,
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
              style: textTheme.captionDefault.copyWith(color: colors.textSecondary),
            ),
          ],
        ),
      ),
    );
  }
}
