import 'package:flutter/foundation.dart';
import 'package:flutter/widgets.dart';
import 'package:stream_agents_openui/src/core/openui_node.dart';
import 'package:stream_agents_openui/src/core/openui_runtime.dart';
import 'package:stream_agents_openui/src/library/openui_library.dart';
import 'package:stream_agents_openui/src/library/openui_resolved_theme.dart';
import 'package:stream_agents_ui/internal.dart' show isOpenableLink;

/// Signature for the function a reply's media loads through: the URL to load
/// for [url], or `null` to load nothing.
typedef OpenUIMediaUrl = Uri? Function(Uri url);

/// Signature for the function that opens a link a person taps in a reply's
/// OpenUI.
///
/// Internal to the package.
@internal
typedef OpenUIOpenLink = void Function(Uri url);

/// Signature for the function that says whether a link a person taps in a
/// reply's OpenUI can open.
///
/// Internal to the package.
@internal
typedef OpenUICanOpenLink = bool Function(Uri url);

/// Signature for the function that gets what the builder of [node] threw.
///
/// Internal to the package.
@internal
typedef OpenUIBuildErrorHandler = void Function(ElementNode node, Object error, StackTrace stack);

/// Loads [url] when it is a web link, `http` or `https`, and nothing
/// otherwise.
///
/// Internal to the package.
@internal
Uri? openUIWebMediaUrl(Uri url) => _isWeb(url) ? url : null;

/// Opens [href], a link a person tapped in the OpenUI around [context], by
/// the way its view opens links, when it is well formed.
///
/// A link is well formed when it starts with a scheme of letters, digits,
/// `+`, `-` and `.` that begins with a letter, and has no whitespace or
/// control characters. Which schemes open, `tel` as well as `https`, the
/// view's [OpenUIViewScope.canOpenLink] decides.
///
/// Nothing opens outside a reply's OpenUI, when its view has no way to open
/// links, or when [href] is `null`, isn't well formed or can't open.
///
/// Internal to the package.
@internal
void openOpenUILink(BuildContext context, String? href) {
  // Read on a tap, outside a build, so without depending on the scope.
  final scope = context.getInheritedWidgetOfExactType<OpenUIViewScope>();
  final openLink = scope?.openLink;
  final url = openableOpenUILink(href, canOpen: scope?.canOpenLink);
  if (openLink == null || url == null) return;
  openLink(url);
}

/// The URL of [href] when it is well formed, a scheme then no whitespace or
/// control characters, and [canOpen] lets it open, and `null` otherwise.
///
/// The host decides which links open, as its `canOpen` does; without
/// [canOpen], [isOpenableLink] does, so a link to another app or a file
/// never opens.
///
/// Internal to the package.
@internal
Uri? openableOpenUILink(String? href, {OpenUICanOpenLink? canOpen}) {
  if (href == null || !_wellFormed.hasMatch(href)) return null;
  final url = Uri.tryParse(href);
  return url != null && (canOpen ?? isOpenableLink)(url) ? url : null;
}

// A scheme, then anything but whitespace and control characters.
final _wellFormed = RegExp(r'^[A-Za-z][A-Za-z0-9+\-.]*:[^\s\u0000-\u001f\u007f-\u009f]*$');

bool _isWeb(Uri url) => (url.isScheme('http') || url.isScheme('https')) && url.host.isNotEmpty;

/// What the components of a reply's OpenUI share: the library they are built
/// with, the theme they draw with, how media loads and links open, and
/// whether the reply is still streaming.
///
/// Internal to the package.
@internal
class OpenUIViewScope extends InheritedTheme {
  /// Creates the scope of the OpenUI below [child].
  const OpenUIViewScope({
    super.key,
    required this.runtime,
    required this.library,
    required this.theme,
    required this.mediaUrl,
    required this.openLink,
    this.canOpenLink,
    required this.isStreaming,
    required this.unknownTypes,
    this.onBuildError,
    required super.child,
  });

  /// The runtime of the reply's program, whose state components read and
  /// write.
  final OpenUIRuntime runtime;

  /// The library the components are built with.
  final OpenUILibrary library;

  /// The theme the components draw with.
  final OpenUIResolvedTheme theme;

  /// The function media loads through.
  final OpenUIMediaUrl mediaUrl;

  /// The function that opens links, or `null` when none open.
  final OpenUIOpenLink? openLink;

  /// The function that says whether a link can open, or `null` to open web
  /// and email links only ([isOpenableLink]).
  final OpenUICanOpenLink? canOpenLink;

  /// Whether the reply is still streaming.
  final bool isStreaming;

  /// The component types without a builder that the reply's OpenUI has
  /// reported in debug builds, each reported once.
  final Set<String> unknownTypes;

  /// The function that gets what a component's builder threw, after it has
  /// gone to [FlutterError.reportError], or `null`.
  final OpenUIBuildErrorHandler? onBuildError;

  /// The scope around [context], or `null` outside a reply's OpenUI.
  static OpenUIViewScope? maybeOf(BuildContext context) =>
      context.dependOnInheritedWidgetOfExactType<OpenUIViewScope>();

  /// The scope around [context].
  static OpenUIViewScope of(BuildContext context) {
    final scope = maybeOf(context);
    assert(scope != null, 'No OpenUIViewScope found: OpenUI components are built inside an OpenUIView.');
    return scope!;
  }

  // Carried into routes a component opens, such as a modal's sheet, with
  // [InheritedTheme.capture], so what they show is drawn as the view draws.
  @override
  Widget wrap(BuildContext context, Widget child) {
    return OpenUIViewScope(
      theme: theme,
      runtime: runtime,
      library: library,
      mediaUrl: mediaUrl,
      openLink: openLink,
      canOpenLink: canOpenLink,
      isStreaming: isStreaming,
      unknownTypes: unknownTypes,
      onBuildError: onBuildError,
      child: child,
    );
  }

  @override
  bool updateShouldNotify(OpenUIViewScope oldWidget) {
    return runtime != oldWidget.runtime ||
        library != oldWidget.library ||
        theme != oldWidget.theme ||
        mediaUrl != oldWidget.mediaUrl ||
        openLink != oldWidget.openLink ||
        canOpenLink != oldWidget.canOpenLink ||
        isStreaming != oldWidget.isStreaming ||
        !identical(unknownTypes, oldWidget.unknownTypes) ||
        onBuildError != oldWidget.onBuildError;
  }
}
