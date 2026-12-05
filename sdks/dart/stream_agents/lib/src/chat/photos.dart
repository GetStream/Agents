import 'dart:convert';
import 'dart:math';
import 'dart:ui' as ui;

import 'package:flutter/foundation.dart';
import 'package:image/image.dart' as img;
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';
import 'package:stream_agents_core/stream_agents_core.dart';

import 'transfer_stub.dart' if (dart.library.isolate) 'transfer_io.dart';

/// Photos from the composer, as the router takes them.
///
/// A question takes an image by URL, and a phone has nowhere public to put one. So each is
/// shrunk and sent inline, as a data URI: a photo straight off the camera is several megabytes,
/// which is more than a model needs to read it.
abstract final class Photos {
  /// The longest side a photo is sent at, in pixels.
  static const longestSide = 1280;

  static const _quality = 70;

  /// How many photos are decoded and JPEG-encoded concurrently, capping peak RGBA memory.
  static const _concurrency = 3;

  /// Each photo as a JPEG data URI at most [longestSide] across, in its original order.
  ///
  /// Throws a [ConfigurationException] for a file that can't be read or isn't a photo, before anything is
  /// asked.
  static Future<List<AgentImage>> sources(List<XFile> photos) async {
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

  /// Each photo as a JPEG data URI at most [longestSide] across, separating unreadable or
  /// non-image files into `failed` instead of aborting on the first bad file.
  ///
  /// Both `images` and `failed` preserve the original order of [photos].
  static Future<({List<AgentImage> images, List<XFile> failed})> trySources(
    List<XFile> photos,
  ) async {
    if (photos.isEmpty) {
      return (images: const <AgentImage>[], failed: const <XFile>[]);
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
    final failed = <XFile>[];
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

  /// [photo] as a JPEG at most [longestSide] across, turned the way the camera held it.
  ///
  /// Throws a [ConfigurationException] when it can't be read, or doesn't read as an image.
  static Future<Uint8List> jpeg(XFile photo) async {
    final Uint8List bytes;
    try {
      bytes = await photo.readAsBytes();
    } on Exception {
      throw ConfigurationException('${photo.name} could not be read');
    }
    final ui.Image image;
    ui.Codec? codec;
    try {
      // `instantiateImageCodecWithSize` takes ownership of the `ImmutableBuffer` and disposes it
      // internally once the descriptor is created.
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
      // The platform's decoders throw an Exception for an unreadable file, or an Error on the web.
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

  /// How much a photo [width] by [height] shrinks to fit, never growing one.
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
