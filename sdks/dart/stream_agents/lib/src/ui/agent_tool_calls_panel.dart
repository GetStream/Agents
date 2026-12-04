import 'dart:async';

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:stream_agents/src/state/state.dart';
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';

import '_stream_theme_scope.dart';

/// Inherited scope controlling whether descendant [AgentToolCallsPanel] widgets are visible.
///
/// Defaults to `true` when no [AgentShowToolCalls] ancestor is present.
class AgentShowToolCalls extends InheritedWidget {
  /// Creates an [AgentShowToolCalls] scope around [child].
  const AgentShowToolCalls({super.key, required this.showToolCalls, required super.child});

  /// Whether descendant tool-call panels should render.
  final bool showToolCalls;

  /// Returns the nearest [showToolCalls] value, defaulting to `true` when absent.
  static bool of(BuildContext context) =>
      context.dependOnInheritedWidgetOfExactType<AgentShowToolCalls>()?.showToolCalls ?? true;

  @override
  bool updateShouldNotify(AgentShowToolCalls oldWidget) => showToolCalls != oldWidget.showToolCalls;
}

/// Compact rounded card displaying live and completed agent tool calls with elapsed durations.
///
/// Renders [SizedBox.shrink] when [toolCalls] is empty or when visibility is disabled via
/// [showToolCalls] or an enclosing [AgentShowToolCalls] scope.
///
/// While at least one tool call is active (`isRunning == true`) and the panel is visible, runs a
/// lightweight 100ms ticker to keep elapsed durations smoothly updated. The timer is cancelled
/// immediately as soon as all calls settle, the panel is hidden, or the widget is disposed.
class AgentToolCallsPanel extends StatefulWidget {
  /// Creates an [AgentToolCallsPanel].
  const AgentToolCallsPanel({
    super.key,
    required this.toolCalls,
    this.showToolCalls,
    this.clock,
    this.padding = const EdgeInsets.symmetric(horizontal: 16, vertical: 6),
  });

  /// Tool calls to display in order.
  final List<AgentToolCallUIState> toolCalls;

  /// Optional visibility override. When `null`, inherits from [AgentShowToolCalls.of].
  final bool? showToolCalls;

  /// Optional clock returning the current timestamp for deterministic duration rendering in tests.
  ///
  /// Defaults to [DateTime.now].
  final DateTime Function()? clock;

  /// Outer padding around the panel card.
  final EdgeInsetsGeometry padding;

  @override
  State<AgentToolCallsPanel> createState() => _AgentToolCallsPanelState();
}

class _AgentToolCallsPanelState extends State<AgentToolCallsPanel> {
  Timer? _ticker;
  bool _effectiveShow = true;

  bool get _hasRunningCall => widget.toolCalls.any((call) => call.isRunning);

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    _effectiveShow = widget.showToolCalls ?? AgentShowToolCalls.of(context);
    _syncTicker();
  }

  @override
  void didUpdateWidget(AgentToolCallsPanel oldWidget) {
    super.didUpdateWidget(oldWidget);
    _effectiveShow = widget.showToolCalls ?? AgentShowToolCalls.of(context);
    _syncTicker();
  }

  @override
  void dispose() {
    _stopTicker();
    super.dispose();
  }

  void _syncTicker() {
    if (_effectiveShow && _hasRunningCall) {
      _ticker ??= Timer.periodic(const Duration(milliseconds: 100), (_) {
        if (mounted) setState(() {});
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
    final effectiveShow = widget.showToolCalls ?? AgentShowToolCalls.of(context);
    if (!effectiveShow || widget.toolCalls.isEmpty) {
      return const SizedBox.shrink();
    }

    final now = (widget.clock ?? DateTime.now)();

    return EnsureStreamTheme(
      child: Builder(
        builder: (context) {
          final colors = context.streamColorScheme;
          final textTheme = context.streamTextTheme;

          return Padding(
            padding: widget.padding,
            child: DecoratedBox(
              decoration: BoxDecoration(
                color: colors.backgroundSurfaceSubtle,
                borderRadius: BorderRadius.circular(12),
                border: Border.all(color: colors.borderSubtle),
              ),
              child: Padding(
                padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  spacing: 8,
                  children: [
                    for (final call in widget.toolCalls)
                      _ToolCallRow(call: call, now: now, colors: colors, textTheme: textTheme),
                  ],
                ),
              ),
            ),
          );
        },
      ),
    );
  }
}

class _ToolCallRow extends StatelessWidget {
  const _ToolCallRow({
    required this.call,
    required this.now,
    required this.colors,
    required this.textTheme,
  });

  final AgentToolCallUIState call;
  final DateTime now;
  final StreamColorScheme colors;
  final StreamTextTheme textTheme;

  Widget _buildStatusIndicator() {
    return switch (call.status) {
      AgentToolCallUIStatus.running => SizedBox.square(
        dimension: 14,
        child: CircularProgressIndicator(strokeWidth: 2, color: colors.accentPrimary),
      ),
      AgentToolCallUIStatus.awaitingApproval || AgentToolCallUIStatus.awaitingAuthorization => Icon(
        Icons.pending_actions_rounded,
        size: 16,
        color: colors.accentWarning,
      ),
      AgentToolCallUIStatus.completed => Icon(
        Icons.check_rounded,
        size: 16,
        color: colors.accentSuccess,
      ),
      AgentToolCallUIStatus.failed => Icon(
        Icons.close_rounded,
        size: 16,
        color: colors.accentError,
      ),
      AgentToolCallUIStatus.cancelled => Icon(
        Icons.block_rounded,
        size: 16,
        color: colors.textTertiary,
      ),
    };
  }

  @override
  Widget build(BuildContext context) {
    final detail = call.detail?.trim();
    final elapsedText = formatToolCallDuration(call.elapsedAt(now), isRunning: call.isRunning);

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
                style: textTheme.captionEmphasis.copyWith(color: colors.textPrimary),
              ),
              if (detail != null && detail.isNotEmpty)
                Text(
                  detail,
                  maxLines: 2,
                  overflow: TextOverflow.ellipsis,
                  style: textTheme.captionDefault.copyWith(color: colors.textSecondary),
                ),
            ],
          ),
        ),
        Text(
          elapsedText,
          style: textTheme.captionDefault.copyWith(
            color: colors.textTertiary,
            fontFamily: 'monospace',
            fontFeatures: const [FontFeature.tabularFigures()],
          ),
        ),
      ],
    );
  }
}
