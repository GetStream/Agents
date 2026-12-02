import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents/src/rtc/connect_options.dart';
import 'package:stream_video_flutter/stream_video_flutter.dart' as video;

void main() {
  group('connectOptions', () {
    test('a muted join never turns the microphone on', () {
      final options = connectOptions(muted: true, camera: false);

      expect(options.microphone, isA<video.TrackDisabled>());
    });

    test('an unmuted join turns the microphone on', () {
      final options = connectOptions(muted: false, camera: false);

      expect(options.microphone, isA<video.TrackEnabled>());
    });

    test('the camera is off unless asked for', () {
      final options = connectOptions(muted: false, camera: false);

      expect(options.camera, isA<video.TrackDisabled>());
    });

    test('a camera asked for starts on the back lens', () {
      final options = connectOptions(muted: false, camera: true);

      expect(options.camera, isA<video.TrackEnabled>());
      expect(options.cameraFacingMode, video.FacingMode.environment);
    });
  });
}
