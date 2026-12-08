import type { AIMessage, MessagePart, ThinkingStatus } from "@stream-io/stream-agents/chat";
import { renderHook } from "@testing-library/react-native";

import { type MessageListRow, useMessageListRows } from "../src/session/rows";
import { toolCall } from "./fixtures";
import { pending, reply, user } from "./list";

type Options = { messages: readonly AIMessage[]; status?: ThinkingStatus };

const IDLE: ThinkingStatus = { kind: "idle" };
const THINKING: ThinkingStatus = { kind: "thinking", label: undefined };
const STREAMING: ThinkingStatus = { kind: "streaming" };

const render = (options: Options) =>
  renderHook(
    ({ messages, status = IDLE }: Options) => useMessageListRows({ canShowUI: undefined, messages, status }),
    { initialProps: options },
  );

const shapeOf = (row: MessageListRow) =>
  row.kind === "tail"
    ? `tail:${row.turnKey}${row.isThinking ? ":thinking" : ""}`
    : `${row.key}:${row.position}:${row.turnKey}`;

describe("useMessageListRows", () => {
  it("lists the messages by turn, ends the latest turn, and anchors it", () => {
    const { result } = render({
      messages: [user("q1", "One?"), reply("a1", "One."), user("q2", "Two?"), reply("a2", "Two.")],
    });
    expect(result.current.rows.map(shapeOf)).toEqual([
      "q1:turn:q1",
      "a1:message:q1",
      "q2:turn:q2",
      "a2:message:q2",
      "tail:q2",
    ]);
    expect(result.current.anchorKey).toBe("q2");
  });

  it("has no rows and nothing to anchor without messages", () => {
    const { result } = render({ messages: [], status: THINKING });
    // A tail row here would show the footer a second time, under the empty view.
    expect(result.current.rows).toEqual([]);
    expect(result.current.anchorKey).toBeUndefined();
  });

  it("thinks under the question while the agent answers and its reply shows nothing", () => {
    const question = user("q1", "One?");
    const { rerender, result } = render({ messages: [question], status: THINKING });
    expect(result.current.rows.map(shapeOf)).toEqual(["q1:turn:q1", "tail:q1:thinking"]);

    // A reply begun but empty is not on screen: the agent still thinks.
    rerender({ messages: [question, reply("a1", "", { isGenerating: true })], status: STREAMING });
    expect(result.current.rows.map(shapeOf)).toEqual(["q1:turn:q1", "tail:q1:thinking"]);

    rerender({ messages: [question, reply("a1", "On", { isGenerating: true })], status: STREAMING });
    expect(result.current.rows.map(shapeOf)).toEqual(["q1:turn:q1", "a1:message:q1", "tail:q1"]);
  });

  it("stops thinking once the agent stops, with the question still there", () => {
    const messages = [user("q1", "One?")];
    const { rerender, result } = render({ messages, status: THINKING });
    rerender({ messages, status: IDLE });
    // A spinner left after a stop or a failure would say the agent is still at it.
    expect(result.current.rows.map(shapeOf)).toEqual(["q1:turn:q1", "tail:q1"]);
    rerender({ messages, status: { cause: undefined, canRetry: true, kind: "error", message: "Offline" } });
    expect(result.current.rows.map(shapeOf)).toEqual(["q1:turn:q1", "tail:q1"]);
  });

  describe("between the steps of a reply being written", () => {
    const reasoning = (id: string, isStreaming = false): MessagePart => ({
      durationMs: undefined,
      id,
      isStreaming,
      summary: undefined,
      text: "Thinking it over.",
      type: "reasoning",
    });
    const call = (id: string, status: string): MessagePart => ({ call: toolCall({ id, status }), type: "tool" });
    const writing = (parts: MessagePart[], fields: Partial<AIMessage> = {}) => [
      user("q1", "Weather?"),
      reply("a1", "", { isGenerating: true, parts, ...fields }),
    ];
    const tailOf = (rows: MessageListRow[]) => rows.find((row) => row.kind === "tail");
    // When the reply's row says the agent started thinking again, if it is.
    const thinkingOf = (rows: MessageListRow[]) => {
      const row = rows.find((candidate) => candidate.key === "a1");
      return row?.kind === "entry" ? row.thinkingSince : undefined;
    };

    beforeEach(() => jest.useFakeTimers({ now: 1000 }));
    afterEach(() => jest.useRealTimers());

    it("thinks under the reply once every step so far is over, counting from then", () => {
      const { rerender, result } = render({ messages: writing([reasoning("r1"), call("c1", "running")]), status: STREAMING });
      // The search shows itself while it runs.
      expect(thinkingOf(result.current.rows)).toBeUndefined();

      jest.setSystemTime(5000);
      rerender({ messages: writing([reasoning("r1"), call("c1", "completed")]), status: STREAMING });
      expect(thinkingOf(result.current.rows)).toBe(5000);
      // In the reply's row, which the thinking moves with as the steps fold, not under the turn.
      expect(tailOf(result.current.rows)).toMatchObject({ isThinking: false });

      // Still thinking, still counting from when it began.
      jest.setSystemTime(7000);
      rerender({ messages: writing([reasoning("r1"), call("c1", "completed")]), status: STREAMING });
      expect(thinkingOf(result.current.rows)).toBe(5000);

      // A step that ends starts the next run.
      jest.setSystemTime(9000);
      rerender({ messages: writing([reasoning("r1"), call("c1", "completed"), reasoning("r2")]), status: STREAMING });
      expect(thinkingOf(result.current.rows)).toBe(9000);
    });

    it("stops thinking once the answer starts, or the reply is done", () => {
      const parts = [reasoning("r1"), call("c1", "completed")];
      const { rerender, result } = render({ messages: writing(parts), status: STREAMING });
      expect(thinkingOf(result.current.rows)).toBe(1000);

      rerender({ messages: writing(parts, { text: "It is sunny." }), status: STREAMING });
      expect(thinkingOf(result.current.rows)).toBeUndefined();

      // The answer pausing doesn't count as thinking again.
      rerender({ messages: writing(parts, { text: "It is sunny." }), status: STREAMING });
      expect(thinkingOf(result.current.rows)).toBeUndefined();

      rerender({ messages: writing(parts, { isGenerating: false, text: "It is sunny." }), status: IDLE });
      expect(thinkingOf(result.current.rows)).toBeUndefined();
    });

    it("thinks after a step that follows what the agent wrote first, until it writes more", () => {
      const intro = "I'll look it up.";
      const { rerender, result } = render({ messages: writing([call("c1", "running")], { text: intro }), status: STREAMING });
      expect(thinkingOf(result.current.rows)).toBeUndefined();

      // With the break that follows what came before the step.
      rerender({ messages: writing([call("c1", "completed")], { text: `${intro}\n\n` }), status: STREAMING });
      expect(thinkingOf(result.current.rows)).toBe(1000);

      rerender({ messages: writing([call("c1", "completed")], { text: `${intro} It is` }), status: STREAMING });
      expect(thinkingOf(result.current.rows)).toBeUndefined();
    });

    it("does not think for a step that ends together with more of the answer", () => {
      const { rerender, result } = render({ messages: writing([call("c1", "running")], { text: "Looking." }), status: STREAMING });
      rerender({ messages: writing([call("c1", "completed")], { text: "Looking. Found it:" }), status: STREAMING });
      expect(thinkingOf(result.current.rows)).toBeUndefined();
    });

    it("leaves a step that is still going to show itself", () => {
      for (const parts of [[reasoning("r1", true)], [reasoning("r1"), call("c1", "awaiting_approval")]]) {
        const { result } = render({ messages: writing(parts), status: STREAMING });
        expect(thinkingOf(result.current.rows)).toBeUndefined();
      }
    });

    it("counts a step this version can't read as over", () => {
      const other: MessagePart = { id: "x1", kind: "ai_citation", payload: {}, type: "other" };
      const { result } = render({ messages: writing([other]), status: STREAMING });
      // Waiting on a step that never says it ended would leave nothing on screen meanwhile.
      expect(thinkingOf(result.current.rows)).toBe(1000);
    });

    it("thinks under the turn, not the reply, while the reply shows nothing", () => {
      const { result } = render({ messages: writing([]), status: STREAMING });
      expect(tailOf(result.current.rows)).toMatchObject({ isThinking: true });
      expect(thinkingOf(result.current.rows)).toBeUndefined();
    });
  });

  it("anchors the question on its way, and keeps its row and key for its copy", () => {
    const history = [user("q1", "One?"), reply("a1", "One.")];
    const { rerender, result } = render({ messages: [...history, pending("p", "Three?")], status: THINKING });
    const anchor = result.current.anchorKey;
    expect(result.current.rows.map(shapeOf)).toEqual([
      "q1:turn:q1",
      "a1:message:q1",
      `${anchor}:turn:${anchor}`,
      `tail:${anchor}:thinking`,
    ]);

    // The copy arrives under the channel's id, and takes over the row and its key.
    rerender({ messages: [...history, user("q3", "Three?")], status: THINKING });
    expect(result.current.anchorKey).toBe(anchor);
    expect(result.current.rows.map(shapeOf)).toEqual([
      "q1:turn:q1",
      "a1:message:q1",
      `${anchor}:turn:${anchor}`,
      `tail:${anchor}:thinking`,
    ]);
  });

  it("keeps the object of every row that did not change", () => {
    const q1 = user("q1", "One?");
    const { rerender, result } = render({ messages: [q1, reply("a1", "On")] });
    const [firstRow, firstReply, tail] = result.current.rows;

    rerender({ messages: [q1, reply("a1", "One.")] });
    // A new object for an unchanged row renders it again, for every token of every reply.
    expect(result.current.rows[0]).toBe(firstRow);
    expect(result.current.rows[1]).not.toBe(firstReply);
    expect(result.current.rows[2]).toBe(tail);
  });
});
