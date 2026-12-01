import 'package:stream_video_flutter/stream_video_flutter.dart' as video;

/// How a voice session joins its call: the microphone on unless [muted], the camera on only
/// when [camera] is true and on the back lens, and the loudspeaker.
///
/// All of it is set before joining, so a muted microphone and a front-facing frame are never
/// published.
video.CallConnectOptions connectOptions({required bool muted, required bool camera}) =>
    video.CallConnectOptions(
      microphone: video.TrackOption.fromSetting(enabled: !muted),
      camera: video.TrackOption.fromSetting(enabled: camera),
      cameraFacingMode: video.FacingMode.environment,
      // Remote audio otherwise plays out of the earpiece, and an agent you talk to hands-free
      // wants the speaker.
      speakerDefaultOn: true,
    );
