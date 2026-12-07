import 'dart:async';
import 'dart:math' as math;

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter/scheduler.dart';
import 'package:stream_agents/src/chat/chat.dart';
import 'package:stream_agents/src/state/state.dart';

import 'ai_assistant_message_view.dart';
import 'ai_markdown_body.dart';
import 'ai_theme.dart';
import 'ai_tool_calls_panel.dart';
import 'ai_typing_indicator_view.dart';
import 'ai_user_message_view.dart';
import 'code_block_view.dart';

/// Top-down AI conversation transcript bound directly to an [AISessionController].
///
/// Groups messages into turns (each user message + the assistant replies following it), pins the
/// newest turn to the viewport height so newly sent prompts scroll cleanly to the top and replies
/// stream below without layout jitter, anchors older turns above a center sliver key so upward
/// pagination (`loadOlderMessages`) never shifts what is on screen, and displays a scroll-to-bottom
/// FAB whenever the user scrolls away from the latest turn.
class AIConversationView extends StatefulWidget {
  /// Creates an [AIConversationView] observing [controller].
  const AIConversationView({
    super.key,
    required this.controller,
    this.uiBuilder,
    this.fenceBuilder,
    this.mathBuilder,
    this.codeHighlighter,
    this.useDollarDelimitersForMath = false,
    this.userMessageBuilder,
    this.assistantMessageBuilder,
    this.replyActionsBuilder,
    this.onShare,
    this.onAttachmentTap,
    this.onTapLink,
    this.showToolCalls = true,
    this.showReplyActions = true,
    this.footer,
    this.emptyContent,
    this.padding = const EdgeInsets.fromLTRB(16, 12, 16, 16),
    this.scrollController,
  });

  /// Session controller providing messages, pending message, activity, ratings, approvals, and
  /// upward pagination.
  final AISessionController controller;

  /// Optional format-agnostic Generative UI builder for assistant replies carrying an
  /// [AIUIDocument].
  final AIUIBuilder? uiBuilder;

  /// Optional custom code-fence builder (for example charts) forwarded to `AIMarkdownBody`.
  final CodeFenceBuilder? fenceBuilder;

  /// Optional custom LaTeX math builder forwarded to `AIMarkdownBody`.
  final MathBuilder? mathBuilder;

  /// Optional syntax highlighter forwarded to `CodeBlockView`.
  final CodeHighlighter? codeHighlighter;

  /// Whether `$…$` and `$$…$$` are recognized as math delimiters.
  final bool useDollarDelimitersForMath;

  /// Optional custom builder replacing the default [AIUserMessageView].
  final Widget Function(BuildContext context, AIMessage message)? userMessageBuilder;

  /// Optional custom builder replacing the default [AIAssistantMessageView].
  final Widget Function(BuildContext context, AIMessage message, Widget defaultView)?
  assistantMessageBuilder;

  /// Optional custom builder replacing the default `AIReplyActionsView`.
  final Widget Function(BuildContext context, AIMessage message)? replyActionsBuilder;

  /// Optional share callback invoked when the user taps Share on an assistant reply.
  final ValueChanged<AIMessage>? onShare;

  /// Optional attachment tap handler.
  final ValueChanged<AIMessageAttachment>? onAttachmentTap;

  /// Optional markdown link tap handler.
  final MarkdownTapLinkCallback? onTapLink;

  /// Whether to render non-approval tool-call steps. Defaults to `true`.
  final bool showToolCalls;

  /// Whether to display reply action bars under finished assistant messages. Defaults to `true`.
  final bool showReplyActions;

  /// Optional footer widget displayed beneath the latest turn (or empty state).
  final Widget? footer;

  /// Optional widget shown centered when the conversation has no messages or pending message.
  final Widget? emptyContent;

  /// Space around the message turns.
  final EdgeInsets padding;

  /// Optional external [ScrollController].
  final ScrollController? scrollController;

  @override
  State<AIConversationView> createState() => _AIConversationViewState();
}

class _AIConversationViewState extends State<AIConversationView> {
  late ScrollController _scrollController;
  late bool _ownsScrollController;
  final _centerKey = UniqueKey();
  final _turnKeys = <String, GlobalKey>{};

