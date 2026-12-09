import React, { type ReactNode, useMemo } from "react";

import { chartLibraries } from "./chartLibraries";
import { VictoryChart } from "./components/VictoryChart";
import { parseMermaid } from "./mermaid/parser";
import type { ChartSpec } from "./types";
import { parseJsonChart } from "./utils/parse-json-chart";

export type AIChartProps = {
  /** The code block's text: a Vega-Lite spec as JSON, or a Mermaid pie chart. */
  data: string;
  /** The code block's language: `mermaid` for a Mermaid chart, else the text is read as JSON. */
  language?: string | undefined;
  /**
   * What shows when the text is not a chart this draws, or the app has no `victory-native` and
   * `@shopify/react-native-skia`: the block as code, in a reply.
   */
  fallback?: ReactNode;
  height?: number;
  width?: number;
};

/** The chart a code block's text describes, or undefined when it describes none this draws. */
export const chartSpecOf = (data: string, language: string | undefined): ChartSpec | undefined => {
  try {
    return language === "mermaid" ? parseMermaid(data) : parseJsonChart(data);
  } catch (_e) {
    // Not a renderable chart.
    return undefined;
  }
};

/**
 * A chart from a code block, drawn with `victory-native` on Skia: a Vega-Lite bar, line, area,
 * point or arc chart, or a Mermaid pie. `fallback` when the text is no such chart, or the app has
 * neither library.
 */
export const AIChart = ({ data, fallback = null, height = 260, language, width }: AIChartProps) => {
  const spec = useMemo(
    () => (chartLibraries ? chartSpecOf(data, language) : undefined),
    [data, language],
  );
  if (!chartLibraries || !spec) {
    return <>{fallback}</>;
  }
  return (
    <VictoryChart
      height={height}
      libraries={chartLibraries}
      spec={spec}
      {...(width === undefined ? {} : { width })}
    />
  );
};
