import 'dart:async';
import 'dart:math' as math;

import 'package:flutter/gestures.dart';
// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter/physics.dart';
import 'package:flutter/rendering.dart';
import 'package:flutter/scheduler.dart';
import 'package:stream_agents/src/chat/chat.dart';

import 'ai_markdown_body.dart';
import 'ai_theme.dart';
import 'reasoning_text.dart';

const _kRevealFromStartLimit = 2000;

/// Collapsible disclosure panel displaying a model's live or finished reasoning ("Thinking…" /
/// "Thought for Xs") with shimmer highlight, live second counter, smooth spring fold, and
/// auto-collapse when thinking completes.
///
/// Respects user toggle choice across updates, cancels timers cleanly on finish/dispose, and
/// disables shimmer/pulse under reduced motion.
class StreamingReasoningView extends StatefulWidget {
  /// Creates a [StreamingReasoningView].
  const StreamingReasoningView({
    super.key,
    required this.text,
    required this.isThinking,
    this.duration,
    this.summary,
    this.footnote,
    this.expandedWhenDone = false,
    this.showsLiveReasoning = true,
    this.maxExpandedHeight,
    this.onExpandedChanged,
    this.onTapLink,
    this.clock,
  });

  /// Creates a [StreamingReasoningView] from an [AIReasoningPart] and optional full live [text].
  StreamingReasoningView.part(
    AIReasoningPart part, {
    Key? key,
    String? text,
    String? footnote,
    bool expandedWhenDone = false,
    bool showsLiveReasoning = true,
    double? maxExpandedHeight,
    ValueChanged<bool>? onExpandedChanged,
    MarkdownTapLinkCallback? onTapLink,
    DateTime Function()? clock,
  }) : this(
         key: key,
         text: text ?? part.preview ?? part.summary ?? '',
         isThinking: part.isStreaming,
         duration: part.duration,
         summary: part.summary,
         footnote: footnote,
         expandedWhenDone: expandedWhenDone,
         showsLiveReasoning: showsLiveReasoning,
         maxExpandedHeight: maxExpandedHeight,
         onExpandedChanged: onExpandedChanged,
         onTapLink: onTapLink,
         clock: clock,
       );

  /// Duration of the open/fold transition.
  static const foldDuration = Duration(milliseconds: 450);

  /// Critically damped spring curve matching the fold transition.
  static const Curve foldAnimation = _FoldCurve();

  /// Reasoning prose so far.
  final String text;

  /// Whether the model is actively thinking.
  final bool isThinking;

  /// Reported elapsed or final thinking duration, if provided by the backend.
  final Duration? duration;

  /// Optional one-line summary shown beside the header while folded.
  final String? summary;

  /// Optional footnote rendered at the bottom of an opened completed trace.
  final String? footnote;

  /// Whether the panel remains expanded once thinking finishes. Defaults to `false`.
  final bool expandedWhenDone;

  /// Whether the panel automatically opens while thinking. Defaults to `true`.
  final bool showsLiveReasoning;

  /// Optional maximum height of the scrollable reasoning viewport.
  final double? maxExpandedHeight;

  /// Optional callback invoked when the panel opens or collapses.
  final ValueChanged<bool>? onExpandedChanged;

  /// Optional callback invoked when a link inside reasoning text is tapped.
  final MarkdownTapLinkCallback? onTapLink;

  /// Optional clock returning the current time for deterministic timer tests.
  final DateTime Function()? clock;

  @override
  State<StreamingReasoningView> createState() => _StreamingReasoningViewState();
}

