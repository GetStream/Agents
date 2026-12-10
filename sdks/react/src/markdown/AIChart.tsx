import { lazy, Suspense, useMemo } from "react";

import { useAgentStrings } from "../strings.js";
import type { AIMarkdownCodeBlockProps, AIMarkdownCodeBlocks } from "./AIMarkdown.js";
import { parseChartConfig } from "./chartConfig.js";
import { Fallback } from "./Fallback.js";

const ChartCanvas = lazy(() => import("./Chart.js"));

/** A Chart.js config drawn as a chart, else the block as code. Requires the optional `chart.js` peer. */
export const AIChart = ({ data, fallback }: AIMarkdownCodeBlockProps) => {
  const strings = useAgentStrings();
  const config = useMemo(() => parseChartConfig(data), [data]);
  if (!config) {
    return <>{fallback}</>;
  }
  return (
    <Fallback fallback={fallback} resetKey={data}>
      <Suspense fallback={<div className="str-agents__chart--loading">{strings.chartLoading}</div>}>
        <ChartCanvas config={config} />
      </Suspense>
    </Fallback>
  );
};

/**
 * Default code block map that renders `chartjs` and valid `json` Chart.js configs with `AIChart`.
 * Pass to `AIMarkdownCodeProvider` or `AIMarkdown`'s `codeBlocks` prop.
 */
export const chartCodeBlocks: AIMarkdownCodeBlocks = { chartjs: AIChart, json: AIChart };
