import { messageField } from "./message-field.js";

/**
 * A reply's thinking, put back together from its live updates.
 *
 * The router stores only the opening of each round of reasoning, as its step's `preview`.
 * The whole of it reaches people watching the reply live: each update carries the next window
 * of the round being streamed, in the message's `reasoning` field (`custom.reasoning` in
 * stream-chat 10). Read every update into one of these, from the client's `message.updated`
 * events rather than the channel's message list, which can fold several updates into one, and
 * show a step by its reply and its id: every reply numbers its steps from `r1`.
 *
 * ```ts
 * client.on("message.updated", (event) => event.message && reasoning.read(event.message));
 * reasoning.get(message.id, step.id);
 * ```
 */
export class LiveReasoning {
  private readonly replies = new Map<string, Map<string, { text: string; end: number }>>();

  /**
   * The thinking of reasoning step `stepId` of reply `messageId` so far, or undefined before
   * any of it arrived.
   */
  get(messageId: string, stepId: string): string | undefined {
    return this.replies.get(messageId)?.get(stepId)?.text;
  }

  /**
   * Reads the window a live update carries, if it carries one. Takes a Stream Chat message,
   * whose window is `message.reasoning` in stream-chat 9 and `message.custom.reasoning` in 10.
   */
  read(message: { id: string; reasoning?: unknown; custom?: unknown }): void {
    const window = reasoningWindowOf(message);
    if (!window) {
      return;
    }
    let steps = this.replies.get(message.id);
    if (!steps) {
      steps = new Map();
      this.replies.set(message.id, steps);
    }
    const merged = mergeReasoning(steps.get(window.id), window.offset, window.text);
    if (merged) {
      steps.set(window.id, merged);
    }
  }
}

/** The window of a round of thinking a live update carries: where it starts, in code points, and its text. */
export interface ReasoningWindow {
  /** The reasoning step it is of. */
  readonly id: string;
  readonly offset: number;
  readonly text: string;
}

/**
 * @internal The window a Stream Chat message carries, `message.reasoning` in stream-chat 9 and
 * `message.custom.reasoning` in 10, or undefined when it carries none.
 */
export function reasoningWindowOf(message: object): ReasoningWindow | undefined {
  const window = messageField(message, "reasoning");
  if (typeof window !== "object" || window === null) {
    return undefined;
  }
  const { id, offset, text } = window as Record<string, unknown>;
  // Any member of the channel can write a message's extra data, so an offset that counts no
  // code point (a fraction, a negative one) or reaches past what a round of thinking can hold is
  // ignored: one far past the end would make every later window look old, and freeze the thinking.
  return typeof id === "string" && isOffset(offset) && typeof text === "string" ? { id, offset, text } : undefined;
}

/** The furthest a window may start: as far as a 32-bit count of code points reaches. */
const MAX_OFFSET = 2 ** 31 - 1;

function isOffset(offset: unknown): offset is number {
  return typeof offset === "number" && Number.isInteger(offset) && offset >= 0 && offset <= MAX_OFFSET;
}

/**
 * @internal `held` with what `text`, which starts `offset` code points into a step's thinking,
 * has that is not held yet, or undefined when it has nothing new. A window that repeats recent
 * thinking, for somebody who joined midway, overlaps what is held; one that starts past it means
 * updates were missed, and is kept after a paragraph break rather than run on.
 */
export function mergeReasoning(
  held: { readonly text: string; readonly end: number } | undefined,
  offset: number,
  text: string,
): { readonly text: string; readonly end: number } | undefined {
  const before = held ?? { text: "", end: 0 };
  const points = Array.from(text);
  const end = offset + points.length;
  if (end <= before.end) {
    return undefined;
  }
  const gap = offset > before.end && before.text ? "\n\n" : "";
  const fresh = points.slice(Math.max(0, before.end - offset)).join("");
  return Object.freeze({ text: before.text + gap + fresh, end });
}
