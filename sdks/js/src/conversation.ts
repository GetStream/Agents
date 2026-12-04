import { nested, text, type Frame } from "./socket.js";
import type { Participant } from "./session.js";

/** Interactive UI streamed alongside an agent turn. */
export interface TurnUI {
  readonly format: string;
  readonly version?: string;
  readonly status: "streaming" | "complete";
  /**
   * The UI to show. While OpenUI streams, that is its finished statements only: the one no
   * newline has ended yet is held back, so a card grows a statement at a time rather than
   * reflowing with every delta (a gauge reading 8 before 86). Empty until one is finished.
   */
  readonly content: string;
}

/** Provider recognition finality for a transcript update. */
export type TranscriptFinality = "provisional" | "final" | "unspecified";

/** Completeness of transcript capture for a segment. */
export type TranscriptCaptureStatus = "complete_so_far" | "gap_detected" | "incomplete";

/** One line of a conversation. */
export interface Turn {
  /** The router's turn id for an agent turn, and one of our own for a participant's. */
  readonly id: string;
  /** Who said it: a person, on the call or typing, or the agent. */
  readonly speaker: "participant" | "agent";
  /** The person, when the router said who. Never set on the agent's turns. */
  readonly participant?: Participant;
  /** What was said. The agent's turn in flight grows as its deltas arrive. */
  readonly text: string;
  /**
   * True while a participant turn is still being spoken or transcribed (`speech_started` /
   * `hearing`). Absent once settled by `heard`.
   */
  readonly interim?: boolean;
  /** Stable router line id tying `speech_started`, `hearing`, `heard`, and `inReplyTo` together. */
  readonly lineId?: string;
  /** Monotonic revision within `lineId` or `id`, when reported by the router. */
  readonly revision?: number;
  /** Provider recognition finality, distinct from application turn closure. */
  readonly providerFinality?: TranscriptFinality;
  /** Capture completeness status, surfacing gaps or incomplete drain. */
  readonly captureStatus?: TranscriptCaptureStatus;
  /** The participant `lineId` that this agent turn answers, when known. */
  readonly inReplyTo?: string;
  /** Interactive UI generated for an agent turn, streaming in and then complete. */
  readonly ui?: TurnUI;
  /**
   * What the agent did on its way to the turn's text, in order: each round of the model's
   * thinking on a written reply, and each tool it called. Never set on a participant's turn.
   */
  readonly steps?: readonly TurnStep[];
  /**
   * Set once the agent is done with the turn: it answered with no tools or work left to come,
   * or it was interrupted. A turn whose tools are still running is not. Never set on a
   * participant's turn.
   */
  readonly done?: boolean;
  /** When the turn began, in milliseconds since the epoch. */
  readonly at: number;
}

/** A round of the model's thinking in an agent turn, which is read, never spoken. */
export interface ReasoningStep {
  readonly kind: "reasoning";
  /** `r1`, `r2` and on, in the order the turn thought. */
  readonly id: string;
  /** `streaming` while the model thinks, `completed` once it writes, calls a tool or finishes. */
  readonly status: "streaming" | "completed";
  /** The thinking so far. */
  readonly text: string;
  /**
   * When the model began on it, in milliseconds since the epoch: when it was asked, or took the
   * reply up again after writing or a tool, as a kept reply's step is timed.
   */
  readonly at: number;
  /** How long the model thought, in milliseconds, once it is completed. */
  readonly durationMs?: number;
}

/**
 * A tool call in an agent turn: only which call, since what was called and how it is going is
 * the call's own record, `SessionState.toolCalls.get(id)`.
 */
export interface ToolCallStep {
  readonly kind: "tool_call";
  /** The call's id, which `session.decide` answers it by while it waits in `approvals`. */
  readonly id: string;
}

/** One thing the agent did in a turn. More kinds can be added in a minor release. */
export type TurnStep = ReasoningStep | ToolCallStep;


const OPENUI_IDENT = /^\$?[A-Za-z_][A-Za-z0-9_]*$/;

/**
 * Merges an OpenUI statement patch onto an earlier OpenUI program: matching identifiers
 * update in place so `root` stays at the top, component identifiers assigned `null` are
 * removed, and new identifiers append at the end.
 */
