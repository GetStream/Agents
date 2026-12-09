import type { StyleProp, ViewStyle } from "react-native";

/** A run of `text`, from `start` up to `end`, in an Android color int. */
export type ColorRange = { start: number; end: number; color: number };

export type PerfTextProps = {
  text: string;
  ranges: ColorRange[];
  style?: StyleProp<ViewStyle>;
  fontSize?: number;
  lineHeight?: number;
};

// The native view is Android's (`PerfText.android.tsx`): elsewhere there is nothing to draw with.
export const PerfText = (_props: PerfTextProps) => null;