class _StreamingReasoningViewState extends State<StreamingReasoningView>
    with TickerProviderStateMixin {
  bool? _choice;
  late bool _open;
  late final AnimationController _fold;
  AnimationController? _activity;
  Timer? _clockTimer;
  final _clockTick = ValueNotifier<int>(0);
  var _countedFrom = Duration.zero;
  late DateTime _countedSince;
  Duration? _thoughtFor;
  var _revealFromStart = true;
  bool _reduceMotion = false;
  bool _tickerEnabled = true;
  bool _didInitDependencies = false;
  bool? _pendingExpanded;

  DateTime _now() => (widget.clock ?? DateTime.now)();

  bool get _opensByDefault =>
      widget.isThinking ? widget.showsLiveReasoning : widget.expandedWhenDone;

  Duration get _elapsed {
    final delta = _now().difference(_countedSince);
    return _countedFrom + (delta.isNegative ? Duration.zero : delta);
  }

  @override
  void initState() {
    super.initState();
    _countedSince = _now();
    _open = _opensByDefault;
    _fold = AnimationController(
      vsync: this,
      duration: StreamingReasoningView.foldDuration,
      value: _open && !widget.isThinking && widget.text.isNotEmpty ? 1 : 0,
    )..addStatusListener(_onFoldStatus);
    _revealFromStart = widget.isThinking;
    if (widget.isThinking) _startCount(widget.duration);
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final reduceMotion = MediaQuery.maybeDisableAnimationsOf(context) ?? false;
    final tickerEnabled = TickerMode.valuesOf(context).enabled;
    final changed = reduceMotion != _reduceMotion;
    _reduceMotion = reduceMotion;
    _tickerEnabled = tickerEnabled;

    if (!_didInitDependencies) {
      _didInitDependencies = true;
      _unfoldWhenTextArrives();
    } else if (changed && _reduceMotion) {
      _fold.value = _open && widget.text.isNotEmpty ? 1 : 0;
    }
    _syncClock();
    _syncActivity();
  }

  @override
  void didUpdateWidget(StreamingReasoningView oldWidget) {
    super.didUpdateWidget(oldWidget);

    if (oldWidget.isThinking != widget.isThinking) {
      if (widget.isThinking) {
        _thoughtFor = null;
        _startCount(widget.duration);
      } else {
        _thoughtFor = _elapsed;
        _stopClock();
      }
    } else if (widget.isThinking &&
        widget.duration != oldWidget.duration &&
        widget.duration != null) {
      _startCount(widget.duration);
    }

    if (oldWidget.isThinking != widget.isThinking ||
        oldWidget.showsLiveReasoning != widget.showsLiveReasoning ||
        oldWidget.expandedWhenDone != widget.expandedWhenDone) {
      _setOpen(_choice ?? _opensByDefault);
    }
    _unfoldWhenTextArrives();
    _syncActivity();
  }

  @override
  void dispose() {
    _stopClock();
    _clockTick.dispose();
    _fold.dispose();
    _activity?.dispose();
    super.dispose();
  }

  void _startCount(Duration? from) {
    _countedFrom = from ?? Duration.zero;
    _countedSince = _now();
    _syncClock(restart: true);
  }

  void _syncClock({bool restart = false}) {
    if (!widget.isThinking || !_tickerEnabled) {
      _stopClock();
      return;
    }
    if (restart) _stopClock();
    _clockTimer ??= Timer.periodic(const Duration(seconds: 1), (_) {
      if (mounted) _clockTick.value++;
    });
  }

  void _stopClock() {
    _clockTimer?.cancel();
    _clockTimer = null;
  }

  void _syncActivity() {
    if (widget.isThinking && !_reduceMotion) {
      final activity = _activity ??= AnimationController(
        vsync: this,
        duration: const Duration(milliseconds: 1400),
      );
      if (!activity.isAnimating) unawaited(activity.repeat());
    } else {
      _activity
        ?..stop()
        ..reset();
    }
  }

  void _onFoldStatus(AnimationStatus status) {
    if (status != AnimationStatus.dismissed || _open || !mounted) return;
    setState(() => _revealFromStart = false);
  }

  void _unfoldWhenTextArrives() {
    if (!_open || widget.text.isEmpty) return;
    if (_fold.status == AnimationStatus.forward || _fold.isCompleted) return;
    _animateFold(open: true);
  }

  void _animateFold({required bool open}) {
    if (_reduceMotion) {
      _fold.value = open ? 1 : 0;
    } else if (open) {
      unawaited(_fold.animateTo(1, curve: StreamingReasoningView.foldAnimation));
    } else {
      unawaited(_fold.animateBack(0, curve: StreamingReasoningView.foldAnimation));
    }
  }

  void _setOpen(bool open) {
    if (open == _open) return;
    setState(() => _open = open);
    if (open) {
      _unfoldWhenTextArrives();
    } else {
      _animateFold(open: false);
    }
    _reportExpanded(open);
  }

  void _toggle() {
    _choice = !_open;
    _setOpen(!_open);
  }

  void _reportExpanded(bool expanded) {
    final inFrame = switch (SchedulerBinding.instance.schedulerPhase) {
      SchedulerPhase.persistentCallbacks || SchedulerPhase.midFrameMicrotasks => true,
      _ => false,
    };
    if (!inFrame && _pendingExpanded == null) {
      widget.onExpandedChanged?.call(expanded);
      return;
    }
    final alreadyScheduled = _pendingExpanded != null;
    _pendingExpanded = expanded;
    if (alreadyScheduled) return;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      final pending = _pendingExpanded;
      _pendingExpanded = null;
      if (mounted && pending != null) widget.onExpandedChanged?.call(pending);
    });
    SchedulerBinding.instance.ensureVisualUpdate();
  }

  String _formatSeconds(Duration d) {
    final totalSeconds = math.max(1, d.inSeconds);
    if (totalSeconds < 60) return '${totalSeconds}s';
    final minutes = totalSeconds ~/ 60;
    final rem = totalSeconds % 60;
    return rem == 0 ? '${minutes}m' : '${minutes}m ${rem}s';
  }

  String _title() {
    if (widget.isThinking) {
      final elapsed = _elapsed;
      if (elapsed < const Duration(seconds: 1)) return 'Thinking…';
      return 'Thinking… ${_formatSeconds(elapsed)}';
    }
    final duration = widget.duration ?? _thoughtFor;
    if (duration == null) return 'Reasoning';
    return 'Thought for ${_formatSeconds(duration)}';
  }

  @override
  Widget build(BuildContext context) {
    final aiTheme = AITheme.of(context);
    final summary = widget.summary;
    final showsSummary = summary != null && summary.isNotEmpty && !widget.isThinking && !_open;
    final showsPanel = widget.text.isNotEmpty && (_open || !_fold.isDismissed);
    final showsFootnote =
        widget.footnote != null &&
        !widget.isThinking &&
        ((_choice ?? false) || widget.expandedWhenDone);

    final textSecondary =
        aiTheme.textSecondaryColor ?? Theme.of(context).colorScheme.onSurfaceVariant;
    final textTertiary = aiTheme.textTertiaryColor ?? textSecondary.withValues(alpha: 0.75);
    final accent =
        aiTheme.reasoningAccentColor ??
        aiTheme.primaryColor ??
        Theme.of(context).colorScheme.primary;
    final ruleColor = aiTheme.reasoningRuleColor ?? aiTheme.borderColor ?? Colors.grey.shade400;
    final maxHeight = widget.maxExpandedHeight ?? aiTheme.reasoningMaxExpandedHeight ?? 220;

    final titleStyle = TextStyle(
      color: textSecondary,
      fontSize: 13,
      fontWeight: FontWeight.w500,
      fontFeatures: const [FontFeature.tabularFigures()],
    );
    final bodyStyle = TextStyle(color: textTertiary, fontSize: 13, height: 1.45);
    final codeStyle = bodyStyle.copyWith(
      fontFamily: 'monospace',
      fontSize: 12,
      backgroundColor: aiTheme.surfaceSubtleColor,
    );
    final linkStyle = bodyStyle.copyWith(color: accent, decoration: TextDecoration.underline);
    final rtl = Directionality.of(context) == TextDirection.rtl;

    Widget buildHeader(BuildContext context, int _, Widget? _) {
      final title = _title();
      Widget titleWidget = Text.rich(
        TextSpan(
          text: title,
          children: [
            if (showsSummary)
              TextSpan(
                text: '  $summary',
                style: bodyStyle.copyWith(color: textTertiary.withValues(alpha: 0.85)),
              ),
          ],
        ),
        style: titleStyle,
        maxLines: 1,
        overflow: TextOverflow.ellipsis,
      );

      Widget icon = Icon(Icons.psychology_outlined, size: 16, color: textSecondary);
      if (widget.isThinking && !_reduceMotion && _activity != null) {
        titleWidget = RepaintBoundary(
          child: _ShimmerText(
            animation: _activity!,
            baseColor: textSecondary,
            highlightColor: accent,
            child: titleWidget,
          ),
        );
        icon = AnimatedBuilder(
          animation: _activity!,
          child: icon,
          builder: (context, child) => Opacity(
            opacity: 0.65 + 0.35 * math.cos(2 * math.pi * _activity!.value),
            child: child,
          ),
        );
      }

      return Semantics(
        container: true,
        button: true,
        expanded: _open,
        label: showsSummary ? '$title. $summary' : title,
        onTap: _toggle,
        excludeSemantics: true,
        child: MouseRegion(
          cursor: SystemMouseCursors.click,
          child: GestureDetector(
            behavior: HitTestBehavior.opaque,
            onTap: _toggle,
            child: Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                icon,
                const SizedBox(width: 6),
                Flexible(child: titleWidget),
                const SizedBox(width: 4),
                RotationTransition(
                  turns: Tween<double>(begin: 0, end: rtl ? -0.25 : 0.25).animate(_fold),
                  child: Icon(Icons.chevron_right_rounded, size: 16, color: textSecondary),
                ),
              ],
            ),
          ),
        ),
      );
    }

    final header = widget.isThinking
        ? ValueListenableBuilder<int>(valueListenable: _clockTick, builder: buildHeader)
        : buildHeader(context, 0, null);

    return Stack(
      children: [
        Padding(
          padding: const EdgeInsetsDirectional.only(start: 10),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            mainAxisSize: MainAxisSize.min,
            children: [
              header,
              if (showsPanel)
                ExcludeSemantics(
                  excluding: !_open,
                  child: AnimatedBuilder(
                    animation: _fold,
                    builder: (context, child) => ClipRect(
                      child: Align(
                        alignment: AlignmentDirectional.topStart,
                        heightFactor: math.max(_fold.value, 0),
                        child: child,
                      ),
                    ),
                    child: FadeTransition(
                      opacity: _fold,
                      child: Padding(
                        padding: const EdgeInsets.only(top: 6),
                        child: Column(
                          crossAxisAlignment: CrossAxisAlignment.start,
                          mainAxisSize: MainAxisSize.min,
                          spacing: 6,
                          children: [
                            _ReasoningPanel(
                              text: widget.text,
                              isLive: widget.isThinking,
                              revealFromStart:
                                  _revealFromStart && widget.text.length < _kRevealFromStartLimit,
                              reduceMotion: _reduceMotion,
                              maxHeight: maxHeight,
                              bodyStyle: bodyStyle,
                              codeStyle: codeStyle,
                              linkStyle: linkStyle,
                              onTapLink: widget.onTapLink,
                            ),
                            if (showsFootnote)
                              Text(
                                widget.footnote!,
                                style: bodyStyle.copyWith(fontSize: 12, color: textTertiary),
                              ),
                          ],
                        ),
                      ),
                    ),
                  ),
                ),
            ],
          ),
        ),
        PositionedDirectional(
          start: 0,
          top: 0,
          bottom: 0,
          width: 2,
          child: DecoratedBox(
            decoration: BoxDecoration(
              color: widget.isThinking ? accent : ruleColor,
              borderRadius: BorderRadius.circular(1),
            ),
          ),
        ),
      ],
    );
  }
}

