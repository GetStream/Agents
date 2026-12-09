import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';

/// A full-screen route that shows [child], such as an image, on black, to
/// pinch and pan with an [InteractiveViewer], with a close button that pops
/// it.
///
/// Internal to the package.
@internal
Route<void> a2uiMediaViewerRoute({required Widget child, String? semanticLabel}) {
  return PageRouteBuilder<void>(
    opaque: false,
    barrierColor: Colors.black,
    fullscreenDialog: true,
    pageBuilder: (context, animation, secondaryAnimation) =>
        _A2UIMediaViewer(semanticLabel: semanticLabel, child: child),
    transitionsBuilder: (context, animation, secondaryAnimation, child) =>
        FadeTransition(opacity: animation, child: child),
  );
}

class _A2UIMediaViewer extends StatelessWidget {
  const _A2UIMediaViewer({required this.semanticLabel, required this.child});

  final String? semanticLabel;
  final Widget child;

  @override
  Widget build(BuildContext context) {
    return Material(
      color: Colors.black,
      child: SafeArea(
        child: Stack(
          children: [
            Positioned.fill(
              child: Semantics(
                image: semanticLabel != null,
                label: semanticLabel,
                child: InteractiveViewer(
                  minScale: 1,
                  maxScale: _maxScale,
                  child: Center(child: child),
                ),
              ),
            ),
            PositionedDirectional(
              top: 8,
              end: 8,
              child: IconButton(
                tooltip: MaterialLocalizations.of(context).closeButtonTooltip,
                color: Colors.white,
                onPressed: () => Navigator.maybePop(context),
                icon: const Icon(Icons.close_rounded),
              ),
            ),
          ],
        ),
      ),
    );
  }
}

// How far the viewer zooms in.
const _maxScale = 5.0;
