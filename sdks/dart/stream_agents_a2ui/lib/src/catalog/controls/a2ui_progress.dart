import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';

/// The size of an [A2UIProgress].
///
/// Internal to the package.
@internal
enum A2UIProgressSize {
  /// 16 pixels across, a 2-pixel stroke: in a button or a line of text.
  small(16, 2),

  /// 20 pixels across, a 2-pixel stroke: in place of an image or a clip.
  medium(20, 2),

  /// 32 pixels across, a 3-pixel stroke: in place of a whole card.
  large(32, 3);

  const A2UIProgressSize(this.dimension, this.strokeWidth);

  /// How wide and high the spinner is.
  final double dimension;

  /// How thick its arc is.
  final double strokeWidth;
}

/// A spinning [CircularProgressIndicator] in [color], of [size], centered.
///
/// Internal to the package.
@internal
class A2UIProgress extends StatelessWidget {
  /// Creates an [A2UIProgress].
  const A2UIProgress({super.key, required this.color, this.size = A2UIProgressSize.medium});

  /// The arc's color, such as the theme's `secondaryText`.
  final Color color;

  /// How large it is.
  final A2UIProgressSize size;

  @override
  Widget build(BuildContext context) {
    return Center(
      child: SizedBox.square(
        dimension: size.dimension,
        child: CircularProgressIndicator(strokeWidth: size.strokeWidth, color: color),
      ),
    );
  }
}