class _FoldCurve extends Curve {
  const _FoldCurve();

  static final _spring = SpringSimulation(
    SpringDescription.withDampingRatio(mass: 1, stiffness: 195, ratio: 0.95),
    0,
    1,
    0,
  );
  static final _seconds =
      StreamingReasoningView.foldDuration.inMicroseconds / Duration.microsecondsPerSecond;
  static final _end = _spring.x(_seconds);

  @override
  double transformInternal(double t) => _spring.x(t * _seconds) / _end;
}

class _ShimmerText extends StatelessWidget {
  const _ShimmerText({
    required this.animation,
    required this.baseColor,
    required this.highlightColor,
    required this.child,
  });

  final Animation<double> animation;
  final Color baseColor;
  final Color highlightColor;
  final Widget child;

  @override
  Widget build(BuildContext context) {
    return AnimatedBuilder(
      animation: animation,
      child: child,
      builder: (context, child) {
        final sweep = animation.value * 2 - 0.5;
        return ShaderMask(
          blendMode: BlendMode.srcIn,
          shaderCallback: (bounds) => LinearGradient(
            begin: Alignment.centerLeft,
            end: Alignment.centerRight,
            colors: [baseColor, highlightColor, baseColor],
            stops: [
              (sweep - 0.25).clamp(0.0, 1.0),
              sweep.clamp(0.0, 1.0),
              (sweep + 0.25).clamp(0.0, 1.0),
            ],
          ).createShader(bounds),
          child: child,
        );
      },
    );
  }
}

