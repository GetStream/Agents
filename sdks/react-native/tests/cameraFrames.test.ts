import { CameraFrames, type CameraTrackSampler } from "@stream-io/stream-agents";
import { DeviceEventEmitter } from "react-native";

import { CAMERA_FRAME_EVENT, registerCameraFrames } from "../src/native/cameraFrames";

let mockSampler: CameraTrackSampler | undefined;
jest.mock("@stream-io/stream-agents", () => ({
  ...jest.requireActual("@stream-io/stream-agents"),
  registerCameraTrackSampler: (sampler: CameraTrackSampler | undefined) => {
    mockSampler = sampler;
  },
}));

// What the native module was told, in order. Null when the app was built without it.
let told: string[] = [];
let mockNativeModule: object | null = null;
const camera = () => ({
  start: (trackId: string, every: number, longestSide: number, quality: number) =>
    told.push(`start ${trackId} ${every} ${longestSide} ${quality}`),
  stop: (trackId: string) => told.push(`stop ${trackId}`),
  addListener: () => undefined,
  removeListeners: () => undefined,
});
jest.mock("../src/native-specs/NativeStreamAgentsCameraFrames", () => ({
  __esModule: true,
  get default() {
    return mockNativeModule;
  },
}));

const frame = (trackId: string, jpeg: string, capturedAt: number) =>
  DeviceEventEmitter.emit(CAMERA_FRAME_EVENT, { trackId, jpeg, capturedAt });

beforeEach(() => {
  told = [];
  mockSampler = undefined;
  mockNativeModule = null;
});

describe("registerCameraFrames", () => {
  it("leaves the camera unsampled in an app built without the native module", () => {
    registerCameraFrames();
    expect(mockSampler).toBeUndefined();
  });

  it("samples a track natively at the JS SDK's pace and size, and keeps only that track's frames", () => {
    mockNativeModule = camera();
    registerCameraFrames();
    const kept: [string, number][] = [];
    const stop = mockSampler!({ id: "track-1" }, (jpeg, capturedAt) => kept.push([jpeg, capturedAt]));
    expect(told).toEqual([`start track-1 ${CameraFrames.every} ${CameraFrames.longestSide} ${CameraFrames.quality}`]);

    frame("track-1", "AAAA", 1);
    frame("track-2", "BBBB", 2);
    expect(kept).toEqual([["AAAA", 1]]);

    stop();
    frame("track-1", "CCCC", 3);
    expect(told.at(-1)).toBe("stop track-1");
    expect(kept).toEqual([["AAAA", 1]]);
  });
});
