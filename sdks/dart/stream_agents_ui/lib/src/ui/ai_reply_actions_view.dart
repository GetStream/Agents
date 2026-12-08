import 'dart:async';

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:stream_agents_ui/src/chat/chat.dart';

import 'ai_theme.dart';

/// Compact action bar rendered beneath a finished assistant reply (copy, optional share, thumbs
/// up/down rating, and optional regenerate).
///
/// Uses Flutter's built-in [Clipboard] for copy and exposes a pluggable [onShare] hook so no
/// native sharing plugin is required.
class AIReplyActionsView extends StatefulWidget {
  /// Creates an [AIReplyActionsView].
  const AIReplyActionsView({
    super.key,
    required this.text,
    this.rating,
    this.onRate,
    this.onShare,
    this.onRegenerate,
  });

  /// Reply text copied to the clipboard when the user taps Copy.
  final String text;

  /// Current rating selected for this reply, or `null` if unrated.
  final AIMessageRating? rating;

  /// Optional callback invoked when the user taps thumbs up or thumbs down.
  final ValueChanged<AIMessageRating?>? onRate;

  /// Optional callback invoked when the user taps Share (hides the share button when `null`).
  final VoidCallback? onShare;

  /// Optional callback invoked when the user taps Regenerate (hides the button when `null`).
  final VoidCallback? onRegenerate;

  @override
  State<AIReplyActionsView> createState() => _AIReplyActionsViewState();
}

class _AIReplyActionsViewState extends State<AIReplyActionsView> {
  bool _copied = false;
  Timer? _resetTimer;

  Future<void> _copy() async {
    await Clipboard.setData(ClipboardData(text: widget.text));
    if (!mounted) return;
    setState(() => _copied = true);
    _resetTimer?.cancel();
    _resetTimer = Timer(const Duration(seconds: 2), () {
      if (mounted) setState(() => _copied = false);
    });
  }

  @override
  void dispose() {
    _resetTimer?.cancel();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final aiTheme = AITheme.of(context);
    final iconColor = aiTheme.textTertiaryColor ?? Theme.of(context).colorScheme.onSurfaceVariant;
    final activeColor = aiTheme.primaryColor ?? Theme.of(context).colorScheme.primary;
    final successColor = aiTheme.successColor ?? const Color(0xFF16A34A);

    return Row(
      mainAxisSize: MainAxisSize.min,
      spacing: 2,
      children: [
        if (widget.text.trim().isNotEmpty)
          _ActionIcon(
            icon: _copied ? Icons.check_rounded : Icons.copy_rounded,
            tooltip: _copied ? 'Copied' : 'Copy',
            color: _copied ? successColor : iconColor,
            onPressed: _copy,
          ),
        if (widget.onShare case final share?)
          _ActionIcon(
            icon: Icons.share_outlined,
            tooltip: 'Share',
            color: iconColor,
            onPressed: share,
          ),
        if (widget.onRate case final rate?) ...[
          _ActionIcon(
            icon: widget.rating == AIMessageRating.positive
                ? Icons.thumb_up_rounded
                : Icons.thumb_up_outlined,
            tooltip: 'Good response',
            color: widget.rating == AIMessageRating.positive ? activeColor : iconColor,
            onPressed: () =>
                rate(widget.rating == AIMessageRating.positive ? null : AIMessageRating.positive),
          ),
          _ActionIcon(
            icon: widget.rating == AIMessageRating.negative
                ? Icons.thumb_down_rounded
                : Icons.thumb_down_outlined,
            tooltip: 'Bad response',
            color: widget.rating == AIMessageRating.negative ? activeColor : iconColor,
            onPressed: () =>
                rate(widget.rating == AIMessageRating.negative ? null : AIMessageRating.negative),
          ),
        ],
        if (widget.onRegenerate case final regenerate?)
          _ActionIcon(
            icon: Icons.refresh_rounded,
            tooltip: 'Regenerate',
            color: iconColor,
            onPressed: regenerate,
          ),
      ],
    );
  }
}

class _ActionIcon extends StatelessWidget {
  const _ActionIcon({
    required this.icon,
    required this.tooltip,
    required this.color,
    required this.onPressed,
  });

  final IconData icon;
  final String tooltip;
  final Color color;
  final VoidCallback onPressed;

  @override
  Widget build(BuildContext context) {
    return IconButton(
      onPressed: onPressed,
      tooltip: tooltip,
      icon: Icon(icon, size: 16, color: color),
      visualDensity: VisualDensity.compact,
      padding: const EdgeInsets.all(6),
      constraints: const BoxConstraints(minWidth: 30, minHeight: 30),
    );
  }
}