  String? _anchorTurnId;
  String? _lastTurnId;
  bool _endInView = true;
  int _scrollGeneration = 0;

  @override
  void initState() {
    super.initState();
    _ownsScrollController = widget.scrollController == null;
    _scrollController = widget.scrollController ?? ScrollController();
    _scrollController.addListener(_onScroll);
    widget.controller.addListener(_onControllerChanged);
  }

  @override
  void didUpdateWidget(AIConversationView oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (!identical(oldWidget.controller, widget.controller)) {
      oldWidget.controller.removeListener(_onControllerChanged);
      widget.controller.addListener(_onControllerChanged);
      _anchorTurnId = null;
      _lastTurnId = null;
      _turnKeys.clear();
    }
    if (!identical(oldWidget.scrollController, widget.scrollController)) {
      _scrollController.removeListener(_onScroll);
      if (_ownsScrollController) _scrollController.dispose();
      _ownsScrollController = widget.scrollController == null;
      _scrollController = widget.scrollController ?? ScrollController();
      _scrollController.addListener(_onScroll);
    }
    if (oldWidget.padding.bottom != widget.padding.bottom &&
        _scrollController.hasClients &&
        _scrollController.position.maxScrollExtent - _scrollController.position.pixels <= 1) {
      _jumpToEnd();
    }
  }

  @override
  void dispose() {
    widget.controller.removeListener(_onControllerChanged);
    _scrollController.removeListener(_onScroll);
    if (_ownsScrollController) _scrollController.dispose();
    super.dispose();
  }

  void _onControllerChanged() {
    if (mounted) setState(() {});
  }

  void _onScroll() {
    if (!_scrollController.hasClients) return;
    final position = _scrollController.position;
    final inView = position.maxScrollExtent - position.pixels <= 28;
    if (inView != _endInView) {
      setState(() => _endInView = inView);
    }
    // Trigger upward pagination when the user scrolls near the top edge.
    if (position.pixels <= position.minScrollExtent + 120 &&
        widget.controller.hasOlderMessages.value &&
        !widget.controller.isLoadingOlderMessages.value) {
      unawaited(widget.controller.loadOlderMessages());
    }
  }

  void _afterFrame(VoidCallback callback) {
    SchedulerBinding.instance
      ..addPostFrameCallback((_) {
        if (mounted) callback();
      })
      ..ensureVisualUpdate();
  }

  void _jumpToEnd([int attempts = 3]) {
    final generation = _scrollGeneration;
    _afterFrame(() {
      if (!_scrollController.hasClients || generation != _scrollGeneration) return;
      final position = _scrollController.position;
      if (position.pixels != position.maxScrollExtent) {
        position.jumpTo(position.maxScrollExtent);
      }
      if (attempts > 1) _jumpToEnd(attempts - 1);
    });
  }

  void _scrollToBottomAnimated() {
    if (!_scrollController.hasClients) return;
    final target = _scrollController.position.maxScrollExtent;
    final reduceMotion = MediaQuery.maybeDisableAnimationsOf(context) ?? false;
    if (reduceMotion) {
      _scrollController.jumpTo(target);
    } else {
      unawaited(
        _scrollController.animateTo(
          target,
          duration: const Duration(milliseconds: 280),
          curve: Curves.easeOutCubic,
        ),
      );
    }
  }

  void _scrollTurnToTop(String turnId, {required bool animate, int attempts = 3}) {
    final generation = _scrollGeneration;
    _afterFrame(() {
      if (!_scrollController.hasClients || generation != _scrollGeneration) return;
      final turnContext = _turnKeys[turnId]?.currentContext;
      if (turnContext == null) {
        _jumpToEnd(1);
        if (attempts > 1) _scrollTurnToTop(turnId, animate: animate, attempts: attempts - 1);
        return;
      }
      unawaited(
        Scrollable.ensureVisible(
          turnContext,
          alignment: 0.0,
          duration: animate ? const Duration(milliseconds: 260) : Duration.zero,
          curve: Curves.easeOutCubic,
        ),
      );
    });
  }

