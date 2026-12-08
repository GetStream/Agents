import { afterEach, describe, expect, it, vi } from "vitest";

import { AIPendingMessageTracker } from "../src/session/entries.js";
import { question, reply } from "./fixtures.js";

/** The person's question on its way, as the session shows it last. */
const onItsWay = (text: string) => ({ ...question("__pending_user_message__", text), isPending: true });

/** What `tracker` keeps of the person's messages for the questions it follows. */
const kept = (tracker: AIPendingMessageTracker) => (tracker as unknown as { seen: Map<string, Set<string>> }).seen;

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("AIPendingMessageTracker", () => {
  it("keys a question on its way on a page with no crypto.randomUUID, as one served over plain HTTP", () => {
    vi.stubGlobal("crypto", {});
    const tracker = new AIPendingMessageTracker();

    const { pending } = tracker.split([question("q0", "Hi"), onItsWay("Where is my order?")]);

    expect(pending?.id).toMatch(/^pending-/);
    expect(tracker.split([question("q0", "Hi"), onItsWay("Where is my order?")]).pending?.id).toBe(pending?.id);
    expect(tracker.split([onItsWay("And my refund?")]).pending?.id).not.toBe(pending?.id);
  });

  it("keeps what a question has seen only until its copy arrives, however many are asked", () => {
    const tracker = new AIPendingMessageTracker();
    const conversation = [question("q0", "Hi"), reply("r0", "Hello")];
    for (let turn = 1; turn <= 20; turn++) {
      const asking = tracker.split([...conversation, onItsWay(`Question ${turn}`)]);
      tracker.entries(asking.messages, asking.pending);
      expect(kept(tracker).size).toBe(1);

      conversation.push(question(`q${turn}`, `Question ${turn}`), reply(`r${turn}`, "Answer"));
      const answered = tracker.split(conversation);
      const entries = tracker.entries(answered.messages, answered.pending);
      expect(entries.find((entry) => entry.message?.id === `q${turn}`)?.id).toBe(asking.pending?.id);
    }
    expect(kept(tracker).size).toBe(0);
  });
});
