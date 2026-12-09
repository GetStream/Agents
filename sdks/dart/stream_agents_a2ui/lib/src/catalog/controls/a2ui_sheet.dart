import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:stream_agents_a2ui/src/catalog/a2ui_resolved_theme.dart';

/// Builds what a sheet holds, scrolled by [scrollController].
///
/// Internal to the package.
@internal
typedef A2UISheetBuilder = Widget Function(BuildContext context, ScrollController scrollController);

/// A Material modal bottom sheet in [theme]: [A2UIResolvedTheme.surface] with
/// [A2UIResolvedTheme.cornerRadius] top corners, as tall as what [builder]
/// returns and at most nine tenths of the screen, dismissed by a tap on the
/// scrim or a drag down.
///
/// Push it with [NavigatorState.push] and keep it to close it with
/// [NavigatorState.removeRoute]. [capturedThemes] carries the themes of the
/// place it opens from, such as `InheritedTheme.capture(from: context, to:
/// navigator.context)`. The sheet has no header: put an [A2UISheetHeader] at
/// the top of what [builder] returns.
///
/// Internal to the package.
@internal
ModalBottomSheetRoute<T> a2uiSheetRoute<T>(
  BuildContext context, {
  required A2UIResolvedTheme theme,
  required A2UISheetBuilder builder,
  CapturedThemes? capturedThemes,
}) {
  final localizations = MaterialLocalizations.of(context);
  return ModalBottomSheetRoute<T>(
    isScrollControlled: true,
    useSafeArea: true,
    capturedThemes: capturedThemes,
    barrierLabel: localizations.scrimLabel,
    barrierOnTapHint: localizations.scrimOnTapHint(localizations.bottomSheetLabel),
    modalBarrierColor: Colors.black54,
    backgroundColor: theme.surface,
    elevation: 0,
    clipBehavior: Clip.antiAlias,
    shape: RoundedRectangleBorder(borderRadius: BorderRadius.vertical(top: Radius.circular(theme.cornerRadius))),
    builder: (context) => _A2UISheetBody(builder: builder),
  );
}

/// The top row of a sheet: its [title], when it has one, and a close button
/// that pops the sheet.
///
/// Internal to the package.
@internal
class A2UISheetHeader extends StatelessWidget {
  /// Creates an [A2UISheetHeader].
  const A2UISheetHeader({super.key, required this.theme, this.title});

  /// The theme the header is drawn with.
  final A2UIResolvedTheme theme;

  /// The sheet's title, or `null` for none.
  final String? title;

  @override
  Widget build(BuildContext context) {
    final title = this.title;
    return Padding(
      padding: const EdgeInsetsDirectional.fromSTEB(16, 8, 8, 0),
      child: Row(
        children: [
          Expanded(
            child: title == null
                ? const SizedBox.shrink()
                : Semantics(
                    header: true,
                    child: Text(title, style: theme.heading(3).copyWith(color: theme.text)),
                  ),
          ),
          IconButton(
            tooltip: MaterialLocalizations.of(context).closeButtonTooltip,
            color: theme.secondaryText,
            onPressed: () => Navigator.maybePop(context),
            icon: const Icon(Icons.close_rounded),
          ),
        ],
      ),
    );
  }
}

// What a sheet holds, with the scroll controller it owns, at most nine tenths
// of the screen's height.
class _A2UISheetBody extends StatefulWidget {
  const _A2UISheetBody({required this.builder});

  final A2UISheetBuilder builder;

  @override
  State<_A2UISheetBody> createState() => _A2UISheetBodyState();
}

class _A2UISheetBodyState extends State<_A2UISheetBody> {
  final _scrollController = ScrollController();

  @override
  void dispose() {
    _scrollController.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return ConstrainedBox(
      constraints: BoxConstraints(maxHeight: MediaQuery.sizeOf(context).height * _maxHeightRatio),
      child: widget.builder(context, _scrollController),
    );
  }
}

// The most of the screen's height a sheet takes.
const _maxHeightRatio = 0.9;
