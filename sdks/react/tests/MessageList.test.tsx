import { AgentSessionState } from "@stream-io/stream-agents/chat";
import { act } from "react";
import { describe, expect, it } from "vitest";

import { AIMarkdown, type AIMarkdownCodeBlockProps, type AssistantMessageParams, AssistantMessageItem, MessageList } from "../src/index.js";
import { question, reply } from "./fixtures.js";
import { render } from "./render.js";

describe("MessageList", () => {
  it("draws only the reply that changed when the conversation updates, not those before it", () => {
    const drawn = new Map<string, number>();
    const CountedReply = (params: AssistantMessageParams) => {
      drawn.set(params.message.id, (drawn.get(params.message.id) ?? 0) + 1);
      return <AssistantMessageItem {...params} />;
    };
    const earlier = [question("q1", "Plan a weekend"), reply("r1", "Two days by the lake.")];
    const state = AgentSessionState.preview({ messages: [...earlier, question("q2", "And food?"), reply("r2", "Try")], reply: null });
    const { container } = render(<MessageList componentFactory={{ AssistantMessage: CountedReply }} state={state} />);
    const before = { r1: drawn.get("r1"), r2: drawn.get("r2") };

    // The state keeps the messages that didn't change the same objects.
    for (const text of ["Try the trout", "Try the trout and the burek."]) {
      act(() => state.state.partialNext({ messages: [...state.state.getLatestValue().messages.slice(0, -1), reply("r2", text)] }));
    }

    expect(drawn.get("r1")).toBe(before.r1);
    expect(drawn.get("r2")).toBe((before.r2 ?? 0) + 2);
    expect(container.textContent).toContain("Two days by the lake.");
  });
});

describe("AIMarkdown", () => {
  it("doesn't parse its Markdown again when what it shows didn't change", () => {
    let drawn = 0;
    const codeBlocks = {
      weather: ({ data }: AIMarkdownCodeBlockProps) => {
        drawn += 1;
        return <p>{data}</p>;
      },
    };
    const markdown = "```weather\n21\n```";
    const { container, rerender } = render(<AIMarkdown codeBlocks={codeBlocks}>{markdown}</AIMarkdown>);
    rerender(<AIMarkdown codeBlocks={codeBlocks}>{markdown}</AIMarkdown>);
    rerender(<AIMarkdown codeBlocks={codeBlocks}>{markdown}</AIMarkdown>);

    expect(drawn).toBe(1);
    expect(container.textContent).toBe("21");
  });
});
