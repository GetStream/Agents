import type { AgentSessionState, AIMessage, AIToolCall, MessagePart } from "@stream-io/stream-agents/chat";
import { StyleSheet, Text, View } from "react-native";

import { useAIIcons } from "../icons";
import { primitives } from "../internal/tokens";
import { StreamingReasoningView } from "../reasoning/StreamingReasoningView";
import { type OtherPartParams, useComponentFactory } from "../session/AgentSessionComponentFactory";
import { useAgentStrings } from "../strings";
import { useAgentTheme } from "../theme";
import { AIToolCallView } from "../tools/AIToolCallView";
import { ToolApprovalCard } from "../tools/ToolApprovalCard";
import { ToolCallsPanel } from "../tools/ToolCallsPanel";
import { SourcesRow } from "./SourcesRow";
import { StreamingMessageView } from "./StreamingMessageView";

/** What answers a tool call's question or sign-in: a conversation's actions, or the app's own. */
export type ToolCallActions = {
  readonly onDecideTool: ((toolCallId: string, allowed: boolean) => void) | undefined;
  readonly onConnectTool: ((toolCallId: string) => void) | undefined;
  readonly onDeclineAuthorization: ((toolCallId: string) => void) | undefined;
  readonly onRetryAuthorization: ((call: AIToolCall) => void) | undefined;
};

/** The actions of `state`, where `actions` names none of its own. */
export const toolCallActions = (
  state: AgentSessionState | undefined,
  actions: Partial<ToolCallActions> = {},
): ToolCallActions => ({
  onDecideTool: actions.onDecideTool ?? (state ? (id, allowed) => state.decideTool(id, allowed) : undefined),
  onConnectTool: actions.onConnectTool ?? (state ? (id) => state.connectTool(id) : undefined),
  onDeclineAuthorization: actions.onDeclineAuthorization ?? (state ? (id) => state.declineToolAuthorization(id) : undefined),
  onRetryAuthorization: actions.onRetryAuthorization ?? (state ? (call) => state.retryToolAuthorization(call) : undefined),
});

export type AIToolCallPartViewProps = {
  readonly call: AIToolCall;
  readonly actions: ToolCallActions;
  /** Whether the call's row shows. Its question, sign-in and a sign-in to retry show either way. */
  readonly showToolCalls?: boolean | undefined;
};

/**
 * A tool call of a reply: its row, then, while it waits for the person here, its question
 * (`ToolApprovalCard`, only with an `approval`) or its sign-in (the `ToolAuthorization` slot).
 */
export const AIToolCallPartView = ({ actions, call, showToolCalls = true }: AIToolCallPartViewProps) => {
  const { ToolAuthorization } = useComponentFactory();
  const { onConnectTool, onDecideTool, onDeclineAuthorization, onRetryAuthorization } = actions;
  const { approval, authorization } = call;
  return (
    <View style={styles.tool}>
      {authorization?.canRetry && onRetryAuthorization ? (
        <ToolCallsPanel onRetryAuthorization={onRetryAuthorization} toolCalls={[call]} />
      ) : showToolCalls ? (
        <AIToolCallView part={call} />
      ) : null}
      {call.status === "awaiting_approval" && approval && onDecideTool ? (
        <ToolApprovalCard approval={approval} onDecide={(allowed) => onDecideTool(call.id, allowed)} />
      ) : null}
      {call.status === "awaiting_authorization" && authorization?.url && onConnectTool && onDeclineAuthorization ? (
        <ToolAuthorization
          authorization={authorization}
          call={call}
          onConnect={() => onConnectTool(call.id)}
          onDecline={() => onDeclineAuthorization(call.id)}
        />
      ) : null}
    </View>
  );
};

/**
 * A part of a reply this version can't show, as a neutral line: the `OtherPart` slot's default,
 * as iOS's `UnsupportedPartView`.
 */
export const UnsupportedPartView = (_: OtherPartParams) => {
  const strings = useAgentStrings();
  const { colors, messageParts } = useAgentTheme();
  const { Info } = useAIIcons();
  return (
    <View style={[styles.unsupported, messageParts?.unsupported?.container]}>
      <Info color={colors.grey} />
      <Text style={[styles.unsupportedText, { color: colors.grey }, messageParts?.unsupported?.text]}>
        {strings.unsupportedStep}
      </Text>
    </View>
  );
};

export type AIMessagePartViewProps = {
  readonly part: MessagePart;
  readonly message: AIMessage;
  readonly actions: ToolCallActions;
  readonly showToolCalls?: boolean | undefined;
  /** Called when the part's text starts or stops being typed out. */
  readonly onWritingChange?: ((isWriting: boolean) => void) | undefined;
};

/**
 * One part of a reply: a round of thinking, a tool call with its question or sign-in, its text,
 * or a page it cites. Its UI is the list's to show, and a part this package does not read goes to
 * the `OtherPart` slot, which says it can't be shown by default.
 */
export const AIMessagePartView = ({ actions, message, onWritingChange, part, showToolCalls }: AIMessagePartViewProps) => {
  const { OtherPart } = useComponentFactory();
  switch (part.type) {
    case "reasoning":
      // A round's id is only unique within its message: a row reused for another reply starts afresh.
      return <StreamingReasoningView part={part} stepKey={`${message.id}:${part.id}`} />;
    case "tool":
      return <AIToolCallPartView actions={actions} call={part.call} showToolCalls={showToolCalls} />;
    case "text":
      return part.text === "" ? null : (
        <StreamingMessageView text={part.text} {...(onWritingChange ? { onWritingChange } : {})} />
      );
    case "source":
      return <SourcesRow sources={[part]} />;
    case "other":
      return <OtherPart message={message} part={part} />;
    default:
      return null;
  }
};

const styles = StyleSheet.create({
  tool: { gap: 8 },
  unsupported: { alignItems: "center", flexDirection: "row", gap: 8 },
  unsupportedText: { flexShrink: 1, fontSize: primitives.typographyFontSizeSm },
});
