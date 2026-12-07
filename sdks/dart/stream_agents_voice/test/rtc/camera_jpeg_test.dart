import 'dart:typed_data';

import 'package:flutter_test/flutter_test.dart';
import 'package:image/image.dart' as image;
import 'package:stream_agents_voice/src/rtc/camera_jpeg.dart';

/// A picture of [width] by [height] with something in it, as a camera would hand one over.
image.Image _picture(int width, int height) {
  final picture = image.Image(width: width, height: height);
  for (final pixel in picture) {
    pixel
      ..r = pixel.x % 256
      ..g = pixel.y % 256
      ..b = 128;
  }
  return picture;
}

void main() {
  group('cameraJpeg', () {
    test(
      'resizes large PNG/JPEG frames to 1024px max side and recompresses small frames',
      () async {
        // iOS landscape PNG -> 1024 wide, same aspect ratio.
        final landscape = await cameraJpeg(image.encodePng(_picture(1920, 1080)));
        final decodedLandscape = image.JpegDecoder().decode(landscape)!;
        expect((decodedLandscape.width, decodedLandscape.height), (1024, 576));

        // Android portrait JPEG -> 1024 tall, same aspect ratio.
        final portrait = await cameraJpeg(image.encodeJpg(_picture(720, 1280), quality: 100));
        final decodedPortrait = image.JpegDecoder().decode(portrait)!;
        expect((decodedPortrait.width, decodedPortrait.height), (576, 1024));

        // Small JPEG keeps its dimensions while re-encoding at lower size.
        final smallInput = image.encodeJpg(_picture(640, 480), quality: 100);
        final small = await cameraJpeg(smallInput);
        final decodedSmall = image.JpegDecoder().decode(small)!;
        expect((decodedSmall.width, decodedSmall.height), (640, 480));
        expect(small.length, lessThan(smallInput.length));
      },
    );

    test('refuses something that is not a picture', () async {
      await expectLater(cameraJpeg(Uint8List.fromList([1, 2, 3])), throwsFormatException);
    });
  });
}
