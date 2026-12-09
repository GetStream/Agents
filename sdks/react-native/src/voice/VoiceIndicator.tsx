import React from "react";
import { StyleSheet, Text, View, type ViewStyle } from "react-native";

import type { SharedValue } from "react-native-reanimated";

import { primitives } from "../internal/tokens";
import { useAgentTheme } from "../theme";
import type { VoiceAgentState } from "./types";
import { VoiceGlow } from "./VoiceGlow";
import { VoiceWave } from "./VoiceWave";

/** How a voice agent is drawn: as a glowing globe, or as a wave along a line. */
export type VoiceVisual = "glow" | "wave";

/** The colors the indicator takes while the person talks, as on iOS and the web. */
export const DEFAULT_LISTENING_COLORS: readonly string[] = Object.freeze(["#ff5c3d", "#ff8a47", "#f5425c"]);

export type VoiceIndicatorProps = {
  /** What the agent is doing, which sets how the visual moves. */
  readonly state: VoiceAgentState;
  /** What it is doing, in words, under the visual: such as "Listening". Empty shows nothing. */
  readonly label: string;
  /** The level of whoever is talking, from 0 to 1, read once a frame on the UI thread. */
  readonly audioLevel?: SharedValue<number | null> | undefined;
  readonly visual?: VoiceVisual | undefined;
  /** The visual's colors. The theme's `voiceVisualization.colors` by default. */
  readonly colors?: readonly string[] | undefined;
  /** The visual's colors while the person talks. `DEFAULT_LISTENING_COLORS` by default. */
  readonly listeningColors?: readonly string[] | undefined;
  /** Whether the label shows. True by default. */
  readonly showStatusLabel?: boolean | undefined;
  readonly style?: ViewStyle | undefined;
};

/** The agent on a call: its glow or wave, moving with whoever talks, and what it is doing in words. */
export const VoiceIndicator = ({
  audioLevel,
  colors,
  label,
  listeningColors = DEFAULT_LISTENING_COLORS,
  showStatusLabel = true,
  state,
  style,
  visual = "glow",
}: VoiceIndicatorProps) => {
  const theme = useAgentTheme();
  const shown = state === "listening" ? listeningColors : colors;
  const props = {
    audioLevel,
    state,
    style: visual === "wave" ? styles.wave : styles.glow,
    ...(shown ? { colors: [...shown] } : {}),
  };
  return (
    <View style={[styles.container, style]}>
      {visual === "wave" ? <VoiceWave {...props} /> : <VoiceGlow {...props} />}
      {showStatusLabel ? (
        // The line keeps its height, so the visual does not move as it changes.
        <Text accessibilityLiveRegion="polite" style={[styles.label, { color: theme.colors.grey }]}>
          {label || " "}
        </Text>
      ) : null}
    </View>
  );
};

const styles = StyleSheet.create({
  container: { alignItems: "center", alignSelf: "stretch", gap: 8 },
  glow: { aspectRatio: 1, maxWidth: 320, width: "80%" },
  label: { fontSize: primitives.typographyFontSizeMd, fontWeight: "600" },
  wave: { alignSelf: "stretch", height: 160 },
});
