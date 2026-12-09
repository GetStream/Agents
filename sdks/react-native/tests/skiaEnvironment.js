// React Native's test environment with CanvasKit, Skia's WebAssembly build, loaded as Skia's own
// Jest environment (`@shopify/react-native-skia/jestEnv.js`) does: Skia's mock draws with it, so
// the tests compile the glow's real shader and build the wave's real path.
const ReactNativeEnv = require("@react-native/jest-preset/jest/react-native-env.js");
const CanvasKitInit = require("canvaskit-wasm/bin/full/canvaskit");

module.exports = class SkiaEnvironment extends ReactNativeEnv {
  async setup() {
    await super.setup();
    this.global.CanvasKit = await CanvasKitInit({});
  }
};
