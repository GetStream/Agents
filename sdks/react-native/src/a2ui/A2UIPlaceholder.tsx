import React from "react";
import { StyleSheet, View } from "react-native";

import { Shimmer } from "../internal/Shimmer";
import { primitives } from "../internal/tokens";
import { useAgentTheme } from "../theme";

/** What shows while a reply's first surface is being written. */
export const A2UIPlaceholder = () => {
  const { colors } = useAgentTheme();
  return (
    <View accessibilityState={{ busy: true }} testID="a2ui-placeholder">
      <Shimmer>
        <View style={[styles.placeholder, { backgroundColor: colors.white_smoke }]} />
      </Shimmer>
    </View>
  );
};

const styles = StyleSheet.create({
  placeholder: { borderRadius: primitives.radiusXl, height: 120 },
});
