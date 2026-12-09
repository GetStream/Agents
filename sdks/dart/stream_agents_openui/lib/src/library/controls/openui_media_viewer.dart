import 'package:flutter/material.dart';
import 'package:meta/meta.dart';

/// Shows [builder]'s content full screen over the app, on a black page that
/// fades in, carrying the themes at [context], the OpenUI's own included.
///
/// The content is usually an [OpenUIMediaViewer].
///
/// Internal to the package.
@internal
Future<void> showOpenUIMediaViewer(BuildContext context, {required WidgetBuilder builder}) {
  final navigator = Navigator.of(context, rootNavigator: true);
  final themes = InheritedTheme.capture(from: context, to: navigator.context);
  return navigator.push(
    PageRouteBuilder<void>(
      fullscreenDialog: true,
      barrierLabel: MaterialLocalizations.of(context).modalBarrierDismissLabel,
      pageBuilder: (context, _, _) => themes.wrap(Builder(builder: builder)),
      transitionsBuilder: (context, animation, _, child) => FadeTransition(opacity: animation, child: child),
    ),
  );
}

/// A full-screen media page: [child] on black, with [header] at the top and
/// [footer] at the bottom while [showChrome].
///
/// Internal to the package.
@internal
class OpenUIMediaViewer extends StatelessWidget {
  /// Creates a media page.
  const OpenUIMediaViewer({super.key, required this.child, this.header, this.footer, this.showChrome = true});

  /// The media, usually a [PageView] of [OpenUIZoomableMedia].
  final Widget child;

  /// What shows over the top, such as a close button.
  final Widget? header;

  /// What shows over the bottom, such as a caption.
  final Widget? footer;

  /// Whether [header] and [footer] show.
  final bool showChrome;

  @override
  Widget build(BuildContext context) {
    Widget chrome(Widget content, Alignment alignment) => Align(
      alignment: alignment,
      child: IgnorePointer(
        ignoring: !showChrome,
        child: AnimatedOpacity(
          opacity: showChrome ? 1 : 0,
          duration: const Duration(milliseconds: 200),
          child: ColoredBox(
            color: Colors.black54,
            child: SafeArea(
              top: alignment == Alignment.topCenter,
              bottom: alignment == Alignment.bottomCenter,
              child: content,
            ),
          ),
        ),
      ),
    );
    return Material(
      color: Colors.black,
      child: IconTheme.merge(
        data: const IconThemeData(color: Colors.white),
        child: DefaultTextStyle.merge(
          style: const TextStyle(color: Colors.white),
          child: Stack(
            fit: StackFit.expand,
            children: [
              child,
              if (header case final header?) chrome(header, Alignment.topCenter),
              if (footer case final footer?) chrome(footer, Alignment.bottomCenter),
            ],
          ),
        ),
      ),
    );
  }
}

/// [child] that pinches and pans to zoom, up to four times.
///
/// Internal to the package.
@internal
class OpenUIZoomableMedia extends StatelessWidget {
  /// Creates zoomable media.
  const OpenUIZoomableMedia({super.key, required this.child});

  /// The media.
  final Widget child;

  @override
  Widget build(BuildContext context) {
    return InteractiveViewer(maxScale: 4, child: Center(child: child));
  }
}
