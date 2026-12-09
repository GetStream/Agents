import type { AgentHandle } from "@stream-io/stream-agents";
import { AgentSessionState, type AgentSessionStateOptions } from "@stream-io/stream-agents/chat";
import { StrictMode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { useAgentSessionState } from "../src/index.js";
import { render } from "./render.js";

/** A handle for the agent `name`, new on each call, as `client.agent(name)` makes one. */
const agent = (name: string) => ({ name }) as unknown as AgentHandle;

/** Records each conversation the hook makes, what it was made with, and whether it was closed. */
function recording() {
  const made: { state: AgentSessionState; agent: string; options: AgentSessionStateOptions; closed: boolean }[] = [];
  vi.spyOn(AgentSessionState, "create").mockImplementation((handle, options = {}) => {
    const state = AgentSessionState.preview();
    const entry = { state, agent: (handle as AgentHandle).name, options, closed: false };
    vi.spyOn(state, "close").mockImplementation(async () => {
      entry.closed = true;
    });
    made.push(entry);
    return state;
  });
  const open = () => made.filter(({ closed }) => !closed);
  return { made, open };
}

/** What the hook gave on the latest render. */
let shown: AgentSessionState | undefined;
function Conversation({ name, options }: { name: string | undefined; options?: AgentSessionStateOptions }) {
  shown = useAgentSessionState(name === undefined ? undefined : agent(name), options);
  return null;
}

afterEach(() => {
  vi.restoreAllMocks();
  shown = undefined;
});

describe("useAgentSessionState", () => {
  it("makes the conversation once mounted and closes it when the component goes", () => {
    const { made, open } = recording();
    const { unmount } = render(<Conversation name="support" options={{ sessionId: "sess_1", closeOnDispose: false }} />);

    expect(made.map(({ agent, options }) => [agent, options])).toEqual([["support", { sessionId: "sess_1", closeOnDispose: false }]]);
    expect(shown).toBe(made[0]?.state);

    unmount();
    expect(open()).toEqual([]);
  });

  it("leaves one conversation open under Strict Mode, which runs its effect twice", () => {
    const { made, open } = recording();
    const { unmount } = render(
      <StrictMode>
        <Conversation name="support" />
      </StrictMode>,
    );

    expect(made).toHaveLength(2);
    expect(open().map(({ state }) => state)).toEqual([shown]);

    unmount();
    expect(open()).toEqual([]);
  });

  it("keeps the conversation over renders that make a new handle for the same agent", () => {
    const { made } = recording();
    const { rerender } = render(<Conversation name="support" options={{}} />);

    rerender(<Conversation name="support" options={{}} />);
    rerender(<Conversation name="support" options={{ closeOnDispose: false }} />);

    expect(made).toHaveLength(1);
    expect(shown).toBe(made[0]?.state);
  });

  it("starts another conversation, closing the one before, for another agent or session", () => {
    const { made, open } = recording();
    const { rerender } = render(<Conversation name="support" />);

    rerender(<Conversation name="sales" />);
    expect(made.map(({ agent, closed }) => [agent, closed])).toEqual([
      ["support", true],
      ["sales", false],
    ]);
    expect(shown).toBe(made[1]?.state);

    rerender(<Conversation name="sales" options={{ sessionId: "sess_2" }} />);
    expect(made).toHaveLength(3);
    expect(open().map(({ options }) => options.sessionId)).toEqual(["sess_2"]);
    expect(shown).toBe(made[2]?.state);
  });

  it("makes nothing while there is no agent, and closes the conversation once there is none again", () => {
    const { made, open } = recording();
    const { rerender } = render(<Conversation name={undefined} />);
    expect([made.length, shown]).toEqual([0, undefined]);

    rerender(<Conversation name="support" />);
    expect(shown).toBe(made[0]?.state);

    rerender(<Conversation name={undefined} />);
    expect([open().length, shown]).toEqual([0, undefined]);
  });
});
