import 'dart:convert';
import 'dart:math';
import 'dart:ui' as ui;

import 'package:flutter/foundation.dart';
import 'package:image/image.dart' as img;
import 'package:stream_agents_core/stream_agents_core.dart';

import 'ai_request_options.dart';
import 'transfer_stub.dart' if (dart.library.isolate) 'transfer_io.dart';

/// Photos from the composer, encoded as JPEG data URIs for [Responses.create].
///
/// Each photo is shrunk to at most [longestSide] pixels on its longest side so large camera
/// captures fit comfortably inside router payloads.
abstract final class Photos {
  /// The longest side a photo is sent at, in pixels.
  static const longestSide = 1280;

  static const _quality = 70;

  /// How many photos are decoded and JPEG-encoded concurrently, capping peak RGBA memory.
  static const _concurrency = 3;

  /// Encodes each attachment in [photos] as a JPEG data URI at most [longestSide] across, in
  /// original order.
  ///
  /// Throws a [ConfigurationException] for any attachment that cannot be read or is not an image.
  static Future<List<AgentImage>> sources(List<ComposerAttachment> photos) async {
    if (photos.isEmpty) return const [];
    final encoded = List<AgentImage?>.filled(photos.length, null);
    var next = 0;
    Object? failure;
    StackTrace? failureStack;
    Future<void> worker() async {
      while (next < photos.length && failure == null) {
        final index = next++;
        try {
          encoded[index] = AgentImage(
            'data:image/jpeg;base64,${base64Encode(await jpeg(photos[index]))}',
          );
        } on Object catch (error, stack) {
          failure ??= error;
          failureStack ??= stack;
        }
      }
    }

    await Future.wait([for (var i = 0; i < min(_concurrency, photos.length); i++) worker()]);
    if (failure != null) {
      Error.throwWithStackTrace(failure!, failureStack!);
    }
    return [for (final image in encoded) image!];
  }

  /// Encodes each attachment in [photos] as a JPEG data URI, collecting unreadable or non-image
  /// attachments in `failed` instead of aborting on the first failure.
  static Future<({List<AgentImage> images, List<ComposerAttachment> failed})> trySources(
    List<ComposerAttachment> photos,
  ) async {
    if (photos.isEmpty) {
      return (images: const <AgentImage>[], failed: const <ComposerAttachment>[]);
    }
    final encoded = List<AgentImage?>.filled(photos.length, null);
    var next = 0;
    Future<void> worker() async {
      while (next < photos.length) {
        final index = next++;
        try {
          encoded[index] = AgentImage(
            'data:image/jpeg;base64,${base64Encode(await jpeg(photos[index]))}',
          );
        } on ConfigurationException {
          // Left null so [photos[index]] is collected in [failed] in original order.
        }
      }
    }

    await Future.wait([for (var i = 0; i < min(_concurrency, photos.length); i++) worker()]);
    final images = <AgentImage>[];
    final failed = <ComposerAttachment>[];
    for (var i = 0; i < photos.length; i++) {
      final image = encoded[i];
      if (image != null) {
        images.add(image);
      } else {
        failed.add(photos[i]);
      }
    }
    return (images: images, failed: failed);
  }

  /// Decodes and re-encodes [photo] as a JPEG at most [longestSide] across.
  ///
  /// Throws a [ConfigurationException] when [photo] cannot be read or is not a valid image.
  static Future<Uint8List> jpeg(ComposerAttachment photo) async {
    final Uint8List bytes;
    try {
      bytes = await photo.readAsBytes();
    } on Exception {
      throw ConfigurationException('${photo.name} could not be read');
    }
    final ui.Image image;
    ui.Codec? codec;
    try {
      codec = await ui.instantiateImageCodecWithSize(
        await ui.ImmutableBuffer.fromUint8List(bytes),
        getTargetSize: (width, height) {
          final shrink = scale(width, height);
          return ui.TargetImageSize(
            width: max(1, (width * shrink).round()),
            height: max(1, (height * shrink).round()),
          );
        },
      );
      image = (await codec.getNextFrame()).image;
    } on Object {
      throw ConfigurationException('${photo.name} is not a photo: the agent takes only photos');
    } finally {
      codec?.dispose();
    }
    final ByteData? rgba;
    final int width;
    final int height;
    try {
      rgba = await image.toByteData();
      width = image.width;
      height = image.height;
    } on Object {
      throw ConfigurationException('${photo.name} is not a photo: the agent takes only photos');
    } finally {
      image.dispose();
    }
    if (rgba == null) {
      throw ConfigurationException('${photo.name} is not a photo: the agent takes only photos');
    }
    final transferable = TransferableTypedData.fromList([
      rgba.buffer.asUint8List(rgba.offsetInBytes, rgba.lengthInBytes),
    ]);
    return compute(_encode, (rgba: transferable, width: width, height: height));
  }

  /// How much a photo [width] by [height] shrinks to fit [longestSide], never growing one.
  static double scale(int width, int height) =>
      width <= 0 || height <= 0 ? 1 : min(1, longestSide / max(width, height));

  static Uint8List _encode(({TransferableTypedData rgba, int width, int height}) raw) =>
      img.encodeJpg(
        img.Image.fromBytes(
          width: raw.width,
          height: raw.height,
          bytes: raw.rgba.materialize(),
          numChannels: 4,
        ),
        quality: _quality,
      );
}
