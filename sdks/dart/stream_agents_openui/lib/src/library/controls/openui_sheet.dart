import 'package:flutter/material.dart';
import 'package:meta/meta.dart';
import 'package:stream_agents_openui/src/view/openui_view_scope.dart';

/// Builds a sheet's content, which scrolls with [scrollController].
///
/// Internal to the package.
@internal
typedef OpenUISheetBuilder = Widget Function(BuildContext context, ScrollController scrollController);

/// A Material modal bottom sheet route of [builder]'s content, drawn with the
/// theme of the OpenUI at [context] and carrying the themes there, the
/// OpenUI's own included.
///
/// It has a drag handle, the surface color and rounded top corners, and closes
/// on a tap outside it or a drag down when [isDismissible]. Push it with
/// [Navigator.push]; [showOpenUISheet] does both.
///
/// Internal to the package.
@internal
ModalBottomSheetRoute<T> openUISheetRoute<T>(
  BuildContext context, {
  required OpenUISheetBuilder builder,
  bool isDismissible = true,
}) {
  final theme = OpenUIViewScope.of(context).theme;
  final navigator = Navigator.of(context);
  final localizations = MaterialLocalizations.of(context);
  return ModalBottomSheetRoute<T>(
    builder: (context) => _ScrollControllerHost(builder: builder),
    capturedThemes: InheritedTheme.capture(from: context, to: navigator.context),
    isScrollControlled: true,
    isDismissible: isDismissible,
    enableDrag: isDismissible,
    showDragHandle: true,
    useSafeArea: true,
    backgroundColor: theme.surface,
    elevation: 0,
    shape: RoundedRectangleBorder(borderRadius: BorderRadius.vertical(top: Radius.circular(theme.cornerRadius))),
    barrierLabel: localizations.scrimLabel,
    barrierOnTapHint: localizations.scrimOnTapHint(localizations.bottomSheetLabel),
  );
}

/// Shows [builder]'s content in a sheet made by [openUISheetRoute], under an
/// [OpenUISheetHeader] when there is a [title], and gives what it is popped
/// with.
///
/// Internal to the package.
@internal
Future<T?> showOpenUISheet<T>(
  BuildContext context, {
  required OpenUISheetBuilder builder,
  String? title,
  bool isDismissible = true,
}) {
  return Navigator.of(context).push(
    openUISheetRoute<T>(
      context,
      isDismissible: isDismissible,
      builder: title == null
          ? builder
          : (context, scrollController) => Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                OpenUISheetHeader(title: Text(title)),
                Flexible(child: builder(context, scrollController)),
              ],
            ),
    ),
  );
}

/// The header row of a sheet: its [title] and a button that closes it.
///
/// Internal to the package.
@internal
class OpenUISheetHeader extends StatelessWidget {
  /// Creates a sheet's header.
  const OpenUISheetHeader({super.key, required this.title, this.onClose});

  /// The sheet's title.
  final Widget title;

  /// Called by the close button, or `null` to pop the sheet.
  final VoidCallback? onClose;

  @override
  Widget build(BuildContext context) {
    final theme = OpenUIViewScope.of(context).theme;
    return Padding(
      padding: EdgeInsetsDirectional.only(start: theme.lSpacing, end: theme.sSpacing, bottom: theme.sSpacing),
      child: Row(
        spacing: theme.sSpacing,
        children: [
          Expanded(
            child: Semantics(
              header: true,
              child: DefaultTextStyle(
                style: theme.heading.copyWith(color: theme.text),
                maxLines: 2,
                overflow: TextOverflow.ellipsis,
                child: title,
              ),
            ),
          ),
          IconButton(
            icon: const Icon(Icons.close_rounded),
            color: theme.secondaryText,
            tooltip: MaterialLocalizations.of(context).closeButtonTooltip,
            onPressed: onClose ?? () => Navigator.of(context).maybePop(),
          ),
        ],
      ),
    );
  }
}

// Owns the scroll controller a sheet's content scrolls with.
class _ScrollControllerHost extends StatefulWidget {
  const _ScrollControllerHost({required this.builder});

  final OpenUISheetBuilder builder;

  @override
  State<_ScrollControllerHost> createState() => _ScrollControllerHostState();
}

class _ScrollControllerHostState extends State<_ScrollControllerHost> {
  final _controller = ScrollController();

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => widget.builder(context, _controller);
}
