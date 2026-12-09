// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:stream_agents_voice/stream_agents_voice.dart';
import 'package:widgetbook/widgetbook.dart';

import '../support/preview_host.dart';

WidgetbookFolder buildErrorsThemesFolder() => WidgetbookFolder(
  name: '06 · Errors & Themes',
  children: [
    _buildErrorViewComponent(),
    _buildOfflineBannerComponent(),
    _buildThemeTokensComponent(),
  ],
);

WidgetbookComponent _buildErrorViewComponent() => WidgetbookComponent(
  name: 'SessionErrorState',
  useCases: [
    WidgetbookUseCase(
      name: 'Connection Failure vs Offline',
      builder: (context) {
        final isOffline = context.knobs.boolean(label: 'Offline Variant');
        final customTitle = context.knobs.stringOrNull(label: 'Custom Title', defaultToNull: true);
        final retryLabel = context.knobs.string(label: 'Retry Label', initialValue: 'Retry');
        return Scaffold(
          body: SessionErrorState(
            error: isOffline
                ? const TransportException('Network unreachable')
                : const RouterException(503, 'Service unavailable', requestId: 'req_503'),
            isOffline: isOffline,
            title: customTitle?.isEmpty == true ? null : customTitle,
            retryLabel: retryLabel,
            onRetry: () => showPreviewAction(context, 'Retry tapped'),
          ),
        );
      },
    ),
  ],
);

WidgetbookComponent _buildOfflineBannerComponent() => WidgetbookComponent(
  name: 'OfflineBanner',
  useCases: [
    WidgetbookUseCase(
      name: 'Inline Banner',
      builder: (context) {
        final title = context.knobs.stringOrNull(label: 'Custom Title', defaultToNull: true);
        final retryLabel = context.knobs.string(label: 'Retry Label', initialValue: 'Retry');
        return WidgetbookSurface(
          child: OfflineBanner(
            title: title?.isEmpty == true ? null : title,
            retryLabel: retryLabel,
            onRetry: () => showPreviewAction(context, 'Reconnect tapped'),
          ),
        );
      },
    ),
  ],
);

WidgetbookComponent _buildThemeTokensComponent() => WidgetbookComponent(
  name: 'Theme Tokens (AITheme & VoiceTheme)',
  useCases: [
    WidgetbookUseCase(
      name: 'Resolved Color Swatches',
      builder: (context) {
        final ai = AITheme.of(context);
        final voice = VoiceTheme.of(context);
        final tokens = <(String, Color?)>[
          ('backgroundColor', ai.backgroundColor),
          ('surfaceColor', ai.surfaceColor),
          ('surfaceSubtleColor', ai.surfaceSubtleColor),
          ('borderColor', ai.borderColor),
          ('primaryColor', ai.primaryColor),
          ('onPrimaryColor', ai.onPrimaryColor),
          ('textPrimaryColor', ai.textPrimaryColor),
          ('textSecondaryColor', ai.textSecondaryColor),
          ('errorColor', ai.errorColor),
          ('successColor', ai.successColor),
          ('warningColor', ai.warningColor),
          ('userBubbleColor', ai.userBubbleColor),
          ('composerFillColor', ai.composerFillColor),
          ('codeBlockBackgroundColor', ai.codeBlockBackgroundColor),
          ('voice.controlBackground', voice.controlBackgroundColor),
          ('voice.activeControlBg', voice.activeControlBackgroundColor),
          ('voice.endCallBg', voice.endCallBackgroundColor),
          ('voice.captionBg', voice.captionBackgroundColor),
        ];

        return WidgetbookSurface(
          maxWidth: 640,
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            spacing: 16,
            children: [
              Text(
                'Active Theme Tokens',
                style: TextStyle(
                  color: ai.textPrimaryColor,
                  fontSize: 18,
                  fontWeight: FontWeight.w600,
                ),
              ),
              Wrap(
                spacing: 10,
                runSpacing: 10,
                children: [
                  for (final (name, color) in tokens)
                    _TokenSwatch(name: name, color: color ?? Colors.transparent),
                ],
              ),
              Text(
                'Voice Visualizer Palettes',
                style: TextStyle(
                  color: ai.textPrimaryColor,
                  fontSize: 15,
                  fontWeight: FontWeight.w600,
                ),
              ),
              _PaletteRow(label: 'Agent colors', colors: voice.agentColors ?? const []),
              _PaletteRow(label: 'User colors', colors: voice.userColors ?? const []),
            ],
          ),
        );
      },
    ),
  ],
);

class _TokenSwatch extends StatelessWidget {
  const _TokenSwatch({required this.name, required this.color});

  final String name;
  final Color color;

  @override
  Widget build(BuildContext context) {
    final ai = AITheme.of(context);
    final hex = '#${color.toARGB32().toRadixString(16).padLeft(8, '0').toUpperCase()}';
    return SizedBox(
      width: 190,
      child: DecoratedBox(
        decoration: BoxDecoration(
          color: ai.surfaceSubtleColor,
          borderRadius: BorderRadius.circular(10),
          border: Border.all(color: ai.borderColor ?? Colors.grey),
        ),
        child: Padding(
          padding: const EdgeInsets.all(8),
          child: Row(
            spacing: 8,
            children: [
              Container(
                width: 28,
                height: 28,
                decoration: BoxDecoration(
                  color: color,
                  borderRadius: BorderRadius.circular(6),
                  border: Border.all(color: ai.borderColor ?? Colors.grey),
                ),
              ),
              Expanded(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(
                      name,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                        color: ai.textPrimaryColor,
                        fontSize: 11,
                        fontWeight: FontWeight.w600,
                      ),
                    ),
                    Text(
                      hex,
                      style: TextStyle(
                        color: ai.textTertiaryColor,
                        fontSize: 10,
                        fontFamily: 'monospace',
                      ),
                    ),
                  ],
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

class _PaletteRow extends StatelessWidget {
  const _PaletteRow({required this.label, required this.colors});

  final String label;
  final List<Color> colors;

  @override
  Widget build(BuildContext context) {
    final ai = AITheme.of(context);
    return Row(
      spacing: 8,
      children: [
        SizedBox(
          width: 100,
          child: Text(label, style: TextStyle(color: ai.textSecondaryColor, fontSize: 12)),
        ),
        for (final color in colors)
          Container(
            width: 32,
            height: 20,
            decoration: BoxDecoration(
              color: color,
              borderRadius: BorderRadius.circular(6),
              border: Border.all(color: ai.borderColor ?? Colors.grey),
            ),
          ),
      ],
    );
  }
}
