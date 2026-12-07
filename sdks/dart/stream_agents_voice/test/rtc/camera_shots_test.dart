import 'dart:async';
import 'dart:typed_data';

import 'package:fake_async/fake_async.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:image/image.dart' as image;
import 'package:stream_agents_voice/src/rtc/camera_jpeg.dart';
import 'package:stream_agents_voice/src/rtc/camera_shots.dart';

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
  group('CameraShots', () {
    final asked = DateTime.utc(2026, 10, 27, 12);

    CameraShot? Function() camera(Future<Uint8List?> Function() take, {Object track = 'back'}) =>
        () => (track: track, take: take);

    Future<Uint8List> asTaken(Uint8List picture) async => picture;

    List<List<int>> jpegsOf(List<CameraPicture> pictures) => [
      for (final picture in pictures) picture.jpeg,
    ];

    test('captures at fixed cadence from ask time and pipelines serial encoding', () {
      // Takes the requested count sequentially and respects CameraShots.between.
      fakeAsync((async) {
        var asking = 0;
        final shots = CameraShots(camera(() async => Uint8List.fromList([asking += 1])), asTaken);
        List<CameraPicture>? looked;

        unawaited(shots.look(asked, 3).then((pictures) => looked = pictures));
        async.elapse(CameraShots.between - const Duration(milliseconds: 1));
        expect(asking, 1);

        async.elapse(const Duration(milliseconds: 1));
        expect(asking, 2);

        async.elapse(const Duration(seconds: 2));
        expect(jpegsOf(looked!), [
          [1],
          [2],
          [3],
        ]);
      });

      // Cadence counts from ask time, not capture completion time.
      fakeAsync((async) {
        var asking = 0;
        final shots = CameraShots(
          camera(() async {
            asking += 1;
            await Future<void>.delayed(const Duration(milliseconds: 300));
            return Uint8List.fromList([asking]);
          }),
          asTaken,
        );

        unawaited(shots.look(asked, 2));
        async.elapse(CameraShots.between);
        expect(asking, 2);
      });

      // Takes next frames on time while serializing slow encoding one at a time.
      fakeAsync((async) {
        var asking = 0;
        final encoding = <Completer<Uint8List>>[];
        final shots = CameraShots(camera(() async => Uint8List.fromList([asking += 1])), (picture) {
          final encoded = Completer<Uint8List>();
          encoding.add(encoded);
          return encoded.future.then((prefix) => Uint8List.fromList([...prefix, ...picture]));
        });
        List<CameraPicture>? looked;

        unawaited(shots.look(asked, 3).then((pictures) => looked = pictures));
        async.elapse(CameraShots.between * 2);

        expect(asking, 3);
        expect(encoding, hasLength(1));

        for (var i = 0; i < 3; i++) {
          encoding[i].complete(Uint8List.fromList([9]));
          async.flushMicrotasks();
        }

        expect(jpegsOf(looked!), [
          [9, 1],
          [9, 2],
          [9, 3],
        ]);
      });
    });

    test(
      'handles missing camera, capture errors, and per-track owed frame deduplication',
      () async {
        expect(await CameraShots(() => null, asTaken).look(asked, 3), isEmpty);

        // Leaves out a frame whose platform capture throws.
        fakeAsync((async) {
          var asking = 0;
          final shots = CameraShots(
            camera(
              () async =>
                  (asking += 1) == 1 ? throw StateError('no frame') : Uint8List.fromList([2]),
            ),
            asTaken,
          );
          List<CameraPicture>? looked;

          unawaited(shots.look(asked, 2).then((pictures) => looked = pictures));
          async.elapse(const Duration(seconds: 1));

          expect(jpegsOf(looked!), [
            [2],
          ]);
        });

        // Same track still owing a frame is not asked twice.
        fakeAsync((async) {
          final owed = Completer<Uint8List?>();
          var asking = 0;
          final shots = CameraShots(
            camera(() {
              asking += 1;
              return owed.future;
            }),
            asTaken,
          );

          unawaited(shots.look(asked, 1));
          unawaited(shots.look(asked, 1));
          async.flushMicrotasks();
          expect(asking, 1);
        });

        // A replacement track is asked independently of an older track still owing a frame.
        fakeAsync((async) {
          var track = 'back';
          final asking = <String>[];
          final shots = CameraShots(
            () => (
              track: track,
              take: () {
                asking.add(track);
                return Completer<Uint8List?>().future;
              },
            ),
            asTaken,
          );

          unawaited(shots.look(asked, 1));
          track = 'back-2';
          unawaited(shots.look(asked, 1));
          async.flushMicrotasks();
          expect(asking, ['back', 'back-2']);
        });
      },
    );

    test('stop aborts encoding, waiting, and pending captures while sharing owed frames', () {
      // Stopped while encoding returns empty immediately.
      fakeAsync((async) {
        final shots = CameraShots(
          camera(() async => Uint8List.fromList([1])),
          (_) => Completer<Uint8List>().future,
        );
        List<CameraPicture>? looked;

        unawaited(shots.look(asked, 1).then((pictures) => looked = pictures));
        async.flushMicrotasks();
        shots.stop();
        async.flushMicrotasks();
        expect(looked, isEmpty);
      });

      // Stopped between pictures returns empty immediately and takes no more frames.
      fakeAsync((async) {
        var asking = 0;
        final shots = CameraShots(camera(() async => Uint8List.fromList([asking += 1])), asTaken);
        List<CameraPicture>? looked;

        unawaited(shots.look(asked, 3).then((pictures) => looked = pictures));
        async.flushMicrotasks();
        shots.stop();
        async.flushMicrotasks();
        expect(looked, isEmpty);

        async.elapse(const Duration(seconds: 2));
        expect(asking, 1);
      });

      // Stopped after taking multiple frames discards already-taken pictures too.
      fakeAsync((async) {
        final shots = CameraShots(camera(() async => Uint8List.fromList([1])), asTaken);
        List<CameraPicture>? looked;

        unawaited(shots.look(asked, 3).then((pictures) => looked = pictures));
        async.elapse(const Duration(milliseconds: 600));
        shots.stop();
        async.elapse(const Duration(seconds: 1));
        expect(looked, isEmpty);
      });

      // Stopped while a track owes a frame returns empty immediately and shares the owed frame
      // with a subsequent look.
      fakeAsync((async) {
        final owed = Completer<Uint8List?>();
        var asking = 0;
        final shots = CameraShots(
          camera(() {
            asking += 1;
            return owed.future;
          }),
          asTaken,
        );
        List<CameraPicture>? first;
        List<CameraPicture>? second;

        unawaited(shots.look(asked, 1).then((pictures) => first = pictures));
        async.flushMicrotasks();
        shots.stop();
        async.flushMicrotasks();
        expect(first, isEmpty);

        unawaited(shots.look(asked, 1).then((pictures) => second = pictures));
        owed.complete(Uint8List.fromList([1]));
        async.flushMicrotasks();

        expect(asking, 1);
        expect(jpegsOf(second!), [
          [1],
        ]);
      });
    });
  });

  group('cameraJpeg', () {
    test('resizes large PNG/JPEG frames to 1024px max side, recompresses small frames, and '
        'rejects non-images', () async {
      final landscape = await cameraJpeg(image.encodePng(_picture(1920, 1080)));
      final decodedLandscape = image.JpegDecoder().decode(landscape)!;
      expect((decodedLandscape.width, decodedLandscape.height), (1024, 576));

      final portrait = await cameraJpeg(image.encodeJpg(_picture(720, 1280)));
      final decodedPortrait = image.JpegDecoder().decode(portrait)!;
      expect((decodedPortrait.width, decodedPortrait.height), (576, 1024));

      final smallInput = image.encodeJpg(_picture(640, 480));
      final small = await cameraJpeg(smallInput);
      final decodedSmall = image.JpegDecoder().decode(small)!;
      expect((decodedSmall.width, decodedSmall.height), (640, 480));
      expect(small.length, lessThan(smallInput.length));

      await expectLater(cameraJpeg(Uint8List.fromList([1, 2, 3])), throwsFormatException);
    });
  });
}
