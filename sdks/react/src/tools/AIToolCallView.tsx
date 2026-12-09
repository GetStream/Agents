import type { AIToolCall } from "@stream-io/stream-agents/chat";

import {
  IconAIHandRaised,
  IconAIKey,
  IconCheckmark,
  IconExclamationCircleFill,
  IconLoading,
  IconMinusCircle,
} from "../icons.js";
import { cx, formatCallDuration, useNow } from "../internal/utils.js";
import { type AgentStrings, useAgentStrings } from "../strings.js";

/** Whether a tool call is over, one way or another. */
export const isToolCallFinished = (call: AIToolCall): boolean =>
  call.status === "completed" || call.status === "failed" || call.status === "cancelled";

const isWaiting = (call: AIToolCall) =>
  call.status === "awaiting_approval" || call.status === "awaiting_authorization";

/** What a tool call's row says under its title: its own detail, else its status in words. */
export const toolCallDetail = (call: AIToolCall, strings: AgentStrings): string | undefined => {
  if (call.approval?.decision === "declined") {
    return call.detail ?? strings.toolCallDeclined;
  }
  switch (call.status) {
    case "awaiting_approval":
      return call.detail ?? strings.toolCallAwaitingApproval;
    case "awaiting_authorization":
      return call.detail ?? strings.toolCallAwaitingAuthorization;
    case "failed":
      return call.detail ?? strings.toolCallFailed;
    case "cancelled":
      return call.detail ?? strings.toolCallCancelled;
    default:
      return call.detail;
  }
};

// A status this package doesn't know reads as still running.
const StatusIcon = ({ call }: { call: AIToolCall }) => {
  switch (call.status) {
    case "awaiting_approval":
      return <IconAIHandRaised />;
    case "awaiting_authorization":
      return <IconAIKey />;
    case "completed":
      return <IconCheckmark />;
    case "failed":
      return <IconExclamationCircleFill />;
    case "cancelled":
      return <IconMinusCircle />;
    default:
      return <IconLoading />;
  }
};

export type AIToolCallViewProps = {
  readonly part: AIToolCall;
  readonly className?: string | undefined;
};

/**
 * One tool call: what it does, how it is going, and how long it ran, ticking while it runs and
 * fixed once it is done.
 */
export const AIToolCallView = ({ className, part }: AIToolCallViewProps) => {
  const strings = useAgentStrings();
  const finished = isToolCallFinished(part);
  const waiting = isWaiting(part);
  const running = !finished && !waiting;
  const now = useNow(running && part.startedAt !== undefined);
  const detail = toolCallDetail(part, strings);
  const elapsedMs =
    part.durationMs ?? (running && part.startedAt !== undefined ? Math.max(0, now - part.startedAt) : undefined);
  return (
    <div
      className={cx("str-agents__tool-call", `str-agents__tool-call--${running ? "running" : part.status}`, className)}
      data-status={part.status}
    >
      <span
        className={cx(
          "str-agents__tool-call__icon",
          waiting && "str-agents__shimmer",
          running && "str-agents__tool-call__icon--spinning",
        )}
      >
        <StatusIcon call={part} />
      </span>
      <span className="str-agents__tool-call__text">
        <span className="str-agents__tool-call__title">{part.title}</span>
        {detail && <span className="str-agents__tool-call__detail">{detail}</span>}
      </span>
      {elapsedMs !== undefined && !waiting && (
        <span className="str-agents__tool-call__duration">{formatCallDuration(elapsedMs / 1000)}</span>
      )}
    </div>
  );
};
