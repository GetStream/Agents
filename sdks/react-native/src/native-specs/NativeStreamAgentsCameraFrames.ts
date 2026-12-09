import type { TurboModule } from "react-native";
import { TurboModuleRegistry } from "react-native";

/**
 * A frame the camera showed, as `StreamAgentsCameraFramesOnFrame` carries it: the local video
 * track it came from, the frame's id on that track, and when it was taken, in Unix milliseconds.
 */
export type CameraFrameEvent = {
  trackId: string;
  frameId: number;
  capturedAt: number;
};

/**
 * Codegen spec of the native module that samples the call's own camera for the agent: it reads
 * the frames a local video track publishes and holds one every `every` milliseconds, upright and
 * at most `longestSide` pixels on its longest side, the newest `keep` of them. `jpeg` encodes a
 * held frame as a base64 JPEG of `quality` (0 to 1), and rejects once the frame is gone.
 */
export interface Spec extends TurboModule {
  start(trackId: string, every: number, longestSide: number, quality: number, keep: number): void;
  stop(trackId: string): void;
  jpeg(trackId: string, frameId: number): Promise<string>;

  addListener(eventName: string): void;
  removeListeners(count: number): void;
}

// `get` returns null when absent: the module is only compiled in when the app has Stream Video's
// WebRTC (`@stream-io/react-native-webrtc`), and importing the package must not throw without it.
export default TurboModuleRegistry.get<Spec>("StreamAgentsCameraFrames");
