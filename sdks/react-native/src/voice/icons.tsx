import React, { type ReactNode } from "react";
import Svg, { Path, Rect } from "react-native-svg";

// The call's icons, drawn in strokes on a 24 × 24 grid, as on the web. Decorative: their
// buttons' labels say what they do.

type CallIconProps = { color: string; size?: number };

const strokeIcon = (content: (color: string) => ReactNode) => {
  const Icon = ({ color, size = 24 }: CallIconProps) => (
    <Svg
      accessibilityElementsHidden
      fill="none"
      height={size}
      importantForAccessibility="no-hide-descendants"
      stroke={color}
      strokeLinecap="round"
      strokeLinejoin="round"
      strokeWidth={1.8}
      viewBox="0 0 24 24"
      width={size}
    >
      {content(color)}
    </Svg>
  );
  return Icon;
};

export const MicrophoneIcon = strokeIcon(() => (
  <>
    <Rect height={12} rx={3} width={6} x={9} y={3} />
    <Path d="M5 11a7 7 0 0 0 14 0M12 18v3" />
  </>
));

export const MicrophoneOffIcon = strokeIcon(() => (
  <Path d="M15 9.3V6a3 3 0 0 0-5.7-1.3M9 9v3a3 3 0 0 0 4.9 2.3M5 11a7 7 0 0 0 11.4 5.4M19 11a7 7 0 0 1-.6 2.9M12 18v3M3 3l18 18" />
));

export const HangUpIcon = strokeIcon((color) => (
  <Path
    d="M3.5 14.5c-.6-.6-.6-1.6 0-2.2C5.9 9.9 8.9 8.7 12 8.7s6.1 1.2 8.5 3.6c.6.6.6 1.6 0 2.2l-1.6 1.6a1.2 1.2 0 0 1-1.6.1l-2-1.6a1.2 1.2 0 0 1-.4-1v-1.8a10 10 0 0 0-5.8 0v1.8c0 .4-.2.8-.5 1l-2 1.6a1.2 1.2 0 0 1-1.6-.1z"
    fill={color}
    stroke="none"
  />
));
