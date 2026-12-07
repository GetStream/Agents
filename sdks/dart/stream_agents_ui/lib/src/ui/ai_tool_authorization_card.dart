// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:stream_agents_ui/src/chat/chat.dart';

import 'ai_theme.dart';

/// Interactive Material 3 card prompting the user to connect an external OAuth provider for a tool
/// call (e.g. `"Connect Gmail"` / `"Not now"`), with expiry awareness.
class AIToolAuthorizationCard extends StatelessWidget {
  /// Creates an [AIToolAuthorizationCard].
  const AIToolAuthorizationCard({
    super.key,
    required this.authorization,
    this.state = const AIToolAuthorizationIdle(),
    this.onConnect,
    this.onDecline,
    this.clock,
  });

  /// Sign-in metadata from the tool call.
  final AIToolAuthorization authorization;

  /// Current submission state of the sign-in flow.
  final AIToolAuthorizationState state;

  /// Called when the user taps Connect.
  final VoidCallback? onConnect;

  /// Called when the user taps Not now.
  final VoidCallback? onDecline;

  /// Optional clock used to evaluate [AIToolAuthorization.expiresAt] in tests.
  final DateTime Function()? clock;

  bool get _isExpired {
    if (authorization.status == AIToolAuthorizationStatus.expired) return true;
    final expiresAt = authorization.expiresAt;
    if (expiresAt == null) return false;
    return (clock ?? DateTime.now)().toUtc().isAfter(expiresAt.toUtc());
  }

  @override
  Widget build(BuildContext context) {
    final aiTheme = AITheme.of(context);
    final primary = aiTheme.primaryColor ?? Theme.of(context).colorScheme.primary;
    final onPrimary = aiTheme.onPrimaryColor ?? Theme.of(context).colorScheme.onPrimary;
    final error = aiTheme.errorColor ?? Theme.of(context).colorScheme.error;
    final success = aiTheme.successColor ?? const Color(0xFF16A34A);
    final textPrimary = aiTheme.textPrimaryColor ?? Theme.of(context).colorScheme.onSurface;
    final textSecondary =
        aiTheme.textSecondaryColor ?? Theme.of(context).colorScheme.onSurfaceVariant;

    final expired = _isExpired;
    final isConnecting = state is AIToolAuthorizationConnecting;
    final isDeclining = state is AIToolAuthorizationDeclining;
    final isBusy = isConnecting || isDeclining;
    final isConnected =
        authorization.status == AIToolAuthorizationStatus.connected ||
        state is AIToolAuthorizationConnected;
    final isDeclined =
        authorization.status == AIToolAuthorizationStatus.declined ||
        state is AIToolAuthorizationDeclined;
    final hasFailed =
        authorization.status == AIToolAuthorizationStatus.failed ||
        state is AIToolAuthorizationFailed;

    final connectLabel =
        authorization.providerName != null && authorization.providerName!.trim().isNotEmpty
        ? 'Connect ${authorization.providerName!.trim()}'
        : 'Connect';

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
                  Icon(Icons.link_rounded, size: 18, color: primary),
                  Expanded(
                    child: Text(
                      authorization.title,
                      style: TextStyle(
                        color: textPrimary,
                        fontSize: 14,
                        fontWeight: FontWeight.w600,
                      ),
                    ),
                  ),
                ],
              ),
              if (authorization.message case final msg? when msg.trim().isNotEmpty)
                Text(msg.trim(), style: TextStyle(color: textSecondary, fontSize: 13, height: 1.4)),
              if (hasFailed)
                Text(
                  'Connection did not finish. Please try again.',
                  style: TextStyle(color: error, fontSize: 12),
                ),
              if (isConnected)
                Row(
                  spacing: 6,
                  children: [
                    Icon(Icons.check_circle_rounded, size: 15, color: success),
                    Text(
                      'Connected',
                      style: TextStyle(color: success, fontSize: 12, fontWeight: FontWeight.w500),
                    ),
                  ],
                )
              else if (isDeclined)
                Text(
                  'Declined',
                  style: TextStyle(color: textSecondary, fontSize: 12, fontWeight: FontWeight.w500),
                )
              else if (expired)
                Text(
                  'This sign-in link has expired.',
                  style: TextStyle(color: textSecondary, fontSize: 12),
                )
              else
                Row(
                  mainAxisAlignment: MainAxisAlignment.end,
                  spacing: 8,
                  children: [
                    if (onDecline != null)
                      OutlinedButton(
                        onPressed: isBusy ? null : onDecline,
                        style: OutlinedButton.styleFrom(
                          foregroundColor: textPrimary,
                          side: BorderSide(color: aiTheme.borderColor ?? Colors.grey.shade400),
                          padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 8),
                          visualDensity: VisualDensity.compact,
                        ),
                        child: isDeclining
                            ? const SizedBox.square(
                                dimension: 14,
                                child: CircularProgressIndicator(strokeWidth: 2),
                              )
                            : const Text('Not now'),
                      ),
                    if (onConnect != null)
                      FilledButton(
                        onPressed: isBusy ? null : onConnect,
                        style: FilledButton.styleFrom(
                          backgroundColor: primary,
                          foregroundColor: onPrimary,
                          padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 8),
                          visualDensity: VisualDensity.compact,
                        ),
                        child: isConnecting
                            ? SizedBox.square(
                                dimension: 14,
                                child: CircularProgressIndicator(strokeWidth: 2, color: onPrimary),
                              )
                            : Text(connectLabel),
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
