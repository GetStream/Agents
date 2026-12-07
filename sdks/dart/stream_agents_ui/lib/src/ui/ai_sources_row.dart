import 'dart:async';

// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:stream_agents_ui/src/chat/chat.dart';
import 'package:url_launcher/url_launcher.dart';

import 'ai_theme.dart';

/// Horizontal scrollable row of clickable citation chips for [AISource] items.
///
/// Renders nothing when [sources] is empty. Tapping a chip with an `http://` or `https://` URL
/// invokes [onSourceTap] or falls back to opening the URL in the platform browser via
/// `url_launcher`.
class AISourcesRow extends StatelessWidget {
  /// Creates an [AISourcesRow].
  const AISourcesRow({
    super.key,
    required this.sources,
    this.onSourceTap,
    this.padding = EdgeInsets.zero,
    this.maxChipWidth = 220,
  });

  /// Cited sources to render as chips, in order.
  final List<AISource> sources;

  /// Optional handler invoked when the user taps a source chip with a safe HTTP(S) URL.
  final ValueChanged<AISource>? onSourceTap;

  /// Outer padding around the scrollable chip strip.
  final EdgeInsetsGeometry padding;

  /// Maximum width of an individual source chip before its label truncates. Defaults to `220`.
  final double maxChipWidth;

  void _handleTap(AISource source, Uri uri) {
    if (onSourceTap case final handleSource?) {
      handleSource(source);
      return;
    }
    unawaited(_launchExternal(uri));
  }

  @override
  Widget build(BuildContext context) {
    if (sources.isEmpty) return const SizedBox.shrink();

    final aiTheme = AITheme.of(context);
    final radius = BorderRadius.circular(10);
    final bg = aiTheme.surfaceSubtleColor ?? Theme.of(context).colorScheme.surfaceContainerLow;
    final border = aiTheme.borderSubtleColor ?? Theme.of(context).colorScheme.outlineVariant;
    final textStyle = TextStyle(
      color: aiTheme.textSecondaryColor ?? Theme.of(context).colorScheme.onSurfaceVariant,
      fontSize: 12,
      fontWeight: FontWeight.w500,
    );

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
              backgroundColor: bg,
              borderColor: border,
              textStyle: textStyle,
              onTap: switch (_safeHttpUri(source.url)) {
                final uri? => () => _handleTap(source, uri),
                null => null,
              },
            ),
        ],
      ),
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

  final AISource source;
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
        library: 'stream_agents_ui',
        context: ErrorDescription('while opening a cited source URL'),
      ),
    );
  }
}
