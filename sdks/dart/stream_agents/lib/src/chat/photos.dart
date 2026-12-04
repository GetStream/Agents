import 'dart:convert';
import 'dart:math';
import 'dart:ui' as ui;

import 'package:flutter/foundation.dart';
import 'package:image/image.dart' as img;
import 'package:stream_chat_flutter_ai/stream_chat_flutter_ai.dart';
import 'package:stream_agents/src/core/core.dart';

/// Photos from the composer, as the router takes them.
///
/// A question takes an image by URL, and a phone has nowhere public to put one. So each is
/// shrunk and sent inline, as a data URI: a photo straight off the camera is several megabytes,
/// which is more than a model needs to read it.
abstract final class Photos {
  /// The longest side a photo is sent at, in pixels.
  static const longestSide = 1280;

  static const _quality = 70;

  /// Each photo as a JPEG data URI at most [longestSide] across.
  ///
  /// Throws an [ArgumentError] for a file that can't be read or isn't a photo, before anything is
  /// asked.
  static Future<List<AgentImage>> sources(List<XFile> photos) async => [
    for (final photo in photos)
      AgentImage('data:image/jpeg;base64,${base64Encode(await jpeg(photo))}'),
  ];

  /// [photo] as a JPEG at most [longestSide] across, turned the way the camera held it.
  ///
  /// Throws an [ArgumentError] when it can't be read, or doesn't read as an image.
  static Future<Uint8List> jpeg(XFile photo) async {
    final Uint8List bytes;
    try {
      bytes = await photo.readAsBytes();
    } on Exception {
      throw ArgumentError.value(photo.name, 'photos', '${photo.name} could not be read');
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
      // The platform's decoders throw an Exception for an unreadable file, or an Error on the web.
    } on Object {
      throw ArgumentError.value(
        photo.name,
        'photos',
        '${photo.name} is not a photo: the agent takes only photos',
      );
    } finally {
      codec?.dispose();
    }
    final rgba = await image.toByteData();
    final (width, height) = (image.width, image.height);
    image.dispose();
    return compute(_encode, (rgba: rgba!, width: width, height: height));
  }

  /// How much a photo [width] by [height] shrinks to fit, never growing one.
  static double scale(int width, int height) =>
      width <= 0 || height <= 0 ? 1 : min(1, longestSide / max(width, height));

  static Uint8List _encode(({ByteData rgba, int width, int height}) raw) => img.encodeJpg(
    img.Image.fromBytes(
      width: raw.width,
      height: raw.height,
      bytes: raw.rgba.buffer,
      numChannels: 4,
    ),
    quality: _quality,
  );
}
