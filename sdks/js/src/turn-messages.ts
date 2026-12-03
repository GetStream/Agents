import type { ReasoningStep, Turn } from "./conversation.js";
import type { ToolApprovalRequest } from "./session.js";
import type { SessionState, ToolCall } from "./state-types.js";
import { chatKeepsCustom } from "./stream.js";

/**
 * The turns of a conversation kept in no channel, an incognito session's, as the Stream Chat
 * messages a kept one is written into, so the AI components' `fromStreamMessage` reads both
 * alike.
 *
 * Each of the person's turns is a message, and the agent's turns between two of them are one
 * reply, as the router writes a reply whose tools it waited on: its text, its UI as `ai_ui`,
 * and each round of thinking and each tool call as an `ai_reasoning` or `ai_tool_call` step,
 * `generating` until the agent is done with it. A call waiting in `approvals` asks the
 * session's user, as its step does in a kept conversation. The thinking in full is handed
 * over by the reply and the step, as a kept reply's live updates carry it.
 */
export class TurnMessages {
  private readonly userId: string;
  private readonly think: (message: { id: string; reasoning: unknown }) => void;
  /** Each message as last made, by its first turn's id, with what it was made of. */
  private made = new Map<string, Made>();

  /** `think` takes each round of a reply's thinking, as a kept reply's live update carries it. */
  constructor(userId: string, think: (message: { id: string; reasoning: unknown }) => void) {
    this.userId = userId;
    this.think = think;
  }

  /** The messages of a session's `state`, oldest first: the same object for each that didn't change. */
  messages(record: Pick<SessionState, "turns" | "toolCalls" | "approvals" | "connection">): readonly Record<string, unknown>[] {
    const connected = record.connection.kind !== "disconnected";
    const groups: Turn[][] = [];
    for (const turn of record.turns) {
      const last = groups[groups.length - 1];
      if (turn.speaker === "agent" && last?.[0]?.speaker === "agent") {
        last.push(turn);
      } else {
        groups.push([turn]);
      }
    }
    const custom = chatKeepsCustom();
    const made = new Map<string, Made>();
    const messages = groups.map((turns, index) => {
      // Only the latest reply can still be written: one the person asked over is as it was left.
      const generating = index === groups.length - 1 && connected && turns[turns.length - 1]?.done !== true;
      const id = turns[0]!.id;
      // Each call the reply made, as it is now: a call changes without its turn doing so.
      const calls = turns
        .flatMap((turn) => turn.steps ?? [])
        .flatMap((step) => (step.kind === "tool_call" ? [record.toolCalls.get(step.id)] : []));
      const before = this.made.get(id);
      const same =
        before !== undefined &&
        before.custom === custom &&
        before.generating === generating &&
        before.approvals === record.approvals &&
        before.turns.length === turns.length &&
        before.turns.every((turn, at) => turn === turns[at]) &&
        before.calls.length === calls.length &&
        before.calls.every((call, at) => call === calls[at]);
      const one = same
        ? before
        : {
            turns,
            calls,
            generating,
            approvals: record.approvals,
            custom,
            message: this.make(turns, record.toolCalls, generating, record.approvals, custom),
          };
      made.set(id, one);
      return one.message;
    });
    this.made = made;
    return messages;
  }

  private make(
    turns: readonly Turn[],
    toolCalls: SessionState["toolCalls"],
    generating: boolean,
    approvals: readonly ToolApprovalRequest[],
    custom: boolean,
  ): Record<string, unknown> {
    const first = turns[0]!;
    if (first.speaker === "participant") {
      const fields = first.interim ? { generating: true, source: "speech" } : {};
      return messageOf(first.id, first.text, [], first.at, { user: { id: first.participant?.userId || this.userId } }, fields, custom);
    }
    let rounds = 0;
    const steps: Record<string, unknown>[] = [];
    for (const step of turns.flatMap((turn) => turn.steps ?? [])) {
      if (step.kind === "reasoning") {
        // Numbered across the reply, which a tool's result carries on in a turn of its own.
        const id = `r${++rounds}`;
        this.think({ id: first.id, reasoning: { id, offset: 0, text: step.text } });
        steps.push(reasoningStep(id, step));
      } else {
        const call = toolCalls.get(step.id);
        if (call) {
          steps.push(toolStep(call, approvals.find((request) => request.id === step.id), this.userId));
        }
      }
    }
    const ui = turns.findLast((turn) => turn.ui)?.ui;
    const fields = {
      ai_generated: true,
      generating,
      turn_id: first.id,
      ...(ui
        ? {
            ai_ui: {
              v: 1,
              format: ui.format,
              ...(ui.version ? { version: ui.version } : {}),
              status: ui.status,
              content: ui.content,
            },
          }
        : {}),
    };
    const text = turns
      .map((turn) => turn.text)
      .filter((said) => said)
      .join("\n\n");
    return messageOf(first.id, text, steps, first.at, {}, fields, custom);
  }
}

