import { type PropsWithChildren, useEffect } from "react";
import type { StyleProp, ViewStyle } from "react-native";
import Animated, {
  cancelAnimation,
  Easing,
  useAnimatedStyle,
  useSharedValue,
  withRepeat,
  withTiming,
} from "react-native-reanimated";

import { useReduceMotion } from "./hooks/useReduceMotion";

type ShimmerProps = PropsWithChildren<{ active?: boolean; style?: StyleProp<ViewStyle> }>;

/**
 * Pulses its content while `active`, for something still in progress, such as a tool call that
 * waits for the person. The kit swept a native shimmer across it; this package ships no native view
 * for it, so the content fades out and back in instead, and holds still under Reduce Motion.
 */
export const Shimmer = ({ active = true, children, style }: ShimmerProps) => {
  const reduceMotion = useReduceMotion();
  const opacity = useSharedValue(1);
  const pulses = active && !reduceMotion;
  useEffect(() => {
    if (!pulses) {
      cancelAnimation(opacity);
      opacity.value = 1;
      return;
    }
    opacity.value = withRepeat(withTiming(0.45, { duration: 600, easing: Easing.inOut(Easing.ease) }), -1, true);
    return () => cancelAnimation(opacity);
  }, [opacity, pulses]);
  const pulse = useAnimatedStyle(() => ({ opacity: opacity.value }));
  return <Animated.View style={[style, pulse]}>{children}</Animated.View>;
};
