import 'package:flutter_test/flutter_test.dart';
import 'package:stream_agents_voice/src/rtc/connect_options.dart';
import 'package:stream_video_flutter/stream_video_flutter.dart' as video;

void main() {
  group('connectOptions', () {
    test('configures microphone, disabled camera default, and loudspeaker', () {
      final muted = connectOptions(muted: true, camera: false);
      expect(muted.microphone, isA<video.TrackDisabled>());
      expect(muted.camera, isA<video.TrackDisabled>());
      expect(muted.speakerDefaultOn, isTrue);

      final unmuted = connectOptions(muted: false, camera: false);
      expect(unmuted.microphone, isA<video.TrackEnabled>());
      expect(unmuted.camera, isA<video.TrackDisabled>());
    });

    test('enables camera with back lens default and maps CameraFacing values', () {
      final defaultLens = connectOptions(muted: false, camera: true);
      expect(defaultLens.camera, isA<video.TrackEnabled>());
      expect(defaultLens.cameraFacingMode, video.FacingMode.environment);

      final front = connectOptions(muted: false, camera: true, facing: CameraFacing.front);
      expect(front.camera, isA<video.TrackEnabled>());
      expect(front.cameraFacingMode, video.FacingMode.user);

      final back = connectOptions(muted: false, camera: true, facing: CameraFacing.back);
      expect(back.camera, isA<video.TrackEnabled>());
      expect(back.cameraFacingMode, video.FacingMode.environment);
    });
  });
}
