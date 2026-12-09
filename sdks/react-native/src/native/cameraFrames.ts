import { CameraFrames, registerCameraTrackSampler } from "@stream-io/stream-agents";
import { NativeEventEmitter } from "react-native";

import NativeStreamAgentsCameraFrames, { type CameraFrameEvent } from "../native-specs/NativeStreamAgentsCameraFrames";

export const CAMERA_FRAME_EVENT = "StreamAgentsCameraFramesOnFrame";

/**
 * Lets a `VoiceSession` sample the call's camera for the agent, through the native module that
 * reads the camera track's frames. Without the module, as in an app without Stream Video, nothing
 * is registered and the agent is told the camera showed nothing.
 */
export const registerCameraFrames = () => {
  const native = NativeStreamAgentsCameraFrames;
  if (!native) {
    return;
  }
  const events = new NativeEventEmitter(native);
  registerCameraTrackSampler((track, keep) => {
    const subscription = events.addListener(CAMERA_FRAME_EVENT, (event) => {
      const frame = event as CameraFrameEvent;
      if (frame.trackId === track.id) {
        keep(frame.capturedAt, () => native.jpeg(track.id, frame.frameId));
      }
    });
    native.start(track.id, CameraFrames.every, CameraFrames.longestSide, CameraFrames.quality, CameraFrames.keep + 1);
    return () => {
      native.stop(track.id);
      subscription.remove();
    };
  });
};
