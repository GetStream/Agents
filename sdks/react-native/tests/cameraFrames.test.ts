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
  start: (trackId: string, every: number, longestSide: number, quality: number, keep: number) =>
    told.push(`start ${trackId} ${every} ${longestSide} ${quality} ${keep}`),
  stop: (trackId: string) => told.push(`stop ${trackId}`),
  jpeg: async (trackId: string, frameId: number) => {
    told.push(`jpeg ${trackId} ${frameId}`);
    return `jpeg-${frameId}`;
  },
  addListener: () => undefined,
  removeListeners: () => undefined,
});
jest.mock("../src/native-specs/NativeStreamAgentsCameraFrames", () => ({
  __esModule: true,
  get default() {
    return mockNativeModule;
  },
}));

const frame = (trackId: string, frameId: number, capturedAt: number) =>
  DeviceEventEmitter.emit(CAMERA_FRAME_EVENT, { trackId, frameId, capturedAt });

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

  it("samples a track natively at the JS SDK's pace and size, and keeps only that track's frames", async () => {
    mockNativeModule = camera();
    registerCameraFrames();
    const kept: [number, () => Promise<string>][] = [];
    const stop = mockSampler!({ id: "track-1" }, (capturedAt, jpeg) => kept.push([capturedAt, jpeg]));
    expect(told).toEqual([
      `start track-1 ${CameraFrames.every} ${CameraFrames.longestSide} ${CameraFrames.quality} ${CameraFrames.keep + 1}`,
    ]);

    frame("track-1", 7, 1);
    frame("track-2", 8, 2);
    expect(kept.map(([capturedAt]) => capturedAt)).toEqual([1]);
    expect(told).toHaveLength(1);

    await expect(kept[0]![1]()).resolves.toBe("jpeg-7");
    expect(told.at(-1)).toBe("jpeg track-1 7");

    stop();
    frame("track-1", 9, 3);
    expect(told.at(-1)).toBe("stop track-1");
    expect(kept).toHaveLength(1);
  });
});