class _ReasoningPanel extends StatefulWidget {
  const _ReasoningPanel({
    required this.text,
    required this.isLive,
    required this.revealFromStart,
    required this.reduceMotion,
    required this.maxHeight,
    required this.bodyStyle,
    required this.codeStyle,
    required this.linkStyle,
    required this.onTapLink,
  });

  final String text;
  final bool isLive;
  final bool revealFromStart;
  final bool reduceMotion;
  final double maxHeight;
  final TextStyle bodyStyle;
  final TextStyle codeStyle;
  final TextStyle linkStyle;
  final MarkdownTapLinkCallback? onTapLink;

  @override
  State<_ReasoningPanel> createState() => _ReasoningPanelState();
}

class _ReasoningPanelState extends State<_ReasoningPanel> {
  static const _followSlop = 24.0;

  late final ReasoningTextReveal _reveal;
  final _paragraphs = ReasoningParagraphs();
  final _scroll = ScrollController();

  var _views = <_ReasoningParagraph>[];
  var _following = true;
  var _userScrolling = false;
  var _followScheduled = false;

  @override
  void initState() {
    super.initState();
    final fromStart = widget.revealFromStart && widget.isLive && !widget.reduceMotion;
    _reveal = ReasoningTextReveal(fromStart ? '' : widget.text)..addListener(_onShown);
    if (fromStart) _reveal.update(widget.text, animated: true);
    _syncViews();
    if (widget.isLive) _scheduleFollow();
  }

