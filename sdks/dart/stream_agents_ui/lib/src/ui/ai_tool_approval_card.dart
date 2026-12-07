// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:stream_agents_ui/src/chat/chat.dart';
import 'package:stream_agents_core/stream_agents_core.dart';

import 'ai_theme.dart';

/// Interactive Material 3 card asking the user to allow or decline a pending tool call.
///
/// Can be driven either from an inline message part's [AIToolApproval] payload via
/// [AIToolApprovalCard.new] or directly from a live session [ToolApprovalRequest] via
/// [AIToolApprovalCard.fromRequest] (renders [SizedBox.shrink] when `request` is `null`).
class AIToolApprovalCard extends StatelessWidget {
  /// Creates an [AIToolApprovalCard] from an [AIToolApproval] payload.
  const AIToolApprovalCard({
    super.key,
    required this.approval,
    this.toolName,
    this.state = const AIToolApprovalIdle(),
    this.onAnswer,
    this.onApprove,
    this.onDecline,
  }) : request = null,
       _onApproveRequest = null,
       _onDeclineRequest = null;

  /// Creates an [AIToolApprovalCard] driven directly by a [ToolApprovalRequest].
  const AIToolApprovalCard.fromRequest({
    super.key,
    required this.request,
    this.state = const AIToolApprovalIdle(),
    ValueChanged<ToolApprovalRequest>? onApprove,
    ValueChanged<ToolApprovalRequest>? onDecline,
  }) : approval = null,
       toolName = null,
       onAnswer = null,
       onApprove = null,
       onDecline = null,
       _onApproveRequest = onApprove,
       _onDeclineRequest = onDecline;

  /// Approval payload when constructed directly.
  final AIToolApproval? approval;

  /// Optional tool name fallback shown when [AIToolApproval.title] is omitted.
  final String? toolName;

  /// Live [ToolApprovalRequest] when constructed via [AIToolApprovalCard.fromRequest].
  final ToolApprovalRequest? request;

  /// Current submission state of the card (idle, sending, sent, or failed).
  final AIToolApprovalState state;

  /// Optional combined decision callback.
  final ValueChanged<AIToolApprovalDecision>? onAnswer;

  /// Optional approve callback when constructed directly.
  final VoidCallback? onApprove;

  /// Optional decline callback when constructed directly.
  final VoidCallback? onDecline;

  final ValueChanged<ToolApprovalRequest>? _onApproveRequest;
  final ValueChanged<ToolApprovalRequest>? _onDeclineRequest;

