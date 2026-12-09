import type { AIToolApproval } from "@stream-io/stream-agents/chat";
import { ActivityIndicator, Pressable, StyleSheet, Text, View } from "react-native";

import { primitives } from "../internal/tokens";
import { useAgentStrings } from "../strings";
import { useAgentTheme } from "../theme";

/** The agent's reason, as a sentence, then what allowing the call shares. */
export const approvalLines = (approval: AIToolApproval): string[] => {
  const lines: string[] = [];
  const reason = approval.reason?.trim();
  if (reason) {
    const sentence = reason.charAt(0).toUpperCase() + reason.slice(1);
    lines.push(/[.!?…]$/.test(sentence) ? sentence : `${sentence}.`);
  }
  if (approval.message) {
    lines.push(approval.message);
  }
  return lines;
};

export type ToolApprovalCardProps = {
  readonly approval: AIToolApproval;
  /** Called with the person's answer. */
  readonly onDecide: (allowed: boolean) => void;
};

/**
 * Asks the person a tool call's question, such as "Share your location?", with the agent's reason
 * and what allowing it shares, and an Allow and a Don't Allow button. The buttons wait while the
 * answer is on its way (`isSending`), and one that could not be sent (`failed`) can be given again.
 */
export const ToolApprovalCard = ({ approval, onDecide }: ToolApprovalCardProps) => {
  const strings = useAgentStrings();
  const { colors, messageParts } = useAgentTheme();
  const card = messageParts?.approvalCard;
  const decide = (allowed: boolean) => {
    if (!approval.isSending) {
      onDecide(allowed);
    }
  };
  return (
    <View
      accessibilityState={{ busy: approval.isSending }}
      style={[styles.container, { backgroundColor: colors.white, borderColor: colors.grey_gainsboro }, card?.container]}
      testID="ai-tool-approval-card"
    >
      <View style={styles.text}>
        <Text style={[styles.title, { color: colors.black }, card?.title]}>{approval.title}</Text>
        {approvalLines(approval).map((line) => (
          <Text key={line} style={[styles.message, { color: colors.grey }, card?.message]}>
            {line}
          </Text>
        ))}
      </View>
      <View style={styles.actions}>
        <Pressable
          accessibilityRole="button"
          accessibilityState={{ disabled: approval.isSending }}
          disabled={approval.isSending}
          onPress={() => decide(true)}
          style={({ pressed }) => [
            styles.button,
            { backgroundColor: colors.accent_blue, opacity: pressed ? 0.7 : 1 },
            card?.allowButton,
          ]}
        >
          <Text style={[styles.buttonText, { color: colors.white }, card?.allowButtonText]}>
            {approval.allowTitle ?? strings.allow}
          </Text>
        </Pressable>
        <Pressable
          accessibilityRole="button"
          accessibilityState={{ disabled: approval.isSending }}
          disabled={approval.isSending}
          onPress={() => decide(false)}
          style={({ pressed }) => [
            styles.button,
            styles.declineButton,
            { borderColor: colors.grey_gainsboro, opacity: pressed ? 0.7 : 1 },
            card?.declineButton,
          ]}
        >
          <Text style={[styles.buttonText, { color: colors.black }, card?.declineButtonText]}>
            {approval.declineTitle ?? strings.dontAllow}
          </Text>
        </Pressable>
        {approval.isSending ? <ActivityIndicator color={colors.grey} size="small" /> : null}
      </View>
      {approval.failed ? (
        <Text accessibilityRole="alert" style={[styles.failure, { color: colors.accent_red }, card?.failure]}>
          {strings.answerNotSent}
        </Text>
      ) : null}
    </View>
  );
};

const styles = StyleSheet.create({
  actions: { alignItems: "center", flexDirection: "row", flexWrap: "wrap", gap: 8 },
  button: {
    alignItems: "center",
    borderRadius: 9999,
    justifyContent: "center",
    minHeight: 36,
    paddingHorizontal: 14,
    paddingVertical: 6,
  },
  buttonText: { fontSize: primitives.typographyFontSizeSm, fontWeight: "600" },
  container: { borderRadius: 16, borderWidth: 1, gap: 12, padding: 12 },
  declineButton: { borderWidth: 1 },
  failure: { fontSize: primitives.typographyFontSizeXs },
  message: {
    fontSize: primitives.typographyFontSizeXs,
    lineHeight: primitives.typographyLineHeightNormal,
  },
  text: { gap: 4 },
  title: {
    fontSize: primitives.typographyFontSizeSm,
    fontWeight: "600",
    lineHeight: primitives.typographyLineHeightNormal,
  },
});
