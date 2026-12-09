import type { AIToolAuthorization } from "@stream-io/stream-agents/chat";
import { ActivityIndicator, Pressable, StyleSheet, Text, View } from "react-native";

import { primitives } from "../internal/tokens";
import { type AgentStrings, useAgentStrings } from "../strings";
import { useAgentTheme } from "../theme";

export type ToolAuthorizationCardProps = {
  readonly authorization: AIToolAuthorization;
  readonly onConnect: () => void;
  readonly onDecline: () => void;
};

const outcomeOf = (authorization: AIToolAuthorization, strings: AgentStrings) => {
  switch (authorization.status) {
    case undefined:
      return undefined;
    case "connected":
      return strings.connectedTo(authorization.providerName ?? authorization.title);
    case "declined":
      return strings.notConnected;
    case "expired":
      return strings.signInExpired;
    default:
      return strings.signInDidntComplete;
  }
};

/**
 * Asks the person to sign in at the provider a connector's call needs, such as "Connect Linear",
 * with a Connect and a Not now button. Once the sign-in is over it says how it ended (connected,
 * declined, expired or failed).
 */
export const ToolAuthorizationCard = ({ authorization, onConnect, onDecline }: ToolAuthorizationCardProps) => {
  const strings = useAgentStrings();
  const { colors, messageParts } = useAgentTheme();
  const card = messageParts?.authorizationCard;
  const open = authorization.status === undefined;
  const outcome = outcomeOf(authorization, strings);
  const busy = authorization.isSending;
  const canConnect = !busy && !!authorization.url;
  return (
    <View
      accessibilityState={{ busy }}
      style={[styles.container, { backgroundColor: colors.white, borderColor: colors.grey_gainsboro }, card?.container]}
      testID="ai-tool-authorization-card"
    >
      <View style={styles.text}>
        <Text style={[styles.title, { color: colors.black }, card?.title]}>{authorization.title}</Text>
        {authorization.message ? (
          <Text style={[styles.message, { color: colors.grey }, card?.message]}>{authorization.message}</Text>
        ) : null}
      </View>
      {outcome ? <Text style={[styles.message, { color: colors.grey }, card?.outcome]}>{outcome}</Text> : null}
      {open ? (
        <View style={styles.actions}>
          <Pressable
            accessibilityRole="button"
            accessibilityState={{ disabled: !canConnect }}
            disabled={!canConnect}
            onPress={onConnect}
            style={({ pressed }) => [
              styles.button,
              { backgroundColor: colors.accent_blue, opacity: pressed ? 0.7 : 1 },
              card?.connectButton,
            ]}
          >
            <Text style={[styles.buttonText, { color: colors.white }, card?.connectButtonText]}>
              {busy ? strings.connectingAccount : (authorization.connectTitle ?? strings.connect)}
            </Text>
          </Pressable>
          <Pressable
            accessibilityRole="button"
            accessibilityState={{ disabled: busy }}
            disabled={busy}
            onPress={onDecline}
            style={({ pressed }) => [
              styles.button,
              styles.declineButton,
              { borderColor: colors.grey_gainsboro, opacity: pressed ? 0.7 : 1 },
              card?.declineButton,
            ]}
          >
            <Text style={[styles.buttonText, { color: colors.black }, card?.declineButtonText]}>
              {authorization.declineTitle ?? strings.notNow}
            </Text>
          </Pressable>
          {busy ? <ActivityIndicator color={colors.grey} size="small" /> : null}
        </View>
      ) : null}
      {authorization.failed ? (
        <Text accessibilityRole="alert" style={[styles.failure, { color: colors.accent_red }, card?.failure]}>
          {strings.signInCouldntOpen}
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