  @override
  Widget build(BuildContext context) {
    final AIToolApproval data;
    final String? resolvedName;
    final VoidCallback handleApprove;
    final VoidCallback handleDecline;

    if (approval case final direct?) {
      data = direct;
      resolvedName = toolName;
      handleApprove = () {
        onApprove?.call();
        onAnswer?.call(AIToolApprovalDecision.allowed);
      };
      handleDecline = () {
        onDecline?.call();
        onAnswer?.call(AIToolApprovalDecision.declined);
      };
    } else if (request case final activeRequest?) {
      final formatted = activeRequest.call.name.replaceAll('_', ' ').trim();
      data = AIToolApproval(
        title: activeRequest.approval.title,
        message: activeRequest.approval.message,
        reason: activeRequest.reason.isEmpty ? null : activeRequest.reason,
        allowTitle: activeRequest.approval.allowTitle,
        declineTitle: activeRequest.approval.declineTitle,
      );
      resolvedName = formatted.isEmpty ? null : formatted;
      handleApprove = () => _onApproveRequest?.call(activeRequest);
      handleDecline = () => _onDeclineRequest?.call(activeRequest);
    } else {
      return const SizedBox.shrink();
    }

    final aiTheme = AITheme.of(context);
    final primary = aiTheme.primaryColor ?? Theme.of(context).colorScheme.primary;
    final onPrimary = aiTheme.onPrimaryColor ?? Theme.of(context).colorScheme.onPrimary;
    final error = aiTheme.errorColor ?? Theme.of(context).colorScheme.error;
    final textPrimary = aiTheme.textPrimaryColor ?? Theme.of(context).colorScheme.onSurface;
    final textSecondary =
        aiTheme.textSecondaryColor ?? Theme.of(context).colorScheme.onSurfaceVariant;

    final title = (data.title != null && data.title!.trim().isNotEmpty)
        ? data.title!.trim()
        : (resolvedName != null && resolvedName.isNotEmpty
              ? 'Allow $resolvedName?'
              : 'Allow tool call?');
    final allowLabel = (data.allowTitle != null && data.allowTitle!.trim().isNotEmpty)
        ? data.allowTitle!.trim()
        : 'Allow';
    final declineLabel = (data.declineTitle != null && data.declineTitle!.trim().isNotEmpty)
        ? data.declineTitle!.trim()
        : 'Decline';

    final isSending = state is AIToolApprovalSending;
    final isSent = state is AIToolApprovalSent || data.isAnswered;
    final sendingDecision = state is AIToolApprovalSending
        ? (state as AIToolApprovalSending).decision
        : null;
    final failed = state is AIToolApprovalFailed ? state as AIToolApprovalFailed : null;

    return Semantics(
      container: true,
      liveRegion: true,
      child: DecoratedBox(
        decoration: BoxDecoration(
          color: aiTheme.surfaceSubtleColor,
          borderRadius: BorderRadius.circular(14),
          border: Border.all(color: aiTheme.borderColor ?? Theme.of(context).colorScheme.outline),
        ),
        child: Padding(
          padding: const EdgeInsets.all(14),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            spacing: 8,
            children: [
              Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                spacing: 8,
                children: [
                  Icon(Icons.shield_outlined, size: 18, color: primary),
                  Expanded(
                    child: Text(
                      title,
                      style: TextStyle(
                        color: textPrimary,
                        fontSize: 14,
                        fontWeight: FontWeight.w600,
                      ),
                    ),
                  ),
                ],
              ),
              if (data.message case final msg? when msg.trim().isNotEmpty)
                Text(msg.trim(), style: TextStyle(color: textSecondary, fontSize: 13, height: 1.4)),
              if (data.reason case final reason? when reason.trim().isNotEmpty)
                Text(
                  reason.trim(),
                  style: TextStyle(
                    color: aiTheme.textTertiaryColor ?? textSecondary,
                    fontSize: 12,
                    fontStyle: FontStyle.italic,
                  ),
                ),
              if (failed != null)
                Text(
                  'Could not send your response. Please try again.',
                  style: TextStyle(color: error, fontSize: 12),
                ),
              if (isSent)
                Text(
                  (data.isDeclined ||
                          (state is AIToolApprovalSent &&
                              (state as AIToolApprovalSent).decision ==
                                  AIToolApprovalDecision.declined))
                      ? 'Declined'
                      : 'Allowed',
                  style: TextStyle(color: textSecondary, fontSize: 12, fontWeight: FontWeight.w500),
                )
              else
                Row(
                  mainAxisAlignment: MainAxisAlignment.end,
                  spacing: 8,
                  children: [
                    OutlinedButton(
                      onPressed: isSending ? null : handleDecline,
                      style: OutlinedButton.styleFrom(
                        foregroundColor: textPrimary,
                        side: BorderSide(color: aiTheme.borderColor ?? Colors.grey.shade400),
                        padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 8),
                        visualDensity: VisualDensity.compact,
                      ),
                      child: sendingDecision == AIToolApprovalDecision.declined
                          ? const SizedBox.square(
                              dimension: 14,
                              child: CircularProgressIndicator(strokeWidth: 2),
                            )
                          : Text(declineLabel),
                    ),
                    FilledButton(
                      onPressed: isSending ? null : handleApprove,
                      style: FilledButton.styleFrom(
                        backgroundColor: primary,
                        foregroundColor: onPrimary,
                        padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 8),
                        visualDensity: VisualDensity.compact,
                      ),
                      child: sendingDecision == AIToolApprovalDecision.allowed
                          ? SizedBox.square(
                              dimension: 14,
                              child: CircularProgressIndicator(strokeWidth: 2, color: onPrimary),
                            )
                          : Text(allowLabel),
                    ),
                  ],
                ),
            ],
          ),
        ),
      ),
    );
  }
}
