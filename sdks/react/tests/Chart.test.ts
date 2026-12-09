import { Chart as ChartJS } from "chart.js";
import { beforeAll, describe, expect, it } from "vitest";

import { CHART_TYPES } from "../src/markdown/chartConfig.js";

// A chart type a reply may use, but whose controller or default scales Chart.js lacks, would
// fail to draw. The registry tells without a canvas.
describe("Chart.js registration", () => {
  beforeAll(async () => {
    await import("../src/markdown/Chart.js");
  });

  it.each(CHART_TYPES)("registers the controller and default scales for %s", (type) => {
    expect(() => ChartJS.registry.getController(type)).not.toThrow();
    const scales = Object.values(ChartJS.overrides[type]?.scales ?? {}) as ({ type?: string } | undefined)[];
    for (const scale of scales) {
      if (scale?.type) {
        expect(() => ChartJS.registry.getScale(scale.type!)).not.toThrow();
      }
    }
  });
});
