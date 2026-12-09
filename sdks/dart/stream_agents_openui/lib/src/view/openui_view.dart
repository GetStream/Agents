import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart' show Material, MaterialType, Theme;
import 'package:flutter/widgets.dart';
import 'package:stream_agents_openui/src/core/openui_runtime.dart';
import 'package:stream_agents_openui/src/library/controls/controls.dart';
import 'package:stream_agents_openui/src/library/openui_component_scope.dart';
import 'package:stream_agents_openui/src/library/openui_library.dart';
import 'package:stream_agents_openui/src/library/openui_resolved_theme.dart';
import 'package:stream_agents_openui/src/library/openui_theme.dart';
import 'package:stream_agents_openui/src/library/openui_translations.dart';
import 'package:stream_agents_openui/src/view/openui_view_scope.dart';
import 'package:stream_agents_ui/stream_agents_ui.dart' show AIUIEntrance, AIUIView;

/// Shows the OpenUI of one reply: the components of [runtime]'s program from
/// its root down, each built by its type's builder in [library] and drawn
/// with [theme].
///
/// It shows nothing while the program has no root, and follows the program
/// as the reply streams and its state changes. While a query of the program
/// is loading, the whole view is dimmed, with a small spinner at its top end.
/// A component whose type has no builder shows nothing; in debug builds,
/// each such type is reported once per runtime with [debugPrint]. Each
/// component comes in with an [AIUIEntrance], so placed in an [AIUIView]
/// it animates as the reply's UI does.
///
/// Internal to the package.
@internal
class OpenUIView extends StatelessWidget {
  /// Creates the view of [runtime]'s program.
  ///
  /// The components are drawn with [theme] over the [OpenUITheme] around;
  /// what neither sets comes from the `AITheme` around.
  ///
  /// Media loads from the URL [mediaUrl] gives for it; only web links load
  /// unless it is given another function. A link a person taps opens with
  /// [onOpenLink] when [canOpenLink] lets it, or, without [canOpenLink],
  /// when it is a web or email link; without [onOpenLink], no link opens. What a component's builder throws goes to
  /// [FlutterError.reportError], then to [onBuildError] when it is given.
  const OpenUIView({
    super.key,
    required this.runtime,
    required this.library,
    this.theme,
    this.mediaUrl = openUIWebMediaUrl,
    this.onOpenLink,
    this.canOpenLink,
    this.onBuildError,
    this.onUntitledLabel,
  });

  /// The runtime of the reply's program.
  final OpenUIRuntime runtime;

  /// The builders of the program's components.
  final OpenUILibrary library;

  /// The look of the components, over the [OpenUITheme] around, or `null`.
  final OpenUIThemeData? theme;

  /// The function the program's media is loaded through.
  final OpenUIMediaUrl mediaUrl;

  /// The function that opens the links a person taps, or `null`.
  final OpenUIOpenLink? onOpenLink;

  /// The function that says whether a link opens, or `null` for web and
  /// email links only.
  final OpenUICanOpenLink? canOpenLink;

  /// The function that gets what a component's builder threw, or `null`.
  final OpenUIBuildErrorHandler? onBuildError;

  /// The function that gets, each time the view builds, the label of an
  /// action from a control without one, in the app's language
  /// ([OpenUITranslations.uiActionUntitled]), or `null`.
  final ValueChanged<String>? onUntitledLabel;

  // The component types without a builder each runtime has reported.
  static final _unknownTypes = Expando<Set<String>>();

  /// How opaque the view is while a query is loading.
  static const loadingOpacity = 0.7;

  @override
  Widget build(BuildContext context) {
    onUntitledLabel?.call(OpenUITranslations.of(context).uiActionUntitled);
    final data = OpenUITheme.of(context).merge(theme);
    final resolved = OpenUIResolvedTheme.resolve(context, override: theme);
    return OpenUITheme(
      data: data,
      // The components are drawn under Material 3 even in a Material 2 app, as
      // the Material controls they are built on, such as the checkbox, draw
      // their look only there.
      child: Theme(
        // ThemeData's constructors can't keep the rest of the app's theme.
        // ignore: deprecated_member_use
        data: Theme.of(context).copyWith(useMaterial3: true),
        // A Theme sets the icon theme from its data, so the one around stays.
        child: IconTheme(
          data: IconTheme.of(context),
          child: Material(
            type: MaterialType.transparency,
            child: DefaultTextStyle.merge(
              style: resolved.body.copyWith(color: resolved.text),
              child: IconTheme.merge(
                data: IconThemeData(color: resolved.text),
                child: ListenableBuilder(
                  listenable: Listenable.merge([runtime.root, runtime.streaming]),
                  builder: (context, _) {
                    final root = runtime.root.value;
                    if (root == null) return const SizedBox.shrink();
                    return OpenUIViewScope(
                      runtime: runtime,
                      library: library,
                      theme: resolved,
                      mediaUrl: mediaUrl,
                      openLink: onOpenLink,
                      canOpenLink: canOpenLink,
                      isStreaming: runtime.isStreaming,
                      unknownTypes: _unknownTypes[runtime] ??= {},
                      onBuildError: onBuildError,
                      child: _QueryLoading(
                        isLoading: runtime.isQueryLoading,
                        spacing: resolved.sSpacing,
                        child: OpenUINodeView(node: root),
                      ),
                    );
                  },
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }
}

// Dims [child] and shows a spinner at its top end while [isLoading] is true.
// Only the dim and the spinner build again when it changes.
class _QueryLoading extends StatelessWidget {
  const _QueryLoading({required this.isLoading, required this.spacing, required this.child});

  final ValueListenable<bool> isLoading;
  final double spacing;
  final Widget child;

  @override
  Widget build(BuildContext context) {
    return ValueListenableBuilder(
      valueListenable: isLoading,
      child: child,
      builder: (context, isLoading, child) {
        return Stack(
          children: [
            AnimatedOpacity(
              opacity: isLoading ? OpenUIView.loadingOpacity : 1,
              duration: const Duration(milliseconds: 200),
              curve: Curves.easeInOut,
              child: child,
            ),
            PositionedDirectional(
              top: spacing,
              end: spacing,
              child: Visibility(
                visible: isLoading,
                child: const OpenUISpinner(size: OpenUISpinnerSize.xs),
              ),
            ),
          ],
        );
      },
    );
  }
}
