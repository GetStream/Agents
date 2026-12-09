import { useMemo } from "react";
import { StyleSheet, Text } from "react-native";

import { Shimmer } from "../internal/Shimmer";
import { primitives } from "../internal/tokens";
import { useAgentTheme } from "../theme";

export type AITypingIndicatorViewProps = {
  /** What the agent is doing, such as "Working on your calendar". */
  text: string;
};

/** What the agent is doing while its reply shows nothing new, shimmering while it lasts. */
export const AITypingIndicatorView = ({ text }: AITypingIndicatorViewProps) => {
  const styles = useStyles();

  return (
    <Shimmer style={styles.wrapper}>
      <Text accessibilityLiveRegion="polite" style={styles.text}>
        {text}
      </Text>
    </Shimmer>
  );
};

const useStyles = () => {
  const theme = useAgentTheme();

  return useMemo(
    () =>
      StyleSheet.create({
        text: {
          fontSize: primitives.typographyFontSizeMd,
          color: theme.colors.grey_dark,
          ...theme.aiTypingIndicatorView.text,
        },
        wrapper: {
          alignSelf: "flex-start",
          backgroundColor: "transparent",
        },
      }),
    [theme],
  );
};
