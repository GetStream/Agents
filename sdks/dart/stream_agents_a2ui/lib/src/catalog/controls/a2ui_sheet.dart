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
  return _A2UISheetRoute<T>(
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

// A modal bottom sheet that keeps its animation controller, so a drag on what
// it holds can move it as a drag on the sheet does.
class _A2UISheetRoute<T> extends ModalBottomSheetRoute<T> {
  _A2UISheetRoute({
    required super.builder,
    required super.isScrollControlled,
    super.useSafeArea,
    super.capturedThemes,
    super.barrierLabel,
    super.barrierOnTapHint,
    super.modalBarrierColor,
    super.backgroundColor,
    super.elevation,
    super.clipBehavior,
    super.shape,
  });

  AnimationController? _sheetController;

  @override
  AnimationController createAnimationController() => _sheetController = super.createAnimationController();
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

  // A drag down past the top of what the sheet holds drags the sheet down, as a
  // drag on its header does; let go, it closes when it was flung down or is
  // less than half open, and opens fully again otherwise.
  bool _onScroll(ScrollNotification notification) {
    final route = ModalRoute.of(context);
    if (route is! _A2UISheetRoute || notification.depth != 0) return false;
    final controller = route._sheetController;
    final height = context.size?.height;
    if (controller == null || height == null || height == 0) return false;
    switch (notification) {
      case OverscrollNotification(:final overscroll, dragDetails: _?) when overscroll < 0:
        controller.value += overscroll / height;
      case ScrollUpdateNotification(:final scrollDelta?, dragDetails: _?) when controller.value < 1 && scrollDelta > 0:
        controller.value += scrollDelta / height;
        _scrollController.jumpTo(_scrollController.position.minScrollExtent);
      case ScrollEndNotification(:final dragDetails) when controller.value < 1:
        final velocity = dragDetails?.primaryVelocity ?? 0;
        if (velocity > _closeVelocity || controller.value < _closeProgress) {
          if (route.isCurrent) Navigator.pop(context);
        } else {
          controller.forward();
        }
      default:
    }
    return false;
  }

  @override
  Widget build(BuildContext context) {
    return ConstrainedBox(
      constraints: BoxConstraints(maxHeight: MediaQuery.sizeOf(context).height * _maxHeightRatio),
      child: NotificationListener<ScrollNotification>(
        onNotification: _onScroll,
        child: ScrollConfiguration(
          // Clamping, so a drag past the top is an overscroll the sheet follows
          // rather than a bounce of what it holds.
          behavior: ScrollConfiguration.of(context).copyWith(physics: const ClampingScrollPhysics(), overscroll: false),
          child: widget.builder(context, _scrollController),
        ),
      ),
    );
  }
}

// The most of the screen's height a sheet takes.
const _maxHeightRatio = 0.9;

// How fast, in pixels a second, a drag down must end to close the sheet.
const _closeVelocity = 700.0;

// How open the sheet must be, let go, to open fully again rather than close.
const _closeProgress = 0.5;
