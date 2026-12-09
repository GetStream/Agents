import type * as SkiaModule from "@shopify/react-native-skia";
import type * as VictoryModule from "victory-native";

export type ChartLibraries = { skia: typeof SkiaModule; victory: typeof VictoryModule };

let libraries: ChartLibraries | undefined;

// Optional peers: an app without them shows a chart block as its code. Each is required directly in
// the try, so Metro leaves out one that is not installed rather than failing the bundle.
try {
  libraries = {
    skia: require("@shopify/react-native-skia"),
    victory: require("victory-native"),
  };
} catch (_) {
  // `victory-native` or `@shopify/react-native-skia` is not installed.
}

/** `victory-native` and Skia, which draw charts, when the app has both. */
export const chartLibraries = libraries;
