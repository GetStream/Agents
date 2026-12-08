import React from "react";

import type { RendererNode, RendererProps } from "react-syntax-highlighter";

import { flattenRowsToTextAndColorRanges } from "./utils/flatten-nodes";

import { PerfText } from "../../native/PerfText";

export const AndroidNativeRenderer = ({
  rows,
  stylesheet,
  defaultColor,
  fontFamily,
  fontSize,
  lineHeight = 17,
}: {
  rows: RendererNode[];
  stylesheet: RendererProps["stylesheet"];
  defaultColor: string;
  fontFamily?: string | undefined;
  fontSize: number;
  lineHeight: number;
}) => {
  const { text, ranges } = flattenRowsToTextAndColorRanges(rows, {
    stylesheet,
    defaultColor,
    fontFamily,
    fontSize,
  });

  return <PerfText text={text} ranges={ranges} lineHeight={lineHeight} fontSize={fontSize} />;
};
