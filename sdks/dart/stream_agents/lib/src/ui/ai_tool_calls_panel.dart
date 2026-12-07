import 'dart:async';

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:stream_agents/src/state/state.dart';

import 'ai_theme.dart';

/// Inherited scope controlling whether descendant [AIToolCallsPanel] and non-approval
/// `AIToolCallView` widgets are visible.
///
/// Defaults to `true` when no [AIShowToolCalls] ancestor is present.
class AIShowToolCalls extends InheritedWidget {
  /// Creates an [AIShowToolCalls] scope around [child].
  const AIShowToolCalls({super.key, required this.showToolCalls, required super.child});

  /// Whether descendant tool-call panels should render.
  final bool showToolCalls;

  /// Returns the nearest [showToolCalls] value, defaulting to `true` when absent.
  static bool of(BuildContext context) =>
      context.dependOnInheritedWidgetOfExactType<AIShowToolCalls>()?.showToolCalls ?? true;

  @override
  bool updateShouldNotify(AIShowToolCalls oldWidget) => showToolCalls != oldWidget.showToolCalls;
}

/// Compact rounded card displaying live and completed agent tool calls with elapsed durations.
///
/// Renders [SizedBox.shrink] when [toolCalls] is empty or when visibility is disabled via
/// [showToolCalls] or an enclosing [AIShowToolCalls] scope.
class AIToolCallsPanel extends StatefulWidget {
  /// Creates an [AIToolCallsPanel].
  const AIToolCallsPanel({
    super.key,
    required this.toolCalls,
    this.showToolCalls,
    this.clock,
    this.padding = const EdgeInsets.symmetric(horizontal: 16, vertical: 6),
  });

  /// Tool calls to display in order.
  final List<AIToolCallUIState> toolCalls;

  /// Optional visibility override. When `null`, inherits from [AIShowToolCalls.of].
  final bool? showToolCalls;

  /// Optional clock returning the current timestamp for deterministic duration rendering in tests.
  final DateTime Function()? clock;

  /// Outer padding around the panel card.
  final EdgeInsetsGeometry padding;

  @override
  State<AIToolCallsPanel> createState() => _AIToolCallsPanelState();
}

class _AIToolCallsPanelState extends State<AIToolCallsPanel> {
  Timer? _ticker;
  final _tick = ValueNotifier<int>(0);
  bool _effectiveShow = true;
  bool _tickerEnabled = true;

  bool get _hasTickingCall =>
      widget.toolCalls.any((call) => call.isRunning && call.startedAt != null);

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    _effectiveShow = widget.showToolCalls ?? AIShowToolCalls.of(context);
    _tickerEnabled = TickerMode.valuesOf(context).enabled;
    _syncTicker();
  }

  @override
  void didUpdateWidget(AIToolCallsPanel oldWidget) {
    super.didUpdateWidget(oldWidget);
    _effectiveShow = widget.showToolCalls ?? AIShowToolCalls.of(context);
    _syncTicker();
  }

  @override
  void dispose() {
    _stopTicker();
    _tick.dispose();
    super.dispose();
  }

  void _syncTicker() {
    if (_effectiveShow && _tickerEnabled && _hasTickingCall) {
      _ticker ??= Timer.periodic(const Duration(milliseconds: 100), (_) {
        if (mounted) _tick.value++;
      });
    } else {
      _stopTicker();
    }
  }

  void _stopTicker() {
    _ticker?.cancel();
    _ticker = null;
  }

  @override
  Widget build(BuildContext context) {
    final effectiveShow = widget.showToolCalls ?? AIShowToolCalls.of(context);
    if (!effectiveShow || widget.toolCalls.isEmpty) {
      return const SizedBox.shrink();
    }

    final clock = widget.clock ?? DateTime.now;
    final aiTheme = AITheme.of(context);

    return Padding(
      padding: widget.padding,
      child: DecoratedBox(
        decoration: BoxDecoration(
          color: aiTheme.surfaceSubtleColor,
          borderRadius: BorderRadius.circular(12),
          border: Border.all(color: aiTheme.borderSubtleColor ?? Colors.transparent),
        ),
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            spacing: 8,
            children: [
              for (final call in widget.toolCalls)
                _ToolCallRow(
                  key: ValueKey<String>(call.id),
                  call: call,
                  clock: clock,
                  tick: call.isRunning && call.startedAt != null ? _tick : null,
                  theme: aiTheme,
                ),
            ],
          ),
        ),
      ),
    );
  }
}

class _ToolCallRow extends StatelessWidget {
  const _ToolCallRow({
    super.key,
    required this.call,
    required this.clock,
    required this.tick,
    required this.theme,
  });

  final AIToolCallUIState call;
  final DateTime Function() clock;
  final ValueNotifier<int>? tick;
  final AITheme theme;

  Widget _buildStatusIndicator() {
    return switch (call.status) {
      AIToolCallUIStatus.running => SizedBox.square(
        dimension: 14,
        child: CircularProgressIndicator(strokeWidth: 2, color: theme.primaryColor),
      ),
      AIToolCallUIStatus.awaitingApproval || AIToolCallUIStatus.awaitingAuthorization => Icon(
        Icons.pending_actions_rounded,
        size: 16,
        color: theme.warningColor,
      ),
      AIToolCallUIStatus.completed => Icon(
        Icons.check_rounded,
        size: 16,
        color: theme.successColor,
      ),
      AIToolCallUIStatus.failed => Icon(Icons.close_rounded, size: 16, color: theme.errorColor),
      AIToolCallUIStatus.cancelled => Icon(
        Icons.block_rounded,
        size: 16,
        color: theme.textTertiaryColor,
      ),
    };
  }

  @override
  Widget build(BuildContext context) {
    final detail = call.detail?.trim();
    final elapsedStyle = TextStyle(
      color: theme.textTertiaryColor,
      fontSize: 12,
      fontFamily: 'monospace',
      fontFeatures: const [FontFeature.tabularFigures()],
    );
    Widget buildElapsed() => Text(
      formatToolCallDuration(call.elapsedAt(clock()), isRunning: call.isRunning),
      style: elapsedStyle,
    );

    return Row(
      crossAxisAlignment: CrossAxisAlignment.center,
      spacing: 10,
      children: [
        SizedBox.square(dimension: 18, child: Center(child: _buildStatusIndicator())),
        Expanded(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            spacing: 2,
            children: [
              Text(
                call.title,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(
                  color: theme.textPrimaryColor,
                  fontSize: 13,
                  fontWeight: FontWeight.w500,
                ),
              ),
              if (detail != null && detail.isNotEmpty)
                Text(
                  detail,
                  maxLines: 2,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(color: theme.textSecondaryColor, fontSize: 12),
                ),
            ],
          ),
        ),
        if (tick case final notifier?)
          ValueListenableBuilder<int>(
            valueListenable: notifier,
            builder: (_, _, _) => buildElapsed(),
          )
        else
          buildElapsed(),
      ],
    );
  }
}
