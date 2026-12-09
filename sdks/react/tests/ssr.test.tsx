// @vitest-environment node
import { previewMessage } from "@stream-io/stream-agents/chat";
import { renderToString } from "react-dom/server";
import { describe, expect, it } from "vitest";

import { AIUIHost, AIUIView, AssistantMessageItem, SpeechToTextButton, UserMessageItem } from "../src/index.js";
import { approval, toolCall } from "./fixtures.js";

// `AgentSessionView`, `MessageList` and `MessageComposer` read the session with the SDK's
// `useStateStore`, which has no server snapshot, so they render in the browser only.

describe("server rendering", () => {
  it("renders a reply's generated UI on a server, which has no window, waiting to come in", () => {
    expect(typeof window).toBe("undefined");
    const host = new AIUIHost({
      renderers: [{ createEngine: () => ({ view: (document) => <div>{document.content}</div> }), format: "a2ui" }],
      send: () => undefined,
    });

    const html = renderToString(
      <AIUIView document={{ content: "ssr-ui-marker", format: "a2ui", isStreaming: true, version: undefined }} host={host} messageId="a1" />,
    );

    expect(html).toContain("ssr-ui-marker");
    expect(html).toContain('data-entrance="hidden"');
  });

  it("renders a question and a reply with its thinking, tool calls and an approval", () => {
    const reply = previewMessage({
      id: "a1",
      role: "assistant",
      text: "It is **sunny**.",
      parts: [
        { type: "reasoning", id: "r1", text: "Check the forecast.", summary: undefined, isStreaming: false, durationMs: 2_000 },
        { type: "tool", call: toolCall({ status: "running", startedAt: 0 }) },
        { type: "tool", call: toolCall({ id: "c2", status: "awaiting_approval", approval: approval() }) },
        { type: "text", text: "It is **sunny**." },
      ],
    });

    const html = renderToString(
      <>
        <UserMessageItem attachments={[]} message={previewMessage({ id: "q1", role: "user", text: "Weather in Ohrid?" })} text="Weather in Ohrid?" />
        <AssistantMessageItem
          attachments={[]}
          isGenerating={false}
          message={reply}
          onDecideTool={() => undefined}
          parts={reply.parts}
          state={undefined}
          text={reply.text}
        />
      </>,
    );

    expect(html).toContain("Weather in Ohrid?");
    expect(html).toContain("Thought for 2s");
    expect(html).toContain("Book the flight?");
    expect(html).toContain("<strong>sunny</strong>");
  });

  it("renders no dictation button, since only the browser knows whether it can listen", () => {
    expect(renderToString(<SpeechToTextButton onTranscript={() => undefined} />)).toBe("");
  });
});
