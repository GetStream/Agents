// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:stream_agents/src/chat/chat.dart';
import 'package:stream_agents/src/state/state.dart';

import 'ai_theme.dart';

/// Compact inline row displaying a single [AIToolCallPart] step inside an assistant message.
class AIToolCallView extends StatelessWidget {
  /// Creates an [AIToolCallView] for [call].
  const AIToolCallView({super.key, required this.call});

  /// The tool call step to display.
  final AIToolCallPart call;

  @override
  Widget build(BuildContext context) {
    final aiTheme = AITheme.of(context);
    final primary = aiTheme.primaryColor ?? Theme.of(context).colorScheme.primary;
    final success = aiTheme.successColor ?? const Color(0xFF16A34A);
    final warning = aiTheme.warningColor ?? const Color(0xFFD97706);
    final error = aiTheme.errorColor ?? Theme.of(context).colorScheme.error;
    final textPrimary = aiTheme.textPrimaryColor ?? Theme.of(context).colorScheme.onSurface;
    final textSecondary =
        aiTheme.textSecondaryColor ?? Theme.of(context).colorScheme.onSurfaceVariant;
    final textTertiary = aiTheme.textTertiaryColor ?? textSecondary;

    final title = call.displayName.isEmpty ? 'Tool call' : call.displayName;
    final summary = call.isDeclined ? 'Declined' : call.summaryText;
    final duration = !call.isDeclined && call.duration != null
        ? formatToolCallDuration(call.duration!)
        : null;

    final Widget indicator;
    if (call.isDeclined || call.status == AIToolCallStatus.cancelled) {
      indicator = Icon(Icons.block_rounded, size: 15, color: textTertiary);
    } else if (call.status == AIToolCallStatus.completed) {
      indicator = Icon(Icons.check_circle_outline_rounded, size: 15, color: success);
    } else if (call.status == AIToolCallStatus.failed) {
      indicator = Icon(Icons.error_outline_rounded, size: 15, color: error);
    } else if (call.status == AIToolCallStatus.awaitingApproval ||
        call.status == AIToolCallStatus.awaitingAuthorization) {
      indicator = Icon(Icons.pending_actions_rounded, size: 15, color: warning);
    } else {
      indicator = SizedBox.square(
        dimension: 13,
        child: CircularProgressIndicator(strokeWidth: 2, color: primary),
      );
    }

    return DecoratedBox(
      decoration: BoxDecoration(
        color: aiTheme.surfaceSubtleColor,
        borderRadius: BorderRadius.circular(10),
        border: Border.all(color: aiTheme.borderSubtleColor ?? Colors.transparent),
      ),
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 7),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.center,
          spacing: 8,
          children: [
            SizedBox.square(dimension: 16, child: Center(child: indicator)),
            Flexible(
              child: Column(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.start,
                spacing: 1,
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
                      style: TextStyle(color: textSecondary, fontSize: 12),
                    ),
                ],
              ),
            ),
            if (duration != null)
              Text(
                duration,
                style: TextStyle(
                  color: textTertiary,
                  fontSize: 11,
                  fontFamily: 'monospace',
                  fontFeatures: const [FontFeature.tabularFigures()],
                ),
              ),
          ],
        ),
      ),
    );
  }
}