  List<_TurnGroup> _groupTurns(List<AIMessage> messages, AIPendingMessage? pending) {
    final turns = <_TurnGroup>[];
    for (final message in messages) {
      if (message.role == AIMessageRole.user) {
        turns.add(_TurnGroup(id: message.id, user: message, replies: []));
      } else {
        if (!message.hasVisibleContent && !message.isGenerating) continue;
        if (turns.isEmpty) {
          turns.add(_TurnGroup(id: message.id, user: null, replies: [message]));
        } else {
          turns.last.replies.add(message);
        }
      }
    }
    if (pending != null) {
      turns.add(
        _TurnGroup(
          id: pending.id,
          user: AIMessage(
            id: pending.id,
            role: AIMessageRole.user,
            text: pending.text,
            attachments: pending.attachments,
          ),
          replies: const [],
          isPending: true,
        ),
      );
    }
    return turns;
  }

  Widget _buildTurnWidget(
    BuildContext context,
    _TurnGroup turn, {
    required bool isLatest,
    required double minLatestHeight,
    required bool showThinkingIndicator,
    required Widget? footer,
  }) {
    final ctrl = widget.controller;
    final key = _turnKeys.putIfAbsent(turn.id, GlobalKey.new);

    final children = <Widget>[
      if (turn.user case final userMsg?)
        widget.userMessageBuilder?.call(context, userMsg) ??
            AIUserMessageView(
              text: userMsg.text,
              attachments: userMsg.attachments,
              onAttachmentTap: widget.onAttachmentTap,
            ),
      for (final reply in turn.replies)
        if (reply.hasVisibleContent) _buildAssistantMessage(context, reply, ctrl),
      if (isLatest && showThinkingIndicator) const AITypingIndicatorView(text: 'Thinking…'),
      if (isLatest && footer != null) footer,
    ];

    Widget column = KeyedSubtree(
      key: key,
      child: Padding(
        padding: EdgeInsets.only(bottom: isLatest ? 0 : 20),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          spacing: 12,
          children: children,
        ),
      ),
    );

