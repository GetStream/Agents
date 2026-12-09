import type { AIToolCall } from "@stream-io/stream-agents/chat";
import { Pressable, StyleSheet, Text, View } from "react-native";

import { primitives } from "../internal/tokens";
import { useAgentStrings } from "../strings";
import { useAgentTheme } from "../theme";
import { AIToolCallView } from "./AIToolCallView";

export type ToolCallsPanelProps = {
  readonly toolCalls: readonly AIToolCall[];
  /** Whether the rows show. A sign-in to retry shows either way. True by default. */
  readonly showToolCalls?: boolean | undefined;
  /** Retries a connector sign-in that expired or failed, offered on its row. */
  readonly onRetryAuthorization?: ((call: AIToolCall) => void) | undefined;
};

/** Tool calls as rows, and a sign-in that expired or failed offers to try again. */
export const ToolCallsPanel = ({ onRetryAuthorization, showToolCalls = true, toolCalls }: ToolCallsPanelProps) => {
  const strings = useAgentStrings();
  const { colors } = useAgentTheme();
  const shown = showToolCalls ? toolCalls : toolCalls.filter((call) => call.authorization?.canRetry);
  if (!shown.length) {
    return null;
  }
  return (
    <View style={styles.panel}>
      {shown.map((call) => (
        <View key={call.id} style={styles.row}>
          <AIToolCallView part={call} />
          {call.authorization?.canRetry && onRetryAuthorization ? (
            <Pressable
              accessibilityRole="button"
              onPress={() => onRetryAuthorization(call)}
              style={({ pressed }) => [
                styles.retry,
                { borderColor: colors.grey_gainsboro, opacity: pressed ? 0.7 : 1 },
              ]}
            >
              <Text style={[styles.retryText, { color: colors.black }]}>{strings.tryAgain}</Text>
            </Pressable>
          ) : null}
        </View>
      ))}
    </View>
  );
};

const styles = StyleSheet.create({
  panel: { gap: 8 },
  retry: {
    alignItems: "center",
    alignSelf: "flex-start",
    borderRadius: 9999,
    borderWidth: 1,
    justifyContent: "center",
    marginStart: 24,
    minHeight: 32,
    paddingHorizontal: 14,
  },
  retryText: { fontSize: primitives.typographyFontSizeSm, fontWeight: "600" },
  row: { gap: 8 },
});