  @override
  void didUpdateWidget(_ReasoningPanel oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.bodyStyle != widget.bodyStyle ||
        oldWidget.codeStyle != widget.codeStyle ||
        oldWidget.linkStyle != widget.linkStyle ||
        (oldWidget.onTapLink == null) != (widget.onTapLink == null)) {
      _views = [];
    }
    if (!widget.text.startsWith(oldWidget.text)) _following = true;
    _reveal.hurried = !widget.isLive;
    _reveal.update(
      widget.text,
      animated: !widget.reduceMotion && (widget.isLive || _reveal.isRevealing),
    );
    _syncViews();
  }

  @override
  void dispose() {
    _reveal
      ..removeListener(_onShown)
      ..dispose();
    _scroll.dispose();
    super.dispose();
  }

  void _onShown() {
    if (!mounted) return;
    setState(_syncViews);
    if (_following) _scheduleFollow();
  }

  void _syncViews() {
    final paragraphs = _paragraphs.update(_reveal.shown);
    _views = [
      for (var i = 0; i < paragraphs.length; i++)
        if (i < _views.length && _views[i].text == paragraphs[i])
          _views[i]
        else
          _ReasoningParagraph(
            text: paragraphs[i],
            bodyStyle: widget.bodyStyle,
            codeStyle: widget.codeStyle,
            linkStyle: widget.linkStyle,
            onTapLink: widget.onTapLink == null ? null : _onTapLink,
          ),
    ];
  }

  void _onTapLink(String text, String? href, String title) =>
      widget.onTapLink?.call(text, href, title);

  void _scheduleFollow([int attempts = 3]) {
    if (_followScheduled) return;
    _followScheduled = true;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      _followScheduled = false;
      if (!mounted || !_following || _userScrolling || !_scroll.hasClients) return;
      final position = _scroll.position;
      if (position.pixels == position.maxScrollExtent) return;
      _scroll.jumpTo(position.maxScrollExtent);
      if (attempts > 1) _scheduleFollow(attempts - 1);
    });
  }

  bool _atEnd(ScrollMetrics metrics) => metrics.pixels >= metrics.maxScrollExtent - _followSlop;

  bool _onScroll(ScrollNotification notification) {
    if (notification.depth != 0) return false;
    if (notification is UserScrollNotification) {
      _userScrolling = notification.direction != ScrollDirection.idle;
      if (!_userScrolling) _following = _atEnd(notification.metrics);
    } else if (notification is ScrollUpdateNotification && _userScrolling) {
      _following = _atEnd(notification.metrics);
    }
    return false;
  }

  @override
  Widget build(BuildContext context) {
    return ConstrainedBox(
      constraints: BoxConstraints(maxHeight: widget.maxHeight),
      child: NotificationListener<ScrollNotification>(
        onNotification: _onScroll,
        child: ListView.separated(
          controller: _scroll,
          shrinkWrap: true,
          padding: EdgeInsets.zero,
          itemCount: _views.length,
          separatorBuilder: (_, _) => const SizedBox(height: 6),
          itemBuilder: (_, index) => _views[index],
        ),
      ),
    );
  }
}

