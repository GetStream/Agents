import type { AgentSessionState, AgentSessionStateValue, AIMessage, AIToolCall } from "@stream-io/stream-agents/chat";
import { useStateStore } from "@stream-io/stream-agents/react";
import { ActivityIndicator, Pressable, StyleSheet, Text, View } from "react-native";

import { useAIIcons } from "../icons";
import { primitives } from "../internal/tokens";
import { AITypingIndicatorView } from "../message/AITypingIndicatorView";
import { useAgentStrings } from "../strings";
import { useAgentTheme } from "../theme";
import { ToolCallsPanel } from "../tools/ToolCallsPanel";

/** What `AgentSessionView` shows before any message is sent. */
export const DefaultSessionEmptyState = () => {
  const strings = useAgentStrings();
  const { colors } = useAgentTheme();
  return (
    <View style={styles.empty} testID="ai-session-empty">
      <Text style={[styles.title, { color: colors.black }]}>{strings.emptyStateTitle}</Text>
      <Text style={[styles.message, { color: colors.grey }]}>{strings.emptyStateMessage}</Text>
    </View>
  );
};

/** What `AgentSessionView` shows while the session opens. */
export const DefaultSessionConnectingState = () => {
  const strings = useAgentStrings();
  const { colors } = useAgentTheme();
  return (
    <View accessibilityLiveRegion="polite" accessibilityRole="progressbar" style={styles.centered}>
      <ActivityIndicator color={colors.grey} />
      <Text style={[styles.message, { color: colors.grey }]}>{strings.connecting}</Text>
    </View>
  );
};

/** Why a session could not be opened: `SessionConnectionState` when it is `failed`. */
export type SessionFailure = Extract<AgentSessionStateValue["connection"], { kind: "failed" }>;

export type SessionErrorStateProps = {
  readonly failed: SessionFailure;
  readonly onRetry: () => void;
};

const Button = ({ label, onPress, primary }: { label: string; onPress: () => void; primary?: boolean }) => {
  const { colors } = useAgentTheme();
  return (
    <Pressable
      accessibilityRole="button"
      onPress={onPress}
      style={({ pressed }) => [
        styles.button,
        primary
          ? { backgroundColor: colors.accent_blue }
          : { borderColor: colors.grey_gainsboro, borderWidth: 1 },
        { opacity: pressed ? 0.7 : 1 },
      ]}
    >
      <Text style={[styles.buttonText, { color: primary ? colors.white : colors.black }]}>{label}</Text>
    </Pressable>
  );
};

/** Says why the session could not be opened, offline or not, with a button that tries again. */
export const SessionErrorState = ({ failed, onRetry }: SessionErrorStateProps) => {
  const strings = useAgentStrings();
  const { colors } = useAgentTheme();
  const { Failed } = useAIIcons();
  return (
    <View accessibilityRole="alert" style={styles.centered}>
      <Failed color={colors.accent_red} size={24} />
      <Text style={[styles.title, { color: colors.black }]}>
        {failed.isOffline ? strings.offlineTitle : strings.connectionFailedTitle}
      </Text>
      <Text style={[styles.message, { color: colors.grey }]}>{failed.isOffline ? strings.offlineMessage : failed.message}</Text>
      <Button label={strings.retry} onPress={onRetry} primary />
    </View>
  );
};

export type OfflineBannerProps = {
  readonly onRetry: () => void;
};

/** A line over the conversation while the device is offline, with a button that tries again. */
export const OfflineBanner = ({ onRetry }: OfflineBannerProps) => {
  const strings = useAgentStrings();
  const { colors } = useAgentTheme();
  return (
    <View accessibilityLiveRegion="polite" style={[styles.banner, { backgroundColor: colors.white_smoke }]}>
      <Text style={[styles.bannerText, { color: colors.black }]}>{strings.offlineBanner}</Text>
      <Pressable accessibilityRole="button" hitSlop={8} onPress={onRetry}>
        <Text style={[styles.buttonText, { color: colors.accent_blue }]}>{strings.retry}</Text>
      </Pressable>
    </View>
  );
};

