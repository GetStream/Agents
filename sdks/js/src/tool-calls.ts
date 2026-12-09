import type { Schemas } from "./client.js";
import type { Turn } from "./conversation.js";
import { nested, number, text, type Frame } from "./socket.js";
import type { SessionState, ToolCall } from "./state-types.js";

/** A tool call as the router describes it in a `tool_call.*` frame. */
export type ToolCallState = Schemas["ToolCallState"];

/** `in_progress`, `waiting` for a person's approval, `success`, `failed` or `cancelled`. */
export type ToolCallStatus = Schemas["ToolCallStatus"];

const frameTypes: ReadonlySet<string> = new Set(["tool_call.started", "tool_call.progress", "tool_call.finished"]);

/**
 * The tool calls `turn` made, in the order it called them, each as the session last reported
 * it: what a view under a reply shows, read from `session.state` outside React, where
 * `useTurnToolCalls` does it. Empty for a participant's turn, and for one that called nothing.
 *
 * ```ts
 * const { turns, toolCalls } = session.state.getLatestValue();
 * for (const turn of turns) render(turn, turnToolCalls({ toolCalls }, turn));
 * ```
 */
export function turnToolCalls(state: Pick<SessionState, "toolCalls">, turn: Turn): readonly ToolCall[] {
  const calls: ToolCall[] = [];
  for (const step of turn.steps ?? []) {
    const call = step.kind === "tool_call" ? state.toolCalls.get(step.id) : undefined;
    if (call) {
      calls.push(call);
    }
  }
  return calls;
}

/** The state a `tool_call.*` frame carries, or undefined for any other frame. */
export function toolCallStateOf(frame: Frame): ToolCallState | undefined {
  const type = text(frame, "type");
  const id = text(frame, "tool_call_id");
  if (!frameTypes.has(type) || id === "") {
    return undefined;
  }
  const optional = (key: "display_title" | "progress" | "approved_at" | "rejected_at" | "error") =>
    text(frame, key) === "" ? {} : { [key]: text(frame, key) };
  const custom = nested(frame, "custom");
  return Object.freeze({
    type: type as ToolCallState["type"],
    tool_call_id: id,
    tool: text(frame, "tool"),
    turn_id: text(frame, "turn_id"),
    status: text(frame, "status") as ToolCallStatus,
    started_at: text(frame, "started_at"),
    duration_ms: number(frame, "duration_ms"),
    ...optional("display_title"),
    ...optional("progress"),
    ...optional("approved_at"),
    ...optional("rejected_at"),
    ...optional("error"),
    ...(custom ? { custom } : {}),
  });
}

/**
 * What to call a tool call in the conversation. While it runs or waits, the last thing said
 * about it, such as "Comparing 40 flights" or the question it waits on; otherwise its tool's
 * display title, such as "Checking the weather", or the tool's name for a tool declared
 * without one.
 */
export function toolCallTitle(call: ToolCallState): string {
  const running = call.status === "in_progress" || call.status === "waiting";
  return (running && call.progress) || call.display_title || call.tool;
}
