import React from "react";
import { Pressable, StyleSheet, Text, View, type ViewStyle } from "react-native";

import { primitives } from "../internal/tokens";
import { useAgentStrings } from "../strings";
import { useAgentTheme } from "../theme";
import { HangUpIcon, MicrophoneIcon, MicrophoneOffIcon } from "./icons";

export type VoiceControlsProps = {
  /** Whether this device is on the call, or joining it. */
  readonly isActive: boolean;
  /** Whether joining failed, so starting again is retrying. */
  readonly failed: boolean;
  readonly isMuted: boolean;
  /** Whether the microphone can be muted yet: once on the call. */
  readonly canMute: boolean;
  /** Whether the call can be started: not once its session has ended. True by default. */
  readonly canStart?: boolean | undefined;
  /** Joins the call. */
  readonly onStart: () => void;
  readonly onToggleMute: () => void;
  /** Leaves the call. */
  readonly onHangUp: () => void;
  readonly style?: ViewStyle | undefined;
};

/**
 * The call's buttons: a button that starts it, or retries it once joining failed, and, on the
 * call, mute and hang up. The counterpart of iOS's `VoiceControls`.
 */
export const VoiceControls = ({
  canMute,
  canStart = true,
  failed,
  isActive,
  isMuted,
  onHangUp,
  onStart,
  onToggleMute,
  style,
}: VoiceControlsProps) => {
  const strings = useAgentStrings();
  const { colors } = useAgentTheme();

  if (!isActive) {
    return (
      <View style={[styles.row, style]}>
        <Pressable
          accessibilityLabel={failed ? strings.retryVoiceCall : strings.startVoiceCall}
          accessibilityRole="button"
          accessibilityState={{ disabled: !canStart }}
          disabled={!canStart}
          onPress={onStart}
          style={({ pressed }) => [
            styles.start,
            { backgroundColor: colors.accent_blue, opacity: !canStart ? 0.5 : pressed ? 0.7 : 1 },
          ]}
        >
          <MicrophoneIcon color={colors.white} size={20} />
          <Text style={[styles.startText, { color: colors.white }]}>{failed ? strings.retry : strings.talk}</Text>
        </Pressable>
      </View>
    );
  }

  return (
    <View style={[styles.row, style]}>
      <Pressable
        accessibilityLabel={isMuted ? strings.unmuteMicrophone : strings.muteMicrophone}
        accessibilityRole="button"
        accessibilityState={{ disabled: !canMute, selected: isMuted }}
        disabled={!canMute}
        onPress={onToggleMute}
        style={({ pressed }) => [
          styles.button,
          {
            backgroundColor: isMuted ? colors.black : colors.white_smoke,
            opacity: !canMute ? 0.5 : pressed ? 0.7 : 1,
          },
        ]}
      >
        {isMuted ? <MicrophoneOffIcon color={colors.white} /> : <MicrophoneIcon color={colors.black} />}
      </Pressable>
      <Pressable
        accessibilityLabel={strings.hangUp}
        accessibilityRole="button"
        onPress={onHangUp}
        style={({ pressed }) => [styles.button, { backgroundColor: colors.accent_red, opacity: pressed ? 0.7 : 1 }]}
      >
        <HangUpIcon color={colors.white} />
      </Pressable>
    </View>
  );
};

const styles = StyleSheet.create({
  button: { alignItems: "center", borderRadius: 28, height: 56, justifyContent: "center", width: 56 },
  row: { flexDirection: "row", gap: primitives.spacingMd, justifyContent: "center", paddingVertical: primitives.spacingMd },
  start: {
    alignItems: "center",
    borderRadius: 9999,
    flexDirection: "row",
    gap: primitives.spacingXs,
    height: 48,
    paddingHorizontal: primitives.spacingXl,
  },
  startText: { fontSize: primitives.typographyFontSizeMd, fontWeight: "600" },
});
