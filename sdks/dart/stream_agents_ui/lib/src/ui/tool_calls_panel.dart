import 'dart:async';

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:stream_agents_ui/src/chat/chat.dart';

import 'ai_theme.dart';
import 'ai_tool_call_view.dart';

/// Inherited scope controlling whether descendant [ToolCallsPanel] and non-approval
/// [AIToolCallView] widgets are visible.
///
/// Defaults to `true` when no [ShowToolCalls] ancestor is present.
class ShowToolCalls extends InheritedWidget {
  /// Creates an [ShowToolCalls] scope around [child].
  const ShowToolCalls({super.key, required this.showToolCalls, required super.child});

  /// Whether descendant tool-call panels should render.
  final bool showToolCalls;

  /// Returns the nearest [showToolCalls] value, defaulting to `true` when absent.
  static bool of(BuildContext context) =>
      context.dependOnInheritedWidgetOfExactType<ShowToolCalls>()?.showToolCalls ?? true;

  @override
  bool updateShouldNotify(ShowToolCalls oldWidget) => showToolCalls != oldWidget.showToolCalls;
}

/// Compact rounded card displaying live and completed agent tool calls with elapsed durations.
///
/// Renders [SizedBox.shrink] when [toolCalls] is empty or when visibility is disabled via
/// [showToolCalls] or an enclosing [ShowToolCalls] scope.
class ToolCallsPanel extends StatefulWidget {
  /// Creates a [ToolCallsPanel].
  const ToolCallsPanel({
    super.key,
    required this.toolCalls,
    this.showToolCalls,
    this.clock,
    this.padding = const EdgeInsets.symmetric(horizontal: 16, vertical: 6),
    this.onRetryAuthorization,
  });

  /// Tool calls to display in order.
  final List<AIToolCallPart> toolCalls;

  /// Optional visibility override. When `null`, inherits from [ShowToolCalls.of].
  final bool? showToolCalls;

  /// Optional clock returning the current timestamp for deterministic duration rendering in tests.
  final DateTime Function()? clock;

  /// Outer padding around the panel card.
  final EdgeInsetsGeometry padding;

  /// Optional callback invoked when the user taps "Try again" on an expired or failed connector
  /// sign-in.
  final ValueChanged<AIToolCallPart>? onRetryAuthorization;

  @override
  State<ToolCallsPanel> createState() => _ToolCallsPanelState();
}

class _ToolCallsPanelState extends State<ToolCallsPanel> {
  Timer? _ticker;
  final _tick = ValueNotifier<int>(0);
  bool _effectiveShow = true;
  bool _tickerEnabled = true;

  bool get _hasTickingCall =>
      widget.toolCalls.any((call) => call.isRunning && call.startedAt != null);

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    _effectiveShow = widget.showToolCalls ?? ShowToolCalls.of(context);
    _tickerEnabled = TickerMode.valuesOf(context).enabled;
    _syncTicker();
  }

  @override
  void didUpdateWidget(ToolCallsPanel oldWidget) {
    super.didUpdateWidget(oldWidget);
    _effectiveShow = widget.showToolCalls ?? ShowToolCalls.of(context);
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
    final effectiveShow = widget.showToolCalls ?? ShowToolCalls.of(context);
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
              for (final (index, call) in widget.toolCalls.indexed)
                _ToolCallRow(
                  // A provider may reuse an id within one answer, and keys must not repeat.
                  key: ValueKey<String>(
                    widget.toolCalls.indexWhere((other) => other.id == call.id) == index
                        ? call.id
                        : '${call.id}#$index',
                  ),
                  call: call,
                  clock: clock,
                  tick: call.isRunning && call.startedAt != null ? _tick : null,
                  theme: aiTheme,
                  onRetryAuthorization: widget.onRetryAuthorization,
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
    required this.onRetryAuthorization,
  });

  final AIToolCallPart call;
  final DateTime Function() clock;
  final ValueNotifier<int>? tick;
  final AITheme theme;
  final ValueChanged<AIToolCallPart>? onRetryAuthorization;

  @override
  Widget build(BuildContext context) {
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

    final showDuration = !call.isDeclined && (call.isRunning || call.duration != null);

    return ToolCallRowContent(
      call: call,
      theme: theme,
      expandTitle: true,
      durationWidget: !showDuration
          ? null
          : tick != null
          ? ValueListenableBuilder<int>(
              valueListenable: tick!,
              builder: (_, _, _) => buildElapsed(),
            )
          : buildElapsed(),
      onRetryAuthorization: onRetryAuthorization,
    );
  }
}
