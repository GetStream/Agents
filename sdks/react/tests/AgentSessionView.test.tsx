import { AgentSessionState } from "@stream-io/stream-agents/chat";
import { describe, expect, it, vi } from "vitest";

import {
  AgentSessionView,
  AIReplyActionsView,
  defaultAgentStrings,
  MessageComposer,
  type MessageComposerProps,
  thinkHarderChatOption,
} from "../src/index.js";
import { question, reply } from "./fixtures.js";
import { byLabel, click, queryByLabel, render, waitFor } from "./render.js";

describe("AgentSessionView", () => {
  it("shows the preview's conversation: the question, and the reply's markdown with its code", async () => {
    const { container } = render(<AgentSessionView state={AgentSessionState.preview({ reply: null })} />);

    // A view that dropped the messages, or the reply's markdown, fails here.
    expect(container.querySelector(".str-agents__user-message")?.textContent).toContain(
      "How do I show a conversation with an agent in React?",
    );
    const answer = container.querySelector(".str-agents__assistant-message");
    expect(answer?.querySelector("code.str-agents__code")?.textContent).toBe("AgentSessionState");
    await waitFor(() => expect(answer?.querySelector("pre")?.textContent).toContain("<AgentSessionView state={state} />"));
  });

  it("shows the empty state, and no messages, for a conversation without any", () => {
    const { container } = render(<AgentSessionView state={AgentSessionState.preview({ messages: [], reply: null })} />);

    expect(container.querySelector(".str-agents__empty-state")).not.toBeNull();
    expect(container.querySelector(".str-agents__user-message")).toBeNull();
  });

  it("shows why the session failed in place of the conversation, with a retry", () => {
    const state = AgentSessionState.preview({
      reply: null,
      connection: { kind: "failed", message: "The agent wasn't found", cause: undefined, isOffline: false },
    });
    const { container } = render(<AgentSessionView state={state} />);

    expect(container.querySelector(".str-agents__session-error")?.textContent).toContain("Couldn't connect");
    expect(container.querySelector(".str-agents__message-list")).toBeNull();
    expect(container.querySelector(".str-agents__message-composer__form")).toBeNull();
  });

  it("asks a suggestion the person picks, and offers suggestions only while the conversation is empty", () => {
    const state = AgentSessionState.preview({ messages: [], reply: null });
    const { container } = render(<AgentSessionView state={state} suggestions={["Where is my order?"]} />);

    const suggestion = container.querySelector<HTMLButtonElement>(".str-agents__suggestions__item");
    expect(suggestion?.textContent).toBe("Where is my order?");
    click(suggestion!);

    expect(state.state.getLatestValue().messages.map(({ role, text }) => ({ role, text }))).toEqual([
      { role: "user", text: "Where is my order?" },
    ]);
    expect(container.querySelector(".str-agents__suggestions")).toBeNull();
  });

  it("asks a suggestion with the reasoning effort of the way to ask picked in the composer", () => {
    const state = AgentSessionState.preview({ messages: [], reply: null });
    const createResponse = vi.spyOn(state, "createResponse");
    const option = thinkHarderChatOption(defaultAgentStrings);
    const WithOptions = (props: MessageComposerProps) => <MessageComposer {...props} chatOptions={[option]} />;
    const { container } = render(
      <AgentSessionView componentFactory={{ MessageComposer: WithOptions }} state={state} suggestions={["Plan my trip"]} />,
    );

    click(byLabel(container, "Add attachments"));
    click([...container.querySelectorAll<HTMLElement>('[role="menuitemradio"]')].find((item) => item.textContent?.includes("Think harder"))!);
    click(container.querySelector<HTMLButtonElement>(".str-agents__suggestions__item")!);

    // A suggestion asked past the composer, as before, went without the effort the person picked.
    expect(option.reasoningEffort).toBeDefined();
    expect(createResponse).toHaveBeenCalledWith("Plan my trip", { reasoningEffort: option.reasoningEffort });
  });

  it("shows no reply actions by default, and those of the ReplyActions slot when given", () => {
    const messages = [question("q1", "What's the weather?"), reply("r1", "Sunny, 24°C.")];
    const plain = render(<AgentSessionView state={AgentSessionState.preview({ messages, reply: null })} />);

    // A default that showed copy or rate buttons under every reply fails here.
    expect(queryByLabel(plain.container, "Copy")).toBeUndefined();
    expect(plain.container.querySelector(".str-agents__reply-actions")).toBeNull();
    plain.unmount();

    const { container } = render(
      <AgentSessionView
        componentFactory={{ ReplyActions: AIReplyActionsView }}
        state={AgentSessionState.preview({ messages, reply: null })}
      />,
    );
    expect(byLabel(container, "Copy")).toBeDefined();
  });
});