export function mergeOpenUIStatements(base: string, patch: string): string {
  if (!base.trim()) {
    return patch;
  }
  if (!patch.trim()) {
    return base;
  }
  const order: string[] = [];
  const byIdent = new Map<string, string>();

  for (const raw of splitOpenUIStatements(base)) {
    const parsed = parseOpenUIAssignment(raw);
    if (!parsed) {
      continue;
    }
    if (!byIdent.has(parsed.ident)) {
      order.push(parsed.ident);
    }
    byIdent.set(parsed.ident, raw);
  }

  for (const raw of splitOpenUIStatements(patch)) {
    const parsed = parseOpenUIAssignment(raw);
    if (!parsed) {
      continue;
    }
    if (parsed.rhs === "null" && !parsed.ident.startsWith("$")) {
      byIdent.delete(parsed.ident);
      const idx = order.indexOf(parsed.ident);
      if (idx >= 0) {
        order.splice(idx, 1);
      }
      continue;
    }
    if (!byIdent.has(parsed.ident)) {
      order.push(parsed.ident);
    }
    byIdent.set(parsed.ident, `${parsed.ident} = ${parsed.rhs}`);
  }

  return order.flatMap((ident) => {
    const stmt = byIdent.get(ident);
    return stmt !== undefined ? [stmt] : [];
  }).join("\n");
}

/**
 * Which statements of an OpenUI program count: `all` of them; those `closed`, leaving out one a
 * bracket or a string left open; or those `finished`, also leaving out the line no newline has
 * ended, which is still being written.
 */
export type OpenUIKeep = "all" | "closed" | "finished";

/**
 * A program's statements: each line, or the lines a bracket or a string left open joined to the
 * one that closes it. Blank and comment lines are left out, and so is what `keep` leaves out.
 *
 * @internal
 */
export function splitOpenUIStatements(program: string, keep: OpenUIKeep = "all"): string[] {
  const stmts: string[] = [];
  let current = "";
  let quote = "";
  let escaped = false;
  let depth = 0;

  const lines = program.split("\n");
  if (keep === "finished") {
    // What follows the last newline is still being written.
    lines.pop();
  }
  for (const line of lines) {
    if (!quote && depth === 0) {
      const trimmed = line.trim();
      if (!trimmed || trimmed.startsWith("//") || trimmed.startsWith("#")) {
        continue;
      }
    }
    current = current ? `${current}\n${line}` : line;
    for (let i = 0; i < line.length; i++) {
      const ch = line[i]!;
      if (escaped) {
        escaped = false;
        continue;
      }
      if (quote) {
        if (ch === "\\") {
          escaped = true;
        } else if (ch === quote) {
          quote = "";
        }
        continue;
      }
      if (ch === "/" && line[i + 1] === "/") {
        break;
      }
      if (ch === '"' || ch === "'") {
        quote = ch;
      } else if (ch === "(" || ch === "[" || ch === "{") {
        depth++;
      } else if ((ch === ")" || ch === "]" || ch === "}") && depth > 0) {
        depth--;
      }
    }
    if (!quote && depth === 0) {
      const finished = current.trim();
      if (finished) {
        stmts.push(finished);
      }
      current = "";
    }
  }
  const tail = current.trim();
  if (tail && keep === "all") {
    stmts.push(tail);
  }
  return stmts;
}

function parseOpenUIAssignment(stmt: string): { ident: string; rhs: string } | undefined {
  for (let i = 0; i < stmt.length; i++) {
    if (stmt[i] !== "=") {
      continue;
    }
    const prev = i > 0 ? stmt[i - 1] : "";
    if (prev === "!" || prev === "<" || prev === ">" || prev === "=") {
      continue;
    }
    if (stmt[i + 1] === "=") {
      i++;
      continue;
    }
    const ident = stmt.slice(0, i).trim();
    if (!OPENUI_IDENT.test(ident)) {
      return undefined;
    }
    return { ident, rhs: stmt.slice(i + 1).trim() };
  }
  return undefined;
}

/** @internal The person a frame says spoke, when it says who. */
export function participantOf(frame: Frame): Participant | undefined {
  const who = nested(frame, "participant");
  return who
    ? Object.freeze({ id: text(who, "id"), userId: text(who, "user_id"), name: text(who, "name") })
    : undefined;
}
