import type { MessagePart, SourcePart } from "@stream-io/stream-agents/chat";
import type { ReactNode } from "react";
import { isToolCallFinished } from "@stream-io/stream-agents/react";

import { cx } from "../internal/utils.js";
import { type AssistantMessageParams, useComponentFactory } from "../session/AgentSessionComponentFactory.js";
import { AIMessagePartView, toolCallActions } from "./AIMessagePartView.js";
import { SourcesRow } from "./SourcesRow.js";
import { StreamingMessageView } from "./StreamingMessageView.js";

type Shown = { key: string; part: MessagePart } | { key: string; sources: SourcePart[] };

// The parts in order, the sources next to each other in one row.
const shownParts = (parts: readonly MessagePart[]): Shown[] => {
  const shown: Shown[] = [];
  parts.forEach((part, index) => {
    if (part.type !== "source") {
      shown.push({ key: partKey(part, index), part });
      return;
    }
    const last = shown[shown.length - 1];
    if (last && "sources" in last) {
      last.sources.push(part);
    } else {
      shown.push({ key: `sources-${part.id}`, sources: [part] });
    }
  });
  return shown;
};

const partKey = (part: MessagePart, index: number) => {
  switch (part.type) {
    case "reasoning":
    case "other":
      return `${part.type}-${part.id}`;
    case "tool":
      return `tool-${part.call.id}`;
    default:
      return `${part.type}-${index}`;
  }
};

export type AssistantMessageItemProps = AssistantMessageParams & { readonly className?: string | undefined };

/**
 * A reply of the agent's: its parts in the order it has them, rounds of thinking, tool calls with
 * their questions and sign-ins, its text, typed out as it streams in, the UI it wrote, in place of
 * its text when the list shows it, and the pages it cites, then what it sent with it.
 */
export const AssistantMessageItem = ({
  attachments,
  className,
  generatedUI,
  isGenerating,
  message,
  onConnectTool,
  onDecideTool,
  onDeclineAuthorization,
  onRetryAuthorization,
  parts,
  showToolCalls,
  state,
  text,
}: AssistantMessageItemProps) => {
  const { Attachment } = useComponentFactory();
  const actions = toolCallActions(state, { onConnectTool, onDecideTool, onDeclineAuthorization, onRetryAuthorization });
  const showsUI = generatedUI !== undefined && generatedUI !== null;
  // Once the reply has words, its calls that are over have done their part: only those still under
  // way, a sign-in to retry, and a failure, which stays in the history to say what went wrong, keep
  // their rows.
  const said = text.trim() !== "" || parts.some((part) => part.type === "text" && part.text.trim() !== "");
  let hasText = false;
  let hasUI = false;
  const rendered: ReactNode[] = shownParts(parts).map((shown) => {
    if ("sources" in shown) {
      return <SourcesRow key={shown.key} sources={shown.sources} />;
    }
    const { part } = shown;
    if (part.type === "text") {
      hasText = true;
      // The UI the agent wrote shows in place of its words.
      if (showsUI) {
        return null;
      }
    }
    if (part.type === "ui") {
      hasUI = true;
      return showsUI ? (
        <div className="str-agents__assistant-message__ui" key={shown.key}>
          {generatedUI}
        </div>
      ) : null;
    }
    return (
      <div className="str-agents__message-part" data-type={part.type} key={shown.key}>
        <AIMessagePartView
          actions={actions}
          message={message}
          part={part}
          showToolCalls={
            part.type === "tool" && said && isToolCallFinished(part.call) && part.call.status !== "failed" ? false : showToolCalls
          }
        />
      </div>
    );
  });
  return (
    <div
      aria-busy={isGenerating}
      className={cx("str-agents__assistant-message", isGenerating && "str-agents__assistant-message--generating", className)}
    >
      {rendered}
      {/* A reply whose text is not among its parts shows it after them. */}
      {!hasText && !showsUI && text !== "" && <StreamingMessageView text={text} />}
      {showsUI && !hasUI && <div className="str-agents__assistant-message__ui">{generatedUI}</div>}
      {attachments.length > 0 && (
        <div className="str-agents__assistant-message__attachments">
          {attachments.map((attachment, index) => (
            <Attachment attachment={attachment} key={`${index}-${attachment.url ?? ""}`} role="assistant" />
          ))}
        </div>
      )}
    </div>
  );
};
