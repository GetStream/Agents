import type { AgentSessionState, AIMessage, AIToolCall, MessagePart } from "@stream-io/stream-agents/chat";

import { StreamingReasoningView } from "../reasoning/StreamingReasoningView.js";
import { useComponentFactory } from "../session/AgentSessionComponentFactory.js";
import { AIToolCallView } from "../tools/AIToolCallView.js";
import { ToolApprovalCard } from "../tools/ToolApprovalCard.js";
import { ToolCallsPanel } from "../tools/ToolCallsPanel.js";
import { SourcesRow } from "./SourcesRow.js";
import { StreamingMessageView } from "./StreamingMessageView.js";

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
    <div className="str-agents__message-part__tool">
      {authorization?.canRetry && onRetryAuthorization ? (
        <ToolCallsPanel onRetryAuthorization={onRetryAuthorization} toolCalls={[call]} />
      ) : (
        showToolCalls && <AIToolCallView part={call} />
      )}
      {call.status === "awaiting_approval" && approval && onDecideTool && (
        <ToolApprovalCard approval={approval} onDecide={(allowed) => onDecideTool(call.id, allowed)} />
      )}
      {call.status === "awaiting_authorization" && authorization?.url && onConnectTool && onDeclineAuthorization && (
        <ToolAuthorization
          authorization={authorization}
          call={call}
          onConnect={() => onConnectTool(call.id)}
          onDecline={() => onDeclineAuthorization(call.id)}
        />
      )}
    </div>
  );
};

export type AIMessagePartViewProps = {
  readonly part: MessagePart;
  readonly message: AIMessage;
  readonly actions: ToolCallActions;
  readonly showToolCalls?: boolean | undefined;
};

/**
 * One part of a reply: a round of thinking, a tool call with its question or sign-in, its text,
 * or a page it cites. Its UI is the list's to show, and a part this package does not read goes to
 * the `OtherPart` slot, which shows nothing by default.
 */
export const AIMessagePartView = ({ actions, message, part, showToolCalls }: AIMessagePartViewProps) => {
  const { OtherPart } = useComponentFactory();
  switch (part.type) {
    case "reasoning":
      return <StreamingReasoningView part={part} />;
    case "tool":
      return <AIToolCallPartView actions={actions} call={part.call} showToolCalls={showToolCalls} />;
    case "text":
      return part.text === "" ? null : <StreamingMessageView text={part.text} />;
    case "source":
      return <SourcesRow sources={[part]} />;
    case "other":
      return <OtherPart message={message} part={part} />;
    default:
      return null;
  }
};
