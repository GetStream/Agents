// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:meta/meta.dart';
import 'package:stream_agents/src/state/state.dart';
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';

import '_stream_theme_scope.dart';

/// Shared compact inline status/error banner used by `AgentChatView` and `AgentVoiceView`.
@internal
class AgentStatusBanner extends StatelessWidget {
  /// Creates an [AgentStatusBanner].
  const AgentStatusBanner({
    super.key,
    required this.icon,
    required this.message,
    required this.onAction,
    this.actionLabel = 'Retry',
    this.isError = true,
    this.padding = const EdgeInsets.symmetric(horizontal: 16, vertical: 6),
  });

  /// Leading status icon.
  final IconData icon;

  /// Single-line or wrapped status message.
  final String message;

  /// Action button callback (typically retry).
  final VoidCallback onAction;

  /// Action button label. Defaults to `'Retry'`.
  final String actionLabel;

  /// When `true`, styles the border, icon, and text using [StreamColorScheme.accentError].
  final bool isError;

  /// Outer padding around the banner.
  final EdgeInsetsGeometry padding;

  @override
  Widget build(BuildContext context) {
    return EnsureStreamTheme.builder(
      builder: (context) {
        final colors = context.streamColorScheme;
        final textTheme = context.streamTextTheme;
        final accent = isError ? colors.accentError : colors.textSecondary;
        final border = isError ? colors.accentError.withValues(alpha: 0.4) : colors.borderSubtle;
        final textColor = isError ? colors.accentError : colors.textPrimary;

        return Semantics(
          liveRegion: true,
          child: Padding(
            padding: padding,
            child: DecoratedBox(
              decoration: BoxDecoration(
                color: colors.backgroundSurfaceSubtle,
                borderRadius: BorderRadius.circular(12),
                border: Border.all(color: border),
              ),
              child: Padding(
                padding: EdgeInsets.symmetric(horizontal: 12, vertical: isError ? 6 : 8),
                child: Row(
                  spacing: 8,
                  children: [
                    Icon(icon, size: 18, color: accent),
                    Expanded(
                      child: Text(
                        message,
                        style: textTheme.captionDefault.copyWith(color: textColor),
                      ),
                    ),
                    TextButton(onPressed: onAction, child: Text(actionLabel)),
                  ],
                ),
              ),
            ),
          ),
        );
      },
    );
  }
}

/// Compact rounded banner communicating an offline or connection-error state with an inline retry
/// action.
///
/// Defaults to offline copy (`"You're offline"` / `"Check your internet connection and try
/// again."`) with a softly tinted circular [Icons.wifi_off_rounded] badge and an inline retry
/// button. Works standalone inside any [MaterialApp] without manual [StreamTheme] setup.
class AgentOfflineBanner extends StatelessWidget {
  /// Creates an [AgentOfflineBanner].
  const AgentOfflineBanner({
    super.key,
    required this.onRetry,
    this.title,
    this.message,
    this.retryLabel = 'Retry',
    this.icon = Icons.wifi_off_rounded,
    this.padding = const EdgeInsets.symmetric(horizontal: 16, vertical: 8),
  });

  /// Called when the user taps the retry button.
  final VoidCallback onRetry;

  /// Primary heading shown in the banner. Defaults to `"You're offline"`.
  final String? title;

  /// Secondary description shown beneath [title].
  final String? message;

  /// Label for the inline retry button. Defaults to `'Retry'`.
  final String retryLabel;

  /// Leading icon shown inside the tinted badge. Defaults to [Icons.wifi_off_rounded].
  final IconData icon;

  /// Outer padding around the banner card.
  final EdgeInsetsGeometry padding;

  static const String _defaultTitle = "You're offline";
  static const String _defaultMessage = 'Check your internet connection and try again.';

  @override
  Widget build(BuildContext context) {
    return EnsureStreamTheme.builder(
      builder: (context) {
        final colors = context.streamColorScheme;
        final textTheme = context.streamTextTheme;
        final effectiveTitle = title ?? _defaultTitle;
        final effectiveMessage = message ?? _defaultMessage;

        return Semantics(
          liveRegion: true,
          container: true,
          label: '$effectiveTitle. $effectiveMessage',
          child: Padding(
            padding: padding,
            child: DecoratedBox(
              decoration: BoxDecoration(
                color: colors.backgroundErrorSubtle,
                borderRadius: BorderRadius.circular(14),
                border: Border.all(color: colors.accentError.withValues(alpha: 0.3)),
              ),
              child: Padding(
                padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
                child: Row(
                  spacing: 12,
                  children: [
                    Container(
                      width: 36,
                      height: 36,
                      decoration: BoxDecoration(
                        color: colors.accentError.withValues(alpha: 0.14),
                        shape: BoxShape.circle,
                      ),
                      alignment: Alignment.center,
                      child: Icon(icon, size: 18, color: colors.accentError),
                    ),
                    Expanded(
                      child: Column(
                        mainAxisSize: MainAxisSize.min,
                        crossAxisAlignment: CrossAxisAlignment.start,
                        spacing: 2,
                        children: [
                          Text(
                            effectiveTitle,
                            style: textTheme.bodyEmphasis.copyWith(color: colors.textPrimary),
                          ),
                          Text(
                            effectiveMessage,
                            style: textTheme.captionDefault.copyWith(color: colors.textSecondary),
                          ),
                        ],
                      ),
                    ),
                    FilledButton.tonalIcon(
                      onPressed: onRetry,
                      icon: const Icon(Icons.refresh_rounded, size: 16),
                      label: Text(retryLabel),
                      style: FilledButton.styleFrom(
                        padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
                        visualDensity: VisualDensity.compact,
                      ),
                    ),
                  ],
                ),
              ),
            ),
          ),
        );
      },
    );
  }
}

