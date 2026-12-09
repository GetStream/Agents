import StreamAgentsPerfText from "../native-specs/StreamAgentsPerfTextNativeComponent";
import type { PerfTextProps } from "./PerfText";

export type { ColorRange, PerfTextProps } from "./PerfText";

// Many colored runs of code in one Android text view, which lays them out far faster than a nested
// `Text` for each.
export const PerfText = ({ style, fontSize, lineHeight, ranges, text }: PerfTextProps) => (
  <StreamAgentsPerfText
    style={style}
    text={text}
    colorRanges={ranges}
    fontFamily="monospace"
    {...(fontSize === undefined ? {} : { fontSize })}
    {...(lineHeight === undefined ? {} : { lineHeight })}
  />
);
