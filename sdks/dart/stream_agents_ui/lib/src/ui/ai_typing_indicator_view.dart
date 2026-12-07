import 'dart:async';
import 'dart:math' as math;

// ignore: deprecated_member_use
import 'package:flutter/material.dart';

import 'ai_theme.dart';

/// Live-region status indicator shown while the agent is thinking or running skills.
class AITypingIndicatorView extends StatefulWidget {
  /// Creates an [AITypingIndicatorView].
  const AITypingIndicatorView({super.key, this.text = 'Thinking…', this.padding});

  /// Human-readable activity text (e.g. `'Thinking…'` or `'Working on search'`).
  final String text;

  /// Optional outer padding.
  final EdgeInsetsGeometry? padding;

  @override
  State<AITypingIndicatorView> createState() => _AITypingIndicatorViewState();
}

class _AITypingIndicatorViewState extends State<AITypingIndicatorView>
    with SingleTickerProviderStateMixin {
  late final AnimationController _controller = AnimationController(
    vsync: this,
    duration: const Duration(milliseconds: 1200),
  );

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final reduceMotion = MediaQuery.maybeDisableAnimationsOf(context) ?? false;
    if (reduceMotion) {
      _controller.stop();
    } else if (!_controller.isAnimating) {
      unawaited(_controller.repeat());
    }
  }

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final aiTheme = AITheme.of(context);
    final color = aiTheme.textSecondaryColor ?? Theme.of(context).colorScheme.onSurfaceVariant;
    final accent = aiTheme.primaryColor ?? Theme.of(context).colorScheme.primary;
    final reduceMotion = MediaQuery.maybeDisableAnimationsOf(context) ?? false;

    return Semantics(
      liveRegion: true,
      label: widget.text,
      child: Padding(
        padding: widget.padding ?? const EdgeInsets.symmetric(vertical: 6),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          spacing: 8,
          children: [
            _PulsingDots(controller: _controller, color: accent, reduceMotion: reduceMotion),
            Flexible(
              child: Text(
                widget.text,
                maxLines: 2,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(color: color, fontSize: 13, fontWeight: FontWeight.w500),
              ),
            ),
          ],
        ),
      ),
    );
  }
}

class _PulsingDots extends StatelessWidget {
  const _PulsingDots({required this.controller, required this.color, required this.reduceMotion});

  final AnimationController controller;
  final Color color;
  final bool reduceMotion;

  @override
  Widget build(BuildContext context) {
    return AnimatedBuilder(
      animation: controller,
      builder: (context, _) {
        return Row(
          mainAxisSize: MainAxisSize.min,
          spacing: 3,
          children: [
            for (var i = 0; i < 3; i++)
              Container(
                width: 6,
                height: 6,
                decoration: BoxDecoration(
                  shape: BoxShape.circle,
                  color: color.withValues(
                    alpha: reduceMotion
                        ? 0.7
                        : 0.3 +
                              0.7 *
                                  (0.5 +
                                      0.5 * math.sin((controller.value * 2 * math.pi) - i * 0.9)),
                  ),
                ),
              ),
          ],
        );
      },
    );
  }
}