/**
 * The live tool calls not yet on the latest reply. With `showToolCalls` false, only the sign-ins
 * that can be retried, which the person has to act on.
 */
export const unrenderedActiveToolCalls = (
  activeToolCalls: readonly AIToolCall[],
  messages: readonly AIMessage[],
  showToolCalls: boolean,
): AIToolCall[] => {
  const latest = messages[messages.length - 1];
  const rendered = new Set<string>();
  if (latest?.role === "assistant") {
    for (const part of latest.parts) {
      if (part.type === "tool") {
        rendered.add(part.call.id);
      }
    }
  }
  const pending = activeToolCalls.filter((call) => !rendered.has(call.id));
  return showToolCalls ? pending : pending.filter((call) => call.authorization?.canRetry);
};

export type DefaultSessionFooterProps = {
  readonly state: AgentSessionState;
  /** Whether passive tool call rows show. True by default. */
  readonly showToolCalls?: boolean | undefined;
};

const footerShown = ({ activeToolCalls, messages, status }: AgentSessionStateValue) => ({
  activeToolCalls,
  messages,
  status,
});

/**
 * What shows under the latest turn: what the agent is working on, its tool calls not yet on its
 * reply, and an error with a way to retry or dismiss it.
 */
export const DefaultSessionFooter = ({ showToolCalls = true, state }: DefaultSessionFooterProps) => {
  const strings = useAgentStrings();
  const { colors } = useAgentTheme();
  const { activeToolCalls, messages, status } = useStateStore(state.state, footerShown);
  const toolCalls = unrenderedActiveToolCalls(activeToolCalls, messages, showToolCalls);
  const label = status.kind === "thinking" ? status.label : undefined;
  if (!label && !toolCalls.length && status.kind !== "error") {
    return null;
  }
  return (
    <View style={styles.footer} testID="ai-session-footer">
      {label ? <AITypingIndicatorView text={label} /> : null}
      <ToolCallsPanel onRetryAuthorization={(call) => state.retryToolAuthorization(call)} showToolCalls toolCalls={toolCalls} />
      {status.kind === "error" ? (
        <View accessibilityRole="alert" style={styles.error}>
          <Text style={[styles.message, styles.errorText, { color: colors.accent_red }]}>{status.message}</Text>
          <View style={styles.buttons}>
            {status.canRetry ? <Button label={strings.retry} onPress={() => state.retry()} primary /> : null}
            <Button label={strings.dismiss} onPress={() => state.clearError()} />
          </View>
        </View>
      ) : null}
    </View>
  );
};

const styles = StyleSheet.create({
  banner: {
    alignItems: "center",
    flexDirection: "row",
    gap: primitives.spacingSm,
    justifyContent: "space-between",
    paddingHorizontal: primitives.spacingMd,
    paddingVertical: primitives.spacingXs,
  },
  bannerText: { flexShrink: 1, fontSize: primitives.typographyFontSizeSm },
  button: {
    alignItems: "center",
    borderRadius: 9999,
    justifyContent: "center",
    minHeight: 36,
    paddingHorizontal: 14,
  },
  buttonText: { fontSize: primitives.typographyFontSizeSm, fontWeight: "600" },
  buttons: { flexDirection: "row", gap: primitives.spacingXs },
  centered: {
    alignItems: "center",
    flex: 1,
    gap: primitives.spacingXs,
    justifyContent: "center",
    padding: primitives.spacingXl,
  },
  empty: { alignItems: "center", gap: primitives.spacingXs, padding: primitives.spacingXl },
  error: { gap: primitives.spacingXs },
  errorText: { textAlign: "auto" },
  footer: { gap: primitives.spacingXs },
  message: {
    fontSize: primitives.typographyFontSizeSm,
    lineHeight: primitives.typographyLineHeightNormal,
    textAlign: "center",
  },
  title: { fontSize: primitives.typographyFontSizeLg, fontWeight: "600", textAlign: "center" },
});