/// Centered full-screen connection failure view for empty or failed agent sessions.
///
/// Automatically distinguishes offline errors (via [isOfflineError]) from general connection
/// failures, displaying tailored copy and iconography alongside a prominent pill-shaped retry
/// button.
class AgentErrorView extends StatelessWidget {
  /// Creates an [AgentErrorView].
  const AgentErrorView({
    super.key,
    required this.error,
    required this.onRetry,
    this.isOffline,
    this.title,
    this.message,
    this.retryLabel = 'Retry',
    this.icon,
    this.padding = const EdgeInsets.all(24),
  });

  /// The failure object (for example an `AgentsException` or network error) being displayed.
  final Object error;

  /// Called when the user taps the retry button.
  final VoidCallback onRetry;

  /// Explicit offline override. When `null`, inferred via [isOfflineError].
  final bool? isOffline;

  /// Optional custom heading overriding the default offline or connection-error title.
  final String? title;

  /// Optional custom body copy overriding the default user-facing error message.
  final String? message;

  /// Label for the retry button. Defaults to `'Retry'`.
  final String retryLabel;

  /// Optional custom icon overriding [Icons.wifi_off_rounded] / [Icons.error_outline_rounded].
  final IconData? icon;

  /// Outer padding around the centered error card.
  final EdgeInsetsGeometry padding;

  @override
  Widget build(BuildContext context) {
    return EnsureStreamTheme.builder(
      builder: (context) {
        final colors = context.streamColorScheme;
        final textTheme = context.streamTextTheme;
        final offline = isOffline ?? isOfflineError(error);

        final effectiveIcon =
            icon ?? (offline ? Icons.wifi_off_rounded : Icons.error_outline_rounded);
        final effectiveTitle = title ?? (offline ? "You're offline" : "Couldn't connect");
        final effectiveMessage =
            message ??
            (offline
                ? 'Check your internet connection and try again.'
                : userFacingErrorMessage(error, isOffline: false));

        return Semantics(
          liveRegion: true,
          container: true,
          label: '$effectiveTitle. $effectiveMessage',
          child: Center(
            child: Padding(
              padding: padding,
              child: ConstrainedBox(
                constraints: const BoxConstraints(maxWidth: 360),
                child: DecoratedBox(
                  decoration: BoxDecoration(
                    color: colors.backgroundSurfaceSubtle,
                    borderRadius: BorderRadius.circular(20),
                    border: Border.all(color: colors.borderSubtle),
                  ),
                  child: Padding(
                    padding: const EdgeInsets.symmetric(horizontal: 24, vertical: 28),
                    child: Column(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        Container(
                          width: 56,
                          height: 56,
                          decoration: BoxDecoration(
                            color: colors.accentError.withValues(alpha: 0.12),
                            shape: BoxShape.circle,
                          ),
                          alignment: Alignment.center,
                          child: Icon(effectiveIcon, size: 28, color: colors.accentError),
                        ),
                        const SizedBox(height: 16),
                        Text(
                          effectiveTitle,
                          textAlign: TextAlign.center,
                          style: textTheme.headingSm.copyWith(color: colors.textPrimary),
                        ),
                        const SizedBox(height: 8),
                        Text(
                          effectiveMessage,
                          textAlign: TextAlign.center,
                          style: textTheme.bodyDefault.copyWith(color: colors.textSecondary),
                        ),
                        const SizedBox(height: 20),
                        FilledButton.icon(
                          onPressed: onRetry,
                          icon: const Icon(Icons.refresh_rounded, size: 18),
                          label: Text(retryLabel),
                          style: FilledButton.styleFrom(
                            shape: const StadiumBorder(),
                            padding: const EdgeInsets.symmetric(horizontal: 24, vertical: 12),
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
              ),
            ),
          ),
        );
      },
    );
  }
}