class _ReasoningParagraph extends StatefulWidget {
  const _ReasoningParagraph({
    required this.text,
    required this.bodyStyle,
    required this.codeStyle,
    required this.linkStyle,
    required this.onTapLink,
  });

  final String text;
  final TextStyle bodyStyle;
  final TextStyle codeStyle;
  final TextStyle linkStyle;
  final MarkdownTapLinkCallback? onTapLink;

  @override
  State<_ReasoningParagraph> createState() => _ReasoningParagraphState();
}

class _ReasoningParagraphState extends State<_ReasoningParagraph> {
  final _recognizers = <TapGestureRecognizer>[];

  @override
  void dispose() {
    for (final r in _recognizers) {
      r.dispose();
    }
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    for (final r in _recognizers) {
      r.dispose();
    }
    _recognizers.clear();

    final spans = reasoningInlineSpans(
      widget.text,
      codeStyle: widget.codeStyle,
      linkStyle: widget.linkStyle,
      linkRecognizer: widget.onTapLink == null
          ? null
          : (text, href, title) {
              final r = TapGestureRecognizer()
                ..onTap = () => widget.onTapLink?.call(text, href, title ?? '');
              _recognizers.add(r);
              return r;
            },
    );
    return Text.rich(TextSpan(style: widget.bodyStyle, children: spans));
  }
}
