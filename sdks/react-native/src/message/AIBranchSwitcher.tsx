import { Pressable, StyleSheet, Text, View } from "react-native";

import { useAIIcons } from "../icons";
import { primitives } from "../internal/tokens";
import type { BranchSwitch } from "../session/AgentSessionComponentFactory";
import { useAgentStrings } from "../strings";
import { useAgentTheme } from "../theme";

export type AIBranchSwitcherProps = BranchSwitch;

/**
 * ‹ i/n ›: which version of a message shows, with arrows to the previous and the next one. Each
 * arrow is disabled at its end. Renders nothing while there is one version.
 */
export const AIBranchSwitcher = ({ count, index, onNext, onPrevious }: AIBranchSwitcherProps) => {
  const strings = useAgentStrings();
  const { colors, message } = useAgentTheme();
  const { Chevron } = useAIIcons();
  if (!(count > 1)) return null;
  const styles = message?.branchSwitcher;
  const color = message?.messageAction ?? colors.grey_dark;
  const hasPrevious = !!onPrevious && index > 1;
  const hasNext = !!onNext && index < count;
  return (
    <View
      accessibilityLabel={strings.versionOf(index, count)}
      style={[defaultStyles.container, styles?.container]}
      testID="ai-branch-switcher"
    >
      <Pressable
        accessibilityLabel={strings.previousVersion}
        accessibilityRole="button"
        accessibilityState={{ disabled: !hasPrevious }}
        disabled={!hasPrevious}
        hitSlop={4}
        onPress={onPrevious}
        style={({ pressed }) => [
          defaultStyles.button,
          { opacity: !hasPrevious ? 0.3 : pressed ? 0.5 : 1 },
          styles?.button,
        ]}
        testID="ai-branch-switcher-previous"
      >
        <View style={defaultStyles.backwards}>
          <Chevron color={color} size={16} />
        </View>
      </Pressable>
      <Text
        accessibilityElementsHidden
        importantForAccessibility="no-hide-descendants"
        style={[defaultStyles.position, { color }, styles?.position]}
      >
        {index}/{count}
      </Text>
      <Pressable
        accessibilityLabel={strings.nextVersion}
        accessibilityRole="button"
        accessibilityState={{ disabled: !hasNext }}
        disabled={!hasNext}
        hitSlop={4}
        onPress={onNext}
        style={({ pressed }) => [
          defaultStyles.button,
          { opacity: !hasNext ? 0.3 : pressed ? 0.5 : 1 },
          styles?.button,
        ]}
        testID="ai-branch-switcher-next"
      >
        <Chevron color={color} size={16} />
      </Pressable>
    </View>
  );
};

const defaultStyles = StyleSheet.create({
  // The chevron points to the next version; turned around, to the previous.
  backwards: { transform: [{ rotate: "180deg" }] },
  // As tall as the reply's actions beside it.
  button: {
    alignItems: "center",
    height: 40,
    justifyContent: "center",
    width: 28,
  },
  container: { alignItems: "center", flexDirection: "row" },
  position: {
    fontSize: primitives.typographyFontSizeXs,
    fontVariant: ["tabular-nums"],
  },
});
