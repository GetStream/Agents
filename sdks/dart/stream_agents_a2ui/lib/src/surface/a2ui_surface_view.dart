import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:stream_agents_a2ui/src/catalog/a2ui_catalog.dart';
import 'package:stream_agents_a2ui/src/catalog/a2ui_component_scope.dart';
import 'package:stream_agents_a2ui/src/catalog/a2ui_resolved_theme.dart';
import 'package:stream_agents_a2ui/src/catalog/a2ui_theme.dart';
import 'package:stream_agents_a2ui/src/core/a2ui_adapter.dart';
import 'package:stream_agents_a2ui/src/surface/a2ui_surface_scope.dart';
import 'package:stream_agents_ui/stream_agents_ui.dart';

/// Shows one surface of a reply's A2UI: its components from the root down,
/// each built by its type's builder in [catalog] and drawn with [theme].
///
/// It shows nothing until the surface's root component arrives, and follows
/// the surface as the agent changes it. Each component comes in with an
/// [AIUIEntrance], so placed in an [AIUIView] it animates as the reply's UI
/// does.
///
/// Internal to the package.
@internal
class A2UISurfaceView extends StatelessWidget {
  /// Creates the view of [surface].
  ///
  /// The surface is drawn with [theme] layered over the nearest [A2UITheme],
  /// and takes each value neither sets from the `AITheme` around it, so
  /// it follows light and dark mode.
  ///
  /// Media whose URL has a scheme loads from the URL [mediaUrl] gives for it:
  /// an image, a video's poster, a video and an audio clip. Only web links
  /// load unless it is given another function.
  ///
  /// A link a person's action opens, such as a button whose action is the
  /// agent's `openUrl`, goes to [onOpenLink], which decides whether it opens.
  /// Only `http`, `https`, `mailto` and `tel` links reach it, and a web link
  /// may have no host, so [onOpenLink] must check the link itself before it
  /// opens it. Without [onOpenLink], no link opens, and the surface's
  /// processor reports each one it couldn't open.
  const A2UISurfaceView({
    super.key,
    required this.surface,
    this.catalog = A2UICatalog.basic,
    this.theme,
    this.mediaUrl = a2uiWebMediaUrl,
    this.onOpenLink,
  });

  /// The surface to show.
  final A2UISurface surface;

  /// The builders of the surface's components.
  final A2UICatalog catalog;

  /// Overrides for the look of the surface's components, or `null` for none.
  final A2UIThemeData? theme;

  /// The function the surface's images, videos and audio clips are loaded
  /// through.
  final A2UIMediaUrl mediaUrl;

  /// The function that opens the links a person's actions open, or `null`.
  final A2UIOpenLink? onOpenLink;

  // The size of icons, as A2UI's basic catalog draws them.
  static const _iconSize = 24.0;

  @override
  Widget build(BuildContext context) {
    final override = this.theme;
    final theme = A2UIResolvedTheme.resolve(context, override: override);
    final view = A2UISurfaceScope(
      catalog: catalog,
      theme: theme,
      mediaUrl: mediaUrl,
      onOpenLink: onOpenLink,
      child: _MaterialTheme(
        theme: theme,
        child: DefaultTextStyle.merge(
          style: theme.body.copyWith(color: theme.text),
          child: IconTheme.merge(
            data: IconThemeData(color: theme.text, size: _iconSize),
            child: ListenableBuilder(
              listenable: surface,
              builder: (context, _) {
                final root = surface.root;
                if (root == null) return const SizedBox.shrink();
                return A2UINodeView(node: root);
              },
            ),
          ),
        ),
      ),
    );
    // A builder reading A2UITheme.of sees the surface's own overrides too.
    if (override == null) return view;
    return A2UITheme.merge(data: override, child: view);
  }
}

// Makes the Material widgets below [child] draw with [theme]'s colors, under
// Material 3 even in a Material 2 app, as the control kit's widgets draw their
// look only there. Everything else of the app's theme stays.
class _MaterialTheme extends StatelessWidget {
  const _MaterialTheme({required this.theme, required this.child});

  final A2UIResolvedTheme theme;

  final Widget child;

  @override
  Widget build(BuildContext context) {
    final material = Theme.of(context);
    return Theme(
      data: material.copyWith(
        // ThemeData's constructors can't keep the rest of the app's theme.
        // ignore: deprecated_member_use
        useMaterial3: true,
        colorScheme: material.colorScheme.copyWith(
          primary: theme.accent,
          onPrimary: theme.onAccent,
          surface: theme.surface,
          onSurface: theme.text,
          onSurfaceVariant: theme.secondaryText,
          outline: theme.border,
          error: theme.error,
        ),
      ),
      child: child,
    );
  }
}
