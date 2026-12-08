// ignore: deprecated_member_use
import 'package:flutter/material.dart';
import 'package:stream_agents_voice/stream_agents_voice.dart';
import 'package:widgetbook/widgetbook.dart';

/// Curated themes wired into Widgetbook's [MaterialThemeAddon].
///
/// Uses [StreamAgentsVoiceThemeData.toVoiceThemeData] so both [AITheme] and [AIVoiceTheme]
/// stay synchronized whenever a reviewer switches themes, plus a plain Material 3 theme that
/// verifies the SDK's zero-wrapper fallback contract.
List<WidgetbookTheme<ThemeData>> buildWidgetbookThemes() => [
  WidgetbookTheme(name: 'Stream Light', data: StreamAgentsThemeData.light().toVoiceThemeData()),
  WidgetbookTheme(name: 'Stream Dark', data: StreamAgentsThemeData.dark().toVoiceThemeData()),
  WidgetbookTheme(
    name: 'Brand Emerald (Light)',
    data: StreamAgentsThemeData.brand(
      primary: const Color(0xFF0F766E),
      secondary: const Color(0xFF14B8A6),
    ).toVoiceThemeData(),
  ),
  WidgetbookTheme(
    name: 'Brand Violet (Dark)',
    data: StreamAgentsThemeData.brand(
      primary: const Color(0xFF8B5CF6),
      secondary: const Color(0xFFC084FC),
      brightness: Brightness.dark,
    ).toVoiceThemeData(),
  ),
  WidgetbookTheme(name: 'Plain Material 3 (Light)', data: ThemeData.light(useMaterial3: true)),
];

/// Manages a preview [ChangeNotifier] controller across Widgetbook knob rebuilds.
///
/// Whenever [config] changes, the previous controller is disposed and a fresh instance is created;
/// otherwise the same controller is preserved so interactive actions (sending messages, tapping
/// mute, toggling camera, approving tools) stay live in the canvas.
class PreviewControllerHost<T extends ChangeNotifier, K> extends StatefulWidget {
  const PreviewControllerHost({
    super.key,
    required this.config,
    required this.create,
    required this.builder,
  });

  final K config;
  final T Function(K config) create;
  final Widget Function(BuildContext context, T controller) builder;

  @override
  State<PreviewControllerHost<T, K>> createState() => _PreviewControllerHostState<T, K>();
}

class _PreviewControllerHostState<T extends ChangeNotifier, K>
    extends State<PreviewControllerHost<T, K>> {
  late T _controller = widget.create(widget.config);

  @override
  void didUpdateWidget(covariant PreviewControllerHost<T, K> oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.config != widget.config) {
      final previous = _controller;
      _controller = widget.create(widget.config);
      previous.dispose();
    }
  }

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => widget.builder(context, _controller);
}

/// Padded, centered container for previewing standalone components cleanly on both phone and
/// fluid desktop viewports.
class WidgetbookSurface extends StatelessWidget {
  const WidgetbookSurface({
    super.key,
    required this.child,
    this.maxWidth = 480,
    this.padding = const EdgeInsets.all(20),
    this.scrollable = true,
  });

  final Widget child;
  final double? maxWidth;
  final EdgeInsetsGeometry padding;
  final bool scrollable;

  @override
  Widget build(BuildContext context) {
    Widget content = Padding(
      padding: padding,
      child: maxWidth == null
          ? child
          : ConstrainedBox(
              constraints: BoxConstraints(maxWidth: maxWidth!),
              child: child,
            ),
    );
    if (scrollable) {
      content = SingleChildScrollView(child: content);
    }
    return Scaffold(body: Center(child: content));
  }
}

/// Displays a subtle snackbar feedback toast when a reviewer taps interactive callbacks in a
/// Widgetbook use case.
void showPreviewAction(BuildContext context, String message) {
  final messenger = ScaffoldMessenger.maybeOf(context);
  if (messenger == null) return;
  messenger
    ..hideCurrentSnackBar()
    ..showSnackBar(
      SnackBar(
        content: Text(message),
        duration: const Duration(milliseconds: 1400),
        behavior: SnackBarBehavior.floating,
      ),
    );
}
