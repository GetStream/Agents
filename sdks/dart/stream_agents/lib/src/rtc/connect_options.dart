import 'package:stream_video_flutter/stream_video_flutter.dart' as video;

/// Which camera lens a voice session uses.
enum CameraFacing {
  /// The user-facing (selfie) camera lens.
  front,

  /// The rear-facing (environment) camera lens.
  back,
}

/// Maps [facing] to Stream Video's [video.FacingMode].
video.FacingMode facingModeOf(CameraFacing facing) => switch (facing) {
  CameraFacing.front => video.FacingMode.user,
  CameraFacing.back => video.FacingMode.environment,
};

/// How a voice session joins its call: the microphone on unless [muted], the camera on only
/// when [camera] is true and on [facing] (the back lens by default), and the loudspeaker.
///
/// All of it is set before joining, so a muted microphone and an unintended lens frame are never
/// published.
video.CallConnectOptions connectOptions({
  required bool muted,
  required bool camera,
  CameraFacing facing = CameraFacing.back,
}) => video.CallConnectOptions(
  microphone: video.TrackOption.fromSetting(enabled: !muted),
  camera: video.TrackOption.fromSetting(enabled: camera),
  cameraFacingMode: facingModeOf(facing),
  // Remote audio otherwise plays out of the earpiece, and an agent you talk to hands-free
  // wants the speaker.
  speakerDefaultOn: true,
);
