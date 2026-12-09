import 'package:flutter/widgets.dart';

/// An image loaded from [url], with [loadingBuilder] shown while it loads and [errorBuilder] when
/// it fails to.
///
/// Exported from `internal.dart` for the renderers. With no builders, it shows nothing while
/// loading or after a failure.
class AINetworkImage extends StatelessWidget {
  /// Creates an [AINetworkImage].
  const AINetworkImage(
    this.url, {
    super.key,
    this.fit,
    this.width,
    this.height,
    this.alignment = Alignment.center,
    this.semanticLabel,
    this.cacheWidth,
    this.cacheHeight,
    this.loadingBuilder,
    this.errorBuilder,
  });

  /// The image's address.
  final String url;

  /// How the image fills its box.
  final BoxFit? fit;

  /// The box's width.
  final double? width;

  /// The box's height.
  final double? height;

  /// Where the image sits in its box.
  final AlignmentGeometry alignment;

  /// What the image shows, for screen readers.
  final String? semanticLabel;

  /// The width, in device pixels, to decode the image at. With only one of [cacheWidth] and
  /// [cacheHeight], the image keeps its proportions.
  final int? cacheWidth;

  /// The height, in device pixels, to decode the image at.
  final int? cacheHeight;

  /// Shown while the image loads.
  final WidgetBuilder? loadingBuilder;

  /// Shown when the image fails to load, with the error, as [Image.errorBuilder].
  final ImageErrorWidgetBuilder? errorBuilder;

  @override
  Widget build(BuildContext context) => Image.network(
    url,
    fit: fit,
    width: width,
    height: height,
    alignment: alignment,
    semanticLabel: semanticLabel,
    cacheWidth: cacheWidth,
    cacheHeight: cacheHeight,
    loadingBuilder: (context, child, progress) {
      if (progress == null) return child;
      return loadingBuilder?.call(context) ?? SizedBox(width: width, height: height);
    },
    errorBuilder: (context, error, stackTrace) =>
        errorBuilder?.call(context, error, stackTrace) ?? SizedBox(width: width, height: height),
  );
}
