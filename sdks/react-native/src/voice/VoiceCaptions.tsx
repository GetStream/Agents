import type { VoiceCaption } from "@stream-io/stream-agents/video";
import React, { useEffect } from "react";
import { StyleSheet, View, type ViewStyle } from "react-native";

import Animated, { useAnimatedStyle, useSharedValue, withTiming } from "react-native-reanimated";

import { primitives } from "../internal/tokens";
import { useAgentTheme } from "../theme";

export type VoiceCaptionsProps = {
  /**
   * What is being said, a sentence at a time, and whether it shows: while it is said, and a
   * moment after. It fades otherwise.
   */
  readonly caption: VoiceCaption | undefined;
  readonly style?: ViewStyle | undefined;
};

/** Closed captions of the call: the sentence being said, the person's set apart from the agent's. */
export const VoiceCaptions = ({ caption, style }: VoiceCaptionsProps) => {
  const { colors } = useAgentTheme();
  const visible = caption?.isVisible === true && !!caption.text;
  const opacity = useSharedValue(visible ? 1 : 0);
  useEffect(() => {
    opacity.value = withTiming(visible ? 1 : 0, { duration: 200 });
  }, [opacity, visible]);
  const fade = useAnimatedStyle(() => ({ opacity: opacity.value }));

  return (
    <View style={[styles.container, style]}>
      {caption?.text ? (
        <Animated.Text
          numberOfLines={3}
          style={[
            styles.text,
            { backgroundColor: colors.white_smoke, color: colors.black },
            caption.isPerson && styles.person,
            fade,
          ]}
        >
          {caption.text}
        </Animated.Text>
      ) : null}
    </View>
  );
};

const styles = StyleSheet.create({
  container: {
    alignItems: "center",
    alignSelf: "stretch",
    justifyContent: "flex-end",
    minHeight: 72,
    paddingHorizontal: primitives.spacingMd,
  },
  person: { fontStyle: "italic" },
  text: {
    borderRadius: primitives.radiusMd,
    fontSize: primitives.typographyFontSizeMd,
    overflow: "hidden",
    paddingHorizontal: primitives.spacingSm,
    paddingVertical: primitives.spacingXs,
    textAlign: "center",
  },
});