interface Made {
  readonly turns: readonly Turn[];
  readonly calls: readonly (ToolCall | undefined)[];
  readonly generating: boolean;
  readonly approvals: readonly ToolApprovalRequest[];
  readonly custom: boolean;
  readonly message: Record<string, unknown>;
}

/**
 * A message as the installed stream-chat holds one: the app's fields top level and times as
 * Dates in 9; under `custom` and in nanoseconds in 10.
 */
function messageOf(
  id: string,
  text: string,
  attachments: Record<string, unknown>[],
  at: number,
  extra: Record<string, unknown>,
  fields: Record<string, unknown>,
  custom: boolean,
): Record<string, unknown> {
  const common = { id, text, type: "regular", status: "received", attachments, ...extra };
  if (custom) {
    return Object.freeze({ ...common, custom: fields, created_at: at * 1e6, updated_at: at * 1e6 });
  }
  return Object.freeze({ ...fields, ...common, created_at: new Date(at), updated_at: new Date(at) });
}

function reasoningStep(id: string, step: ReasoningStep): Record<string, unknown> {
  return {
    type: "ai_reasoning",
    id,
    status: step.status,
    ...(step.durationMs !== undefined ? { duration_ms: step.durationMs } : {}),
  };
}

/** A call's status as a kept reply's step says it. One a newer router added is passed on as it came. */
const STEP_STATUS: Partial<Record<string, string>> = {
  in_progress: "running",
  waiting: "running",
  success: "completed",
  failed: "failed",
  cancelled: "cancelled",
};

/** The statuses a call ends in. */
const FINISHED: ReadonlySet<string> = new Set(["success", "failed", "cancelled"]);

/**
 * What a call's step says of it: what whoever runs it last said while it runs, words to be said
 * as written left out as Stream Chat leaves them out, then the router's own progress; once it
 * ended, only the reason the person gave for declining it.
 */
function summaryOf(call: ToolCall, finished: boolean): { summary?: string } {
  if (!finished) {
    const going = call.summary || call.progress;
    return going ? { summary: going } : {};
  }
  return call.status === "cancelled" && call.rejected_at && call.error ? { summary: call.error } : {};
}

function toolStep(
  call: ToolCall,
  waiting: ToolApprovalRequest | undefined,
  userId: string,
): Record<string, unknown> {
  const status = STEP_STATUS[call.status] ?? call.status;
  // A status this SDK does not know is still going on, as Stream's views read it.
  const finished = FINISHED.has(call.status);
  const asking = waiting !== undefined && !finished;
  const { approval } = waiting ?? {};
  return {
    type: "ai_tool_call",
    id: call.tool_call_id,
    name: call.tool,
    // A kept reply's step carries the title the tool declared, so an incognito one does too:
    // without it, Stream's view falls back to the tool's name.
    ...(call.display_title ? { display_title: call.display_title } : {}),
    status: asking ? "awaiting_approval" : status,
    // As the router keeps the step in Stream Chat: how the call is going while it runs, nothing
    // once it ended, and why the person declined one they declined.
    ...summaryOf(call, finished),
    ...(finished ? { duration_ms: call.duration_ms } : {}),
    ...(asking && approval
      ? {
          target_user_id: userId,
          approval: {
            title: approval.title,
            ...(approval.message ? { message: approval.message } : {}),
            ...(waiting.reason ? { reason: waiting.reason } : {}),
            ...(approval.allowTitle ? { allow_title: approval.allowTitle } : {}),
            ...(approval.declineTitle ? { decline_title: approval.declineTitle } : {}),
          },
        }
      : {}),
  };
}
