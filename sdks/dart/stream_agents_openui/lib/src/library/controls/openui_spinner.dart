import 'package:flutter/material.dart';
import 'package:meta/meta.dart';
import 'package:stream_agents_openui/src/view/openui_view_scope.dart';

/// The sizes of an [OpenUISpinner]: the box it takes, the indicator in it and
/// its stroke.
///
/// Internal to the package.
@internal
enum OpenUISpinnerSize {
  /// 16 points, a 12-point indicator.
  xs(16, 12, 2),

  /// 20 points, a 15-point indicator.
  sm(20, 15, 2),

  /// 24 points, an 18-point indicator.
  md(24, 18, 2.5),

  /// 32 points, a 24-point indicator.
  lg(32, 24, 3);

  const OpenUISpinnerSize(this.box, this.indicator, this.stroke);

  /// The box the spinner takes.
  final double box;

  /// The indicator's size.
  final double indicator;

  /// The indicator's stroke.
  final double stroke;
}

/// A [CircularProgressIndicator] of [size], in [color] or the accent of the
/// OpenUI around it.
///
/// Internal to the package.
@internal
class OpenUISpinner extends StatelessWidget {
  /// Creates a spinner.
  const OpenUISpinner({super.key, this.size = OpenUISpinnerSize.sm, this.color});

  /// How big it is.
  final OpenUISpinnerSize size;

  /// Its color, or `null` for the accent.
  final Color? color;

  @override
  Widget build(BuildContext context) {
    return SizedBox.square(
      dimension: size.box,
      child: Center(
        child: SizedBox.square(
          dimension: size.indicator,
          child: CircularProgressIndicator(
            strokeWidth: size.stroke,
            color: color ?? OpenUIViewScope.of(context).theme.accent,
          ),
        ),
      ),
    );
  }
}
