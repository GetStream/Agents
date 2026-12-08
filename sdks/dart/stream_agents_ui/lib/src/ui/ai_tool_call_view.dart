// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:meta/meta.dart';
import 'package:stream_agents_ui/src/chat/chat.dart';

import 'ai_theme.dart';

/// Compact inline row displaying a single [AIToolCallPart] step inside an assistant message.
class AIToolCallView extends StatelessWidget {
  /// Creates an [AIToolCallView] for [call].
  const AIToolCallView({super.key, required this.call, this.onRetryAuthorization});

  /// The tool call step to display.
  final AIToolCallPart call;

  /// Optional callback invoked when the user taps "Try again" on an expired or failed connector
  /// sign-in.
  final ValueChanged<AIToolCallPart>? onRetryAuthorization;

  @override
  Widget build(BuildContext context) {
    final aiTheme = AITheme.of(context);
    final durationText = !call.isDeclined && call.duration != null
        ? formatToolCallDuration(call.duration!)
        : null;

    return DecoratedBox(
      decoration: BoxDecoration(
        color: aiTheme.surfaceSubtleColor,
        borderRadius: BorderRadius.circular(10),
        border: Border.all(color: aiTheme.borderSubtleColor ?? Colors.transparent),
      ),
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 7),
        child: ToolCallRowContent(
          call: call,
          theme: aiTheme,
          expandTitle: false,
          iconSize: 15,
          spacing: 8,
          durationWidget: durationText == null
              ? null
              : Text(
                  durationText,
                  style: TextStyle(
                    color: aiTheme.textTertiaryColor ?? aiTheme.textSecondaryColor,
                    fontSize: 11,
                    fontFamily: 'monospace',
                    fontFeatures: const [FontFeature.tabularFigures()],
                  ),
                ),
          onRetryAuthorization: onRetryAuthorization,
        ),
      ),
    );
  }
}

/// Shared row content used by both [AIToolCallView] and `ToolCallsPanel`.
@internal
class ToolCallRowContent extends StatelessWidget {
  /// Creates a [ToolCallRowContent].
  const ToolCallRowContent({
    super.key,
    required this.call,
    required this.theme,
    required this.expandTitle,
    this.iconSize = 16,
    this.spacing = 10,
    this.durationWidget,
    this.onRetryAuthorization,
  });

  /// The tool call to render.
  final AIToolCallPart call;

  /// Resolved [AITheme] tokens.
  final AITheme theme;

  /// Whether the title column expands to fill available horizontal space.
  final bool expandTitle;

  /// Size of the leading status indicator icon.
  final double iconSize;

  /// Horizontal spacing between elements in the row.
  final double spacing;

  /// Optional trailing duration widget.
  final Widget? durationWidget;

  /// Optional retry callback for failed or expired connector sign-ins.
  final ValueChanged<AIToolCallPart>? onRetryAuthorization;

  @override
  Widget build(BuildContext context) {
    final cs = Theme.of(context).colorScheme;
    final primary = theme.primaryColor ?? cs.primary;
    final success = theme.successColor ?? const Color(0xFF16A34A);
    final warning = theme.warningColor ?? const Color(0xFFD97706);
    final error = theme.errorColor ?? cs.error;
    final textPrimary = theme.textPrimaryColor ?? cs.onSurface;
    final textSecondary = theme.textSecondaryColor ?? cs.onSurfaceVariant;
    final textTertiary = theme.textTertiaryColor ?? textSecondary;

    final title = call.displayName.isEmpty ? 'Tool call' : call.displayName;
    final summary = call.isDeclined ? 'Declined' : call.summaryText;

    final Widget indicator;
    if (call.isDeclined || call.status == AIToolCallStatus.cancelled) {
      indicator = Icon(Icons.block_rounded, size: iconSize, color: textTertiary);
    } else if (call.status == AIToolCallStatus.completed) {
      indicator = Icon(Icons.check_rounded, size: iconSize, color: success);
    } else if (call.status == AIToolCallStatus.failed) {
      indicator = Icon(Icons.close_rounded, size: iconSize, color: error);
    } else if (call.status == AIToolCallStatus.awaitingApproval ||
        call.status == AIToolCallStatus.awaitingAuthorization) {
      indicator = Icon(Icons.pending_actions_rounded, size: iconSize, color: warning);
    } else {
      indicator = SizedBox.square(
        dimension: iconSize - 2,
        child: CircularProgressIndicator(strokeWidth: 2, color: primary),
      );
    }

    final textColumn = Column(
      mainAxisSize: MainAxisSize.min,
      crossAxisAlignment: CrossAxisAlignment.start,
      spacing: expandTitle ? 2 : 1,
      children: [
        Text(
          title,
          maxLines: 1,
          overflow: TextOverflow.ellipsis,
          style: TextStyle(color: textPrimary, fontSize: 13, fontWeight: FontWeight.w500),
        ),
        if (summary != null)
          Text(
            summary,
            maxLines: 2,
            overflow: TextOverflow.ellipsis,
            style: TextStyle(
              color: !call.isDeclined && call.status == AIToolCallStatus.failed
                  ? error
                  : textSecondary,
              fontSize: 12,
            ),
          ),
      ],
    );

    final canRetry = (call.authorization?.canRetry ?? false) && onRetryAuthorization != null;

    return Row(
      mainAxisSize: expandTitle ? MainAxisSize.max : MainAxisSize.min,
      spacing: spacing,
      children: [
        SizedBox.square(
          dimension: iconSize + 2,
          child: Center(child: indicator),
        ),
        if (expandTitle) Expanded(child: textColumn) else Flexible(child: textColumn),
        if (canRetry)
          TextButton(
            style: TextButton.styleFrom(
              padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 2),
              minimumSize: Size.zero,
              tapTargetSize: MaterialTapTargetSize.shrinkWrap,
              foregroundColor: primary,
              textStyle: const TextStyle(fontSize: 12, fontWeight: FontWeight.w600),
            ),
            onPressed: () => onRetryAuthorization!(call),
            child: const Text('Try again'),
          ),
        ?durationWidget,
      ],
    );
  }
}
