import { AIPendingMessageTracker, turnsOf } from "../src/session/entries";
import { pending, reply, user } from "./list";

// The rows a tracker shows for the conversation as the state has it, the question on its way last.
const entriesOf = (tracker: AIPendingMessageTracker, all: Parameters<AIPendingMessageTracker["split"]>[0]) => {
  const { messages, pending: onItsWay } = tracker.split(all);
  return tracker.entries(messages, onItsWay);
};

describe("AIPendingMessageTracker", () => {
  it("groups the rows into turns, each starting with a question, and marks only the last reply latest", () => {
    const entries = entriesOf(new AIPendingMessageTracker(), [
      reply("a0", "Hi, I am your assistant."),
      user("u1", "What time is it?"),
      reply("a1", "It is noon."),
      user("u2", "And the weather?"),
      reply("a2", "Sunny."),
    ]);
    const turns = turnsOf(entries);
    // A turn that lost its question, or a reply read as starting one, fails here.
    expect(turns.map((turn) => turn.entries.map((entry) => entry.id))).toEqual([["a0"], ["u1", "a1"], ["u2", "a2"]]);
    expect(entries.filter((entry) => entry.isLatestReply).map((entry) => entry.id)).toEqual(["a2"]);
  });

  it("keeps a turn that starts with a reply when older messages load above it", () => {
    const starts = new Set<string>();
    const tracker = new AIPendingMessageTracker();
    const page = [reply("a1", "It is noon."), user("u2", "And the weather?"), reply("a2", "Sunny.")];
    expect(turnsOf(entriesOf(tracker, page), starts).map((turn) => turn.id)).toEqual(["a1", "u2"]);

    // The reply that opened the first page keeps its turn, and so the key the list knows it by.
    const older = [user("u1", "What time is it?"), ...page];
    expect(turnsOf(entriesOf(tracker, older), starts).map((turn) => turn.id)).toEqual(["u1", "a1", "u2"]);
  });

  it("shows the question on its way under one id while it says the same, and a new id for a new one", () => {
    const tracker = new AIPendingMessageTracker();
    const history = [user("u1", "Hello"), reply("a1", "Hi!")];
    const first = entriesOf(tracker, [...history, pending("p", "Plan my day")]);
    const again = entriesOf(tracker, [...history, pending("p", "Plan my day")]);
    // A row keyed anew on every update would mount again each time the state changes.
    expect(again.at(-1)?.id).toBe(first.at(-1)?.id);
    expect(first.at(-1)?.pending?.text).toBe("Plan my day");

    entriesOf(tracker, history);
    const next = entriesOf(tracker, [...history, pending("p", "Plan my week")]);
    expect(next.at(-1)?.id).not.toBe(first.at(-1)?.id);
  });

  it("hands the question's row to its copy, which arrives in the update that stops showing it", () => {
    const tracker = new AIPendingMessageTracker();
    const history = [user("u1", "Hello"), reply("a1", "Hi!")];
    entriesOf(tracker, history);
    const onItsWay = entriesOf(tracker, [...history, pending("p", "Plan my day")]).at(-1)?.id;

    // The channel's copy has an id of its own: it takes over the row, under the row's key.
    const entries = entriesOf(tracker, [...history, user("stream-u2", "Plan my day")]);
    expect(entries.map((entry) => entry.id)).toEqual(["u1", "a1", onItsWay]);
    expect(entries.at(-1)?.message?.id).toBe("stream-u2");
    expect(entries.filter((entry) => entry.pending)).toHaveLength(0);
  });

  it("finds the copy in a page reloaded with as many messages, the newest one the copy", () => {
    const tracker = new AIPendingMessageTracker();
    entriesOf(tracker, [user("u1", "Hello"), reply("a1", "Hi!")]);
    const onItsWay = entriesOf(tracker, [user("u1", "Hello"), reply("a1", "Hi!"), pending("p", "Plan my day")]).at(-1)?.id;

    // A reconnect reloads the latest page: as many messages, the first one gone.
    const entries = entriesOf(tracker, [reply("a1", "Hi!"), user("stream-u2", "Plan my day")]);
    expect(entries.map((entry) => entry.id)).toEqual(["a1", onItsWay]);
  });

  it("takes no older question for the copy, though it says the same", () => {
    const tracker = new AIPendingMessageTracker();
    const entries = entriesOf(tracker, [user("m-1", "Draft"), pending("p", "Draft")]);
    expect(entries).toHaveLength(2);
    expect(entries[1]?.pending?.text).toBe("Draft");

    // Read as the copy, the earlier question would take the row and one "Draft" would go.
    const copied = entriesOf(tracker, [user("m-1", "Draft"), user("m-2", "Draft")]);
    expect(copied.map((entry) => entry.message?.id)).toEqual(["m-1", "m-2"]);
    expect(copied[1]?.id).toBe(entries[1]?.id);
  });

  it("takes no question from before it mounted for the copy of one already on its way", () => {
    const entries = entriesOf(new AIPendingMessageTracker(), [
      user("u1", "Hello"),
      reply("a1", "Hi!"),
      user("u2", "Plan my day"),
      pending("p", "Plan my week"),
    ]);
    expect(entries.map((entry) => entry.message?.id ?? "on its way")).toEqual(["u1", "a1", "u2", "on its way"]);
  });

  it("leaves out a reply with nothing to show yet, but keeps a version with nothing in it for its switcher", () => {
    const tracker = new AIPendingMessageTracker();
    const writing = entriesOf(tracker, [user("u1", "Hi"), reply("a1", "", { isGenerating: true })]);
    expect(writing.map((entry) => entry.id)).toEqual(["u1"]);

    // A version the agent couldn't write is the only way back to the others: it stays.
    const versions = entriesOf(tracker, [user("u1", "Hi"), reply("a1", "", { branch: { count: 2, index: 1, of: "reply" } })]);
    expect(versions.map((entry) => entry.id)).toEqual(["u1", "a1"]);
  });
});
