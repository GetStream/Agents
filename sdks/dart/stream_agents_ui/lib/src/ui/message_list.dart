import 'dart:async';
import 'dart:math' as math;

import 'package:flutter/foundation.dart';
// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter/scheduler.dart';
import 'package:stream_agents_ui/src/chat/chat.dart';
import 'package:stream_agents_ui/src/state/state.dart';

import 'assistant_message_item.dart';
import 'ai_markdown_body.dart';
import 'ai_theme.dart';
import 'tool_calls_panel.dart';
import 'ai_typing_indicator_view.dart';
import 'user_message_item.dart';
import 'code_block_view.dart';
import 'generative_ui/ai_ui_host.dart';

/// Top-down AI conversation transcript bound directly to an [AgentSessionController].
///
/// Groups messages into turns (each user message + the assistant replies following it), pins the
/// newest turn to the viewport height so newly sent prompts scroll cleanly to the top and replies
/// stream below without layout jitter, anchors older turns above a center sliver key so upward
/// pagination (`loadOlderMessages`) never shifts what is on screen, isolates completed turns and
/// messages from streaming rebuilds, and displays a scroll-to-bottom FAB whenever the user scrolls
/// away from the latest turn.
class MessageList extends StatefulWidget {
  /// Creates an [MessageList] observing [controller].
  const MessageList({
    super.key,
    required this.controller,
    this.uiBuilder,
    this.ui,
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
  final AgentSessionController controller;

  /// Optional format-agnostic Generative UI builder for assistant replies carrying an
  /// [AIUIDocument].
  final AIUIBuilder? uiBuilder;

  /// Optional host that draws replies' generated UI when [uiBuilder] builds nothing. The list
  /// passes it the conversation's messages ([AIUIHost.receive]) each time they change.
  final AIUIHost? ui;

  /// Optional custom code-fence builder (for example charts) forwarded to `AIMarkdownBody`.
  final CodeFenceBuilder? fenceBuilder;

  /// Optional custom LaTeX math builder forwarded to `AIMarkdownBody`.
  final MathBuilder? mathBuilder;

  /// Optional syntax highlighter forwarded to `CodeBlockView`.
  final CodeHighlighter? codeHighlighter;

  /// Whether `$…$` and `$$…$$` are recognized as math delimiters.
  final bool useDollarDelimitersForMath;

  /// Optional custom builder replacing the default [UserMessageItem].
  final Widget Function(BuildContext context, AIMessage message)? userMessageBuilder;

  /// Optional custom builder replacing the default [AssistantMessageItem].
  final Widget Function(BuildContext context, AIMessage message, Widget defaultView)?
  assistantMessageBuilder;

  /// Optional custom builder replacing the default `AIReplyActionsView`.
  final Widget Function(BuildContext context, AIMessage message)? replyActionsBuilder;

  /// Optional share callback invoked when the user taps Share on an assistant reply.
  final ValueChanged<AIMessage>? onShare;

  /// Optional attachment tap handler.
  final ValueChanged<MessageAttachment>? onAttachmentTap;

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
  State<MessageList> createState() => _MessageListState();
}

class _MessageListState extends State<MessageList> {
  late ScrollController _scrollController;
  late bool _ownsScrollController;
  late Listenable _transcriptListenable;
  final _centerKey = UniqueKey();
  final _turnKeys = <String, GlobalKey>{};
  final _endInView = ValueNotifier<bool>(true);

  /// Cached built widgets for completed turns and unchanged messages so streaming tokens only
  /// rebuild the actively generating message.
  final _turnCache = <String, ({AIMessage? user, List<AIMessage> replies, Widget widget})>{};
  final _messageCache = <String, ({AIMessage message, Widget widget})>{};

  String? _anchorTurnId;
  String? _lastTurnId;
  int _scrollGeneration = 0;

  Listenable _buildTranscriptListenable(AgentSessionController ctrl) => Listenable.merge([
    ctrl.messages,
    ctrl.pendingMessage,
    ctrl.status,
    ctrl.isLoadingOlderMessages,
  ]);

  @override
  void initState() {
    super.initState();
    _ownsScrollController = widget.scrollController == null;
    _scrollController = widget.scrollController ?? ScrollController();
    _scrollController.addListener(_onScroll);
    _transcriptListenable = _buildTranscriptListenable(widget.controller);
    _transcriptListenable.addListener(_onTranscriptChanged);
    widget.controller.messages.addListener(_passMessagesToUI);
    _passMessagesToUI();
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    _clearCaches();
  }

  @override
  void didUpdateWidget(MessageList oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (!identical(oldWidget.controller, widget.controller)) {
      oldWidget.controller.messages.removeListener(_passMessagesToUI);
      widget.controller.messages.addListener(_passMessagesToUI);
      _transcriptListenable.removeListener(_onTranscriptChanged);
      _transcriptListenable = _buildTranscriptListenable(widget.controller);
      _transcriptListenable.addListener(_onTranscriptChanged);
      _anchorTurnId = null;
      _lastTurnId = null;
      _turnKeys.clear();
      _clearCaches();
    } else if (_configChanged(oldWidget)) {
      _clearCaches();
    }
    if (!identical(oldWidget.controller, widget.controller) || oldWidget.ui != widget.ui) {
      _passMessagesToUI();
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

  bool _configChanged(MessageList oldWidget) =>
      oldWidget.uiBuilder != widget.uiBuilder ||
      oldWidget.ui != widget.ui ||
      oldWidget.fenceBuilder != widget.fenceBuilder ||
      oldWidget.mathBuilder != widget.mathBuilder ||
      oldWidget.codeHighlighter != widget.codeHighlighter ||
      oldWidget.useDollarDelimitersForMath != widget.useDollarDelimitersForMath ||
      oldWidget.userMessageBuilder != widget.userMessageBuilder ||
      oldWidget.assistantMessageBuilder != widget.assistantMessageBuilder ||
      oldWidget.replyActionsBuilder != widget.replyActionsBuilder ||
      oldWidget.onShare != widget.onShare ||
      oldWidget.onAttachmentTap != widget.onAttachmentTap ||
      oldWidget.onTapLink != widget.onTapLink ||
      oldWidget.showToolCalls != widget.showToolCalls ||
      oldWidget.showReplyActions != widget.showReplyActions;

  void _clearCaches() {
    _turnCache.clear();
    _messageCache.clear();
  }

  void _passMessagesToUI() => widget.ui?.receive(widget.controller.messages.value);

  @override
  void dispose() {
    widget.controller.messages.removeListener(_passMessagesToUI);
    _transcriptListenable.removeListener(_onTranscriptChanged);
    _scrollController.removeListener(_onScroll);
    if (_ownsScrollController) _scrollController.dispose();
    _endInView.dispose();
    super.dispose();
  }

  void _onTranscriptChanged() {
    if (mounted) setState(() {});
  }

  void _onScroll() {
    if (!_scrollController.hasClients) return;
    final position = _scrollController.position;
    final inView = position.maxScrollExtent - position.pixels <= 28;
    if (inView != _endInView.value) {
      _endInView.value = inView;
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
          duration: animate ? const Duration(milliseconds: 260) : Duration.zero,
          curve: Curves.easeOutCubic,
        ),
      );
    });
  }

  List<_TurnGroup> _groupTurns(List<AIMessage> messages, AIPendingMessage? pending) {
    final turns = <_TurnGroup>[];
    for (final message in messages) {
      if (message.role == MessageRole.user) {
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
            role: MessageRole.user,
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

  Widget _cachedUserMessage(BuildContext context, AIMessage userMsg) {
    final cached = _messageCache[userMsg.id];
    if (cached != null && cached.message == userMsg) return cached.widget;

    final built = KeyedSubtree(
      key: ValueKey<String>(userMsg.id),
      child:
          widget.userMessageBuilder?.call(context, userMsg) ??
          UserMessageItem(
            text: userMsg.text,
            attachments: userMsg.attachments,
            onAttachmentTap: widget.onAttachmentTap,
          ),
    );
    _messageCache[userMsg.id] = (message: userMsg, widget: built);
    return built;
  }

  Widget _cachedAssistantMessage(
    BuildContext context,
    AIMessage reply,
    AgentSessionController ctrl,
  ) {
    final cached = _messageCache[reply.id];
    if (cached != null && cached.message == reply) return cached.widget;

    final defaultView = AssistantMessageItem(
      message: reply,
      controller: ctrl,
      uiBuilder: widget.uiBuilder,
      ui: widget.ui,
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
    final inner = widget.assistantMessageBuilder?.call(context, reply, defaultView) ?? defaultView;
    final built = KeyedSubtree(key: ValueKey<String>(reply.id), child: inner);
    _messageCache[reply.id] = (message: reply, widget: built);
    return built;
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

    // The turn keeps one shape whether it is the latest or not, so its element, and the state of
    // what it shows (a reply's UI, say), moves with its key when a newer turn arrives.
    Widget turnView({required double bottom, List<Widget> trailing = const []}) => KeyedSubtree(
      key: key,
      child: RepaintBoundary(
        child: Padding(
          padding: EdgeInsets.only(bottom: bottom),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            spacing: 12,
            children: [
              if (turn.user case final userMsg?) _cachedUserMessage(context, userMsg),
              for (final reply in turn.replies)
                if (reply.hasVisibleContent) _cachedAssistantMessage(context, reply, ctrl),
              ...trailing,
            ],
          ),
        ),
      ),
    );

    if (!isLatest) {
      final cached = _turnCache[turn.id];
      if (cached != null && cached.user == turn.user && listEquals(cached.replies, turn.replies)) {
        return cached.widget;
      }

      final built = turnView(bottom: 20);
      _turnCache[turn.id] = (
        user: turn.user,
        replies: List<AIMessage>.of(turn.replies),
        widget: built,
      );
      return built;
    }

    Widget column = turnView(
      bottom: 0,
      trailing: [if (showThinkingIndicator) const AITypingIndicatorView(), ?footer],
    );

    if (minLatestHeight > 0) {
      column = ConstrainedBox(
        constraints: BoxConstraints(minHeight: minLatestHeight),
        child: column,
      );
    }
    return column;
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

    // Prune stale keys and caches.
    final activeTurnIds = {for (final t in turns) t.id};
    _turnKeys.removeWhere((id, _) => !activeTurnIds.contains(id));
    _turnCache.removeWhere((id, _) => !activeTurnIds.contains(id));
    final activeMessageIds = <String>{
      for (final m in messages) m.id,
      if (pending != null) pending.id,
    };
    _messageCache.removeWhere((id, _) => !activeMessageIds.contains(id));

    if (turns.isEmpty) {
      return ShowToolCalls(
        showToolCalls: widget.showToolCalls,
        child: Padding(
          padding: widget.padding,
          child: Column(
            children: [
              // Centered while it fits, and scrolled once it doesn't (the keyboard is up, the
              // screen is short), rather than overflowing.
              Expanded(
                child: LayoutBuilder(
                  builder: (context, constraints) => SingleChildScrollView(
                    child: ConstrainedBox(
                      constraints: BoxConstraints(minHeight: constraints.maxHeight),
                      child: Center(child: widget.emptyContent ?? const SizedBox.shrink()),
                    ),
                  ),
                ),
              ),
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

    return ShowToolCalls(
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
              ValueListenableBuilder<bool>(
                valueListenable: _endInView,
                builder: (context, endInView, _) {
                  if (endInView) return const SizedBox.shrink();
                  return Positioned(
                    right: 16,
                    bottom: math.max(12.0, widget.padding.bottom),
                    child: FloatingActionButton.small(
                      heroTag: null,
                      tooltip: 'Scroll to bottom',
                      backgroundColor:
                          aiTheme.surfaceColor ?? Theme.of(context).colorScheme.surface,
                      foregroundColor:
                          aiTheme.textPrimaryColor ?? Theme.of(context).colorScheme.onSurface,
                      elevation: 2,
                      onPressed: _scrollToBottomAnimated,
                      child: const Icon(Icons.keyboard_arrow_down_rounded),
                    ),
                  );
                },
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
