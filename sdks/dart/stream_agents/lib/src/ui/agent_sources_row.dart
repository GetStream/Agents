import 'dart:async';

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:stream_agents/src/chat/chat.dart';
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';
import 'package:url_launcher/url_launcher.dart';

import '_stream_theme_scope.dart';

/// Horizontal scrollable row of clickable citation chips for [AgentSource] items.
///
/// Renders nothing when [sources] is empty. Tapping a chip with an `http://` or `https://` URL
/// invokes [onSourceTap] or falls back to opening the URL in the platform browser via
/// `url_launcher`. Chips with non-HTTP URLs are rendered as non-interactive.
class AgentSourcesRow extends StatelessWidget {
  /// Creates an [AgentSourcesRow].
  const AgentSourcesRow({
    super.key,
    required this.sources,
    this.onSourceTap,
    this.padding = EdgeInsets.zero,
    this.maxChipWidth = 220,
  });

  /// Cited sources to render as chips, in order.
  final List<AgentSource> sources;

  /// Optional handler invoked when the user taps a source chip with a safe HTTP(S) URL.
  ///
  /// When `null`, tapping launches the URL externally via `url_launcher`.
  final ValueChanged<AgentSource>? onSourceTap;

  /// Outer padding around the scrollable chip strip.
  final EdgeInsetsGeometry padding;

  /// Maximum width of an individual source chip before its label truncates. Defaults to `220`.
  final double maxChipWidth;

  void _handleTap(AgentSource source, Uri uri) {
    if (onSourceTap case final handleSource?) {
      handleSource(source);
      return;
    }
    unawaited(_launchExternal(uri));
  }

  @override
  Widget build(BuildContext context) {
    if (sources.isEmpty) return const SizedBox.shrink();

    return EnsureStreamTheme.builder(
      builder: (context) {
        final colors = context.streamColorScheme;
        final textTheme = context.streamTextTheme;
        final radius = BorderRadius.circular(10);

        return SingleChildScrollView(
          scrollDirection: Axis.horizontal,
          padding: padding,
          child: Row(
            mainAxisSize: MainAxisSize.min,
            spacing: 8,
            children: [
              for (final source in sources)
                _SourceChip(
                  key: ValueKey<String>(source.id),
                  source: source,
                  radius: radius,
                  maxWidth: maxChipWidth,
                  backgroundColor: colors.backgroundSurfaceSubtle,
                  borderColor: colors.borderSubtle,
                  textStyle: textTheme.captionEmphasis.copyWith(color: colors.textSecondary),
                  onTap: switch (_safeHttpUri(source.url)) {
                    final uri? => () => _handleTap(source, uri),
                    null => null,
                  },
                ),
            ],
          ),
        );
      },
    );
  }
}

class _SourceChip extends StatelessWidget {
  const _SourceChip({
    super.key,
    required this.source,
    required this.radius,
    required this.maxWidth,
    required this.backgroundColor,
    required this.borderColor,
    required this.textStyle,
    required this.onTap,
  });

  final AgentSource source;
  final BorderRadius radius;
  final double maxWidth;
  final Color backgroundColor;
  final Color borderColor;
  final TextStyle textStyle;
  final VoidCallback? onTap;

  @override
  Widget build(BuildContext context) {
    return Material(
      color: backgroundColor,
      shape: RoundedRectangleBorder(
        borderRadius: radius,
        side: BorderSide(color: borderColor),
      ),
      clipBehavior: Clip.antiAlias,
      child: InkWell(
        onTap: onTap,
        child: ConstrainedBox(
          constraints: BoxConstraints(maxWidth: maxWidth),
          child: Padding(
            padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 6),
            child: Text(
              source.title,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: textStyle,
            ),
          ),
        ),
      ),
    );
  }
}

Uri? _safeHttpUri(String rawUrl) {
  final uri = Uri.tryParse(rawUrl.trim());
  if (uri == null) return null;
  final scheme = uri.scheme.toLowerCase();
  if ((scheme != 'http' && scheme != 'https') || uri.host.isEmpty) {
    return null;
  }
  return uri;
}

Future<void> _launchExternal(Uri uri) async {
  try {
    await launchUrl(uri, mode: LaunchMode.externalApplication);
  } on Object catch (error, stack) {
    FlutterError.reportError(
      FlutterErrorDetails(
        exception: error,
        stack: stack,
        library: 'stream_agents',
        context: ErrorDescription('while opening a cited source URL'),
      ),
    );
  }
}
