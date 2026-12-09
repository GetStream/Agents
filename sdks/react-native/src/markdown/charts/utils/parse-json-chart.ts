import type { ChartSpec } from "../types";
import { parseVegalite } from "../vega-lite/parser";
import { parseVegaLiteSpec } from "../vega-lite/schema";

export const parseJsonChart = (code: string): ChartSpec => {
  try {
    const spec = parseVegaLiteSpec(JSON.parse(code));
    if (spec) {
      return parseVegalite(spec);
    }
  } catch (_error) {
    // Invalid JSON: fall through to the error below.
  }

  throw new Error("Unknown type of JSON formatted chart.");
};