    if (isLatest && minLatestHeight > 0) {
      column = ConstrainedBox(
        constraints: BoxConstraints(minHeight: minLatestHeight),
        child: column,
      );
    }
    return column;
  }

  Widget _buildAssistantMessage(BuildContext context, AIMessage reply, AISessionController ctrl) {
    final defaultView = AIAssistantMessageView(
      message: reply,
      controller: ctrl,
      uiBuilder: widget.uiBuilder,
      mathBuilder: widget.mathBuilder,
      fenceBuilder: widget.fenceBuilder,
      codeHighlighter: widget.codeHighlighter,
      useDollarDelimitersForMath: widget.useDollarDelimitersForMath,
      showToolCalls: widget.showToolCalls,
      showReplyActions: widget.showReplyActions,
      replyActionsBuilder: widget.replyActionsBuilder,
      onShare: widget.onShare == null ? null : () => widget.onShare!(reply),
      onAttachmentTap: widget.onAttachmentTap,
      onTapLink: widget.onTapLink,
    );
    if (widget.assistantMessageBuilder case final custom?) {
      return custom(context, reply, defaultView);
    }
    return defaultView;
  }

  @override
  Widget build(BuildContext context) {
    final ctrl = widget.controller;
    final messages = ctrl.messages.value;
    final pending = ctrl.pendingMessage.value;
    final status = ctrl.status.value;
    final isLoadingOlder = ctrl.isLoadingOlderMessages.value;
    final turns = _groupTurns(messages, pending);

    // Maintain anchor & scroll behavior across updates.
    if (turns.isEmpty) {
      _anchorTurnId = null;
      _lastTurnId = null;
    } else {
      final newestId = turns.last.id;
      final wasEmpty = _lastTurnId == null;
      _anchorTurnId ??= turns.first.id;
      if (!turns.any((t) => t.id == _anchorTurnId)) {
        _anchorTurnId = turns.first.id;
      }
      if (newestId != _lastTurnId) {
        final isNewUserPrompt = !wasEmpty && (turns.last.user != null || turns.last.isPending);
        _lastTurnId = newestId;
        if (wasEmpty) {
          _jumpToEnd();
        } else if (isNewUserPrompt) {
          final reduceMotion = MediaQuery.maybeDisableAnimationsOf(context) ?? false;
          _scrollTurnToTop(newestId, animate: !reduceMotion);
        }
      }
    }

    // Prune stale GlobalKeys.
    final activeIds = {for (final t in turns) t.id};
    _turnKeys.removeWhere((id, _) => !activeIds.contains(id));

    if (turns.isEmpty) {
      return AIShowToolCalls(
        showToolCalls: widget.showToolCalls,
        child: Padding(
          padding: widget.padding,
          child: Column(
            children: [
              Expanded(child: Center(child: widget.emptyContent ?? const SizedBox.shrink())),
              ?widget.footer,
            ],
          ),
        ),
      );
    }

    final latestTurn = turns.last;
    final latestHasVisibleAssistant = latestTurn.replies.any((r) => r.hasVisibleContent);
    final showThinking = status.isAnswering && !latestHasVisibleAssistant && widget.footer == null;

    final anchorIndex = turns.indexWhere((t) => t.id == _anchorTurnId);
    final split = anchorIndex < 0 ? 0 : anchorIndex;
    final olderTurns = turns.sublist(0, split);
    final newerTurns = turns.sublist(split);

    return AIShowToolCalls(
      showToolCalls: widget.showToolCalls,
      child: LayoutBuilder(
        builder: (context, constraints) {
          final viewportHeight = constraints.maxHeight.isFinite ? constraints.maxHeight : 0.0;
          final minLatestHeight = turns.length > 1
              ? math.max(0.0, viewportHeight - widget.padding.top - widget.padding.bottom)
              : 0.0;

          final aiTheme = AITheme.of(context);
          final scrollView = NotificationListener<ScrollStartNotification>(
            onNotification: (notification) {
              if (notification.dragDetails != null) _scrollGeneration++;
              return false;
            },
            child: CustomScrollView(
              controller: _scrollController,
              center: _centerKey,
              anchor: 0.0,
              slivers: [
                if (olderTurns.isNotEmpty)
                  SliverPadding(
                    padding: EdgeInsets.fromLTRB(widget.padding.left, 0, widget.padding.right, 0),
                    sliver: SliverList.builder(
                      itemCount: olderTurns.length,
                      itemBuilder: (context, reverseIndex) {
                        final turn = olderTurns[olderTurns.length - 1 - reverseIndex];
                        return _buildTurnWidget(
                          context,
                          turn,
                          isLatest: false,
                          minLatestHeight: 0,
                          showThinkingIndicator: false,
                          footer: null,
                        );
                      },
                    ),
                  ),
                if (isLoadingOlder)
                  const SliverToBoxAdapter(
                    child: Padding(
                      padding: EdgeInsets.symmetric(vertical: 12),
                      child: Center(
                        child: SizedBox.square(
                          dimension: 18,
                          child: CircularProgressIndicator.adaptive(strokeWidth: 2),
                        ),
                      ),
                    ),
                  ),
                SliverPadding(
                  key: _centerKey,
                  padding: widget.padding,
                  sliver: SliverList.builder(
                    itemCount: newerTurns.length,
                    itemBuilder: (context, index) {
                      final turn = newerTurns[index];
                      final isLatest = index == newerTurns.length - 1;
                      return _buildTurnWidget(
                        context,
                        turn,
                        isLatest: isLatest,
                        minLatestHeight: minLatestHeight,
                        showThinkingIndicator: showThinking,
                        footer: isLatest ? widget.footer : null,
                      );
                    },
                  ),
                ),
              ],
            ),
          );

          return Stack(
            children: [
              scrollView,
              if (!_endInView)
                Positioned(
                  right: 16,
                  bottom: math.max(12.0, widget.padding.bottom),
                  child: FloatingActionButton.small(
                    heroTag: null,
                    tooltip: 'Scroll to bottom',
                    backgroundColor: aiTheme.surfaceColor ?? Theme.of(context).colorScheme.surface,
                    foregroundColor:
                        aiTheme.textPrimaryColor ?? Theme.of(context).colorScheme.onSurface,
                    elevation: 2,
                    onPressed: _scrollToBottomAnimated,
                    child: const Icon(Icons.keyboard_arrow_down_rounded),
                  ),
                ),
            ],
          );
        },
      ),
    );
  }
}

final class _TurnGroup {
  _TurnGroup({required this.id, required this.user, required this.replies, this.isPending = false});

  final String id;
  final AIMessage? user;
  final List<AIMessage> replies;
  final bool isPending;
}
