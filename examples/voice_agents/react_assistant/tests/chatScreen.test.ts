// @vitest-environment happy-dom
import type { SessionState, Turn } from "@stream-io/stream-agents";
import { act, createElement, StrictMode } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, describe, expect, it } from "vitest";

import { latestCallUITurn, useChatScreen, type ChatScreen, type ChatScreenDeps } from "../src/chatScreen";
import { offerOf, RESERVE_TABLE, reserveTable, type DiningTable } from "../src/reserveTable";
import { AGENT_ON_CALL, EARLIER, FakeChannel, type FakeSession, GUEST, router, settle, until, voiceCall } from "./fakes";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

/** The pages a test mounted, unmounted after it. */
const pages: Root[] = [];

afterEach(() => {
  for (const page of pages.splice(0)) act(() => page.unmount());
  // The one call every voice mode joins starts each test with nobody on it, never joined.
  voiceCall.state.remoteParticipants$.next([]);
  voiceCall.joins = 0;
  voiceCall.leaves = 0;
  voiceCall.held = undefined;
});

/** The screen `useChatScreen` makes in a mounted component, as the app's conversation pane does. */
function screenOf(sessionId: string | undefined, deps: ChatScreenDeps, onStarted: (sessionId: string) => void): ChatScreen {
  let screen: ChatScreen | undefined;
  function Pane() {
    screen = useChatScreen({ sessionId, deps, onStarted });
    return null;
  }
  const page = createRoot(document.createElement("div"));
  pages.push(page);
  act(() => page.render(createElement(Pane)));
  if (!screen) throw new Error("the pane made no screen");
  return screen;
}

const conversationOf = (screen: ChatScreen) => screen.state.state.getLatestValue();

describe("ChatScreen", () => {
  it("opens no session for a new conversation until the person writes", async () => {
    const { deps, asked, open } = router();
    const screen = screenOf(undefined, deps, () => undefined);
    open();
    await settle();
    expect(asked).toEqual([]);

    screen.draftChanged("Remind me");
    await settle();
    expect(asked).toEqual([undefined]);
  });

  it("deletes a new conversation's session the person left without sending", async () => {
    const { deps, sessions, open } = router();
    const screen = screenOf(undefined, deps, () => undefined);
    screen.draftChanged("Remind me");
    open();
    await until(() => conversationOf(screen).connection.kind === "ready");

    screen.leave();
    await until(() => sessions[0]!.deleted > 0);

    expect(sessions[0]?.deleted).toBe(1);
    expect(sessions[0]?.closed).toBe(0);
  });

  it("deletes a new conversation's session it was still opening when the person left", async () => {
    const { deps, sessions, open } = router();
    const screen = screenOf(undefined, deps, () => undefined);
    screen.draftChanged("Remind me");
    await settle();

    screen.leave();
    open();
    await until(() => sessions[0]?.deleted === 1);

    expect(sessions[0]?.closed).toBe(0);
  });

  it("asks nothing and leaves nothing behind when the person leaves before a new session is created", async () => {
    const { deps, sessions, open } = router();
    const started: string[] = [];
    const screen = screenOf(undefined, deps, (id) => started.push(id));
    screen.state.createResponse("Remind me to call mum at 6pm");
    await settle();

    screen.leave();
    open();
    await until(() => sessions[0]?.deleted === 1);
    await settle();

    // Never an empty conversation in the list: the question went nowhere, so its session goes too.
    expect(sessions[0]?.asked).toEqual([]);
    expect(started).toEqual([]);
  });

  it("shows a question at once and asks it once the session opens", async () => {
    const { deps, sessions, open } = router();
    const screen = screenOf(undefined, deps, () => undefined);

    screen.state.createResponse("What's on my calendar today?");
    const shown = conversationOf(screen).messages;
    expect(shown.map(({ text, isPending, role }) => ({ text, isPending, role }))).toEqual([
      { text: "What's on my calendar today?", isPending: true, role: "user" },
    ]);

    open();
    await until(() => sessions[0]?.asked.length === 1);
    // Under a request id the router stores the person's message by, so the channel's copy replaces it.
    expect(sessions[0]?.asked).toEqual([{ text: "What's on my calendar today?", options: { requestId: expect.any(String) } }]);
  });

  it("offers editing and regenerating in a kept conversation", async () => {
    const { deps, open } = router(new FakeChannel(EARLIER));
    const screen = screenOf("session-1", deps, () => undefined);
    open();
    await until(() => conversationOf(screen).connection.kind === "ready");

    const [question, reply] = conversationOf(screen).messages;
    expect(screen.state.canEdit(question!)).toBe(true);
    expect(screen.state.canRegenerate(reply!)).toBe(true);
  });

  it("offers neither editing nor regenerating in an incognito chat, which keeps nothing to branch from", async () => {
    const { deps, sessions, open } = router(new FakeChannel(), { incognito: true });
    const screen = screenOf(undefined, deps, () => undefined);
    open();
    screen.state.createResponse("Plan a weekend in Lisbon");
    await until(() => sessions[0]?.asked.length === 1);
    // An incognito conversation's messages are its socket's turns.
    sessions[0]!.state.partialNext({
      turns: [
        { id: "t1", speaker: "participant", text: "Plan a weekend in Lisbon", at: 0 },
        { id: "t2", speaker: "agent", text: "Here is a plan", done: true, at: 1 },
      ] as Turn[],
    });
    await until(() => conversationOf(screen).messages.some((message) => message.role === "assistant"));

    const { messages } = conversationOf(screen);
    const question = messages.find((message) => message.role === "user")!;
    const reply = messages.find((message) => message.role === "assistant")!;
    expect(screen.state.canEdit(question)).toBe(false);
    expect(screen.state.canRegenerate(reply)).toBe(false);
  });

  it("names a new conversation to the list once it is asked something, and keeps it on leaving", async () => {
    const { deps, sessions, open } = router();
    const started: string[] = [];
    const screen = screenOf(undefined, deps, (id) => started.push(id));
    open();

    screen.state.createResponse("Plan a weekend in Lisbon");
    await until(() => sessions[0]?.asked.length === 1);
    screen.leave();
    await until(() => sessions[0]!.detached > 0);

    expect(started).toEqual(["new-1"]);
    // Let go of, not ended: the conversation goes on for the person's other devices.
    expect(sessions[0]?.detached).toBe(1);
    expect(sessions[0]?.closed).toBe(0);
    await settle();
    expect(sessions[0]?.deleted).toBe(0);
  });

  it("ends an incognito chat's session on leaving, rather than keeping it for later", async () => {
    const { deps, sessions, open } = router(new FakeChannel(), { incognito: true });
    const screen = screenOf(undefined, deps, () => undefined);
    open();

    screen.state.createResponse("Plan a weekend in Lisbon");
    await until(() => sessions[0]?.asked.length === 1);
    screen.leave();
    await until(() => sessions[0]!.closed > 0);

    expect(sessions[0]?.detached).toBe(0);
    expect(sessions[0]?.deleted).toBe(0);
  });

  it("counts a new conversation talked to as used: it joins the list and is kept", async () => {
    const { deps, sessions, open } = router();
    const started: string[] = [];
    const screen = screenOf(undefined, deps, (id) => started.push(id));
    open();

    await screen.talk();
    expect(sessions[0]?.voiceStarted).toBe(true);
    expect(screen.get().isVoiceShown).toBe(true);

    screen.leave();
    await until(() => sessions[0]!.detached > 0);
    expect(started).toEqual(["new-1"]);
    expect(sessions[0]?.deleted).toBe(0);
    expect(sessions[0]?.voiceStarted).toBe(false);
  });

  it("keeps a new conversation talked to that was hung up before the call was joined", async () => {
    const { deps, sessions, open } = router();
    const started: string[] = [];
    const screen = screenOf(undefined, deps, (id) => started.push(id));
    voiceCall.held = new Promise<void>(() => undefined);
    open();

    const talking = screen.talk();
    await until(() => sessions[0]?.voiceStarted === true);
    screen.hangUp();
    await talking;

    screen.leave();
    await until(() => sessions[0]!.detached > 0);
    expect(started).toEqual(["new-1"]);
    expect(sessions[0]?.deleted).toBe(0);
  });

  it("says why voice mode could not start", async () => {
    const { deps, open } = router();
    const failing: ChatScreenDeps = { ...deps, open: async () => Promise.reject(new Error("the router is down")) };
    const screen = screenOf(undefined, failing, () => undefined);
    open();

    await screen.talk();

    expect(screen.get().isVoiceShown).toBe(true);
    const voice = screen.get().voice!.state.getLatestValue();
    expect(voice.phase.kind).toBe("failed");
    expect(voice.error?.failure.message).toContain("the router is down");
  });

  it("closes voice mode when the conversation ends under it", async () => {
    const { deps, sessions, open } = router();
    const screen = screenOf(undefined, deps, () => undefined);
    open();
    await screen.talk();
    expect(screen.get().isVoiceShown).toBe(true);

    sessions[0]!.state.partialNext({ connection: { kind: "disconnected", reason: "ended" } } as Partial<SessionState>);

    await until(() => !screen.get().isVoiceShown);
    expect(voiceCall.leaves).toBeGreaterThan(0);
  });

  it("closes voice mode when voice stops on another device, before the agent was seen on the call", async () => {
    const { deps, sessions, open } = router();
    const screen = screenOf(undefined, deps, () => undefined);
    open();
    await screen.talk();
    expect(screen.get().isVoiceShown).toBe(true);

    // The socket's joined with on_call false: the session stays connected, in writing.
    sessions[0]!.state.partialNext({ isOnCall: false });

    await until(() => !screen.get().isVoiceShown);
  });

  it("does not stop voice again when it stopped on another device, which could end a call started since", async () => {
    const { deps, sessions, open } = router();
    const screen = screenOf(undefined, deps, () => undefined);
    open();
    await screen.talk();

    sessions[0]!.state.partialNext({ isOnCall: false });
    await until(() => !screen.get().isVoiceShown);
    await until(() => voiceCall.leaves > 0);
    await settle();

    expect(sessions[0]!.voiceStops).toBe(0);
  });

  it("still stops voice when the person hangs up", async () => {
    const { deps, sessions, open } = router();
    const screen = screenOf(undefined, deps, () => undefined);
    open();
    await screen.talk();

    screen.hangUp();
    await until(() => sessions[0]!.voiceStops > 0);

    expect(sessions[0]!.voiceStops).toBe(1);
    expect(sessions[0]!.state.getLatestValue().isOnCall).toBe(false);
  });

  it("says why, with a retry, when the conversation ended as voice started", async () => {
    const { deps, sessions, open } = router();
    const screen = screenOf(undefined, deps, () => undefined);
    open();
    await screen.use();
    // The router ends the conversation as voice starts.
    const session = sessions[0]!;
    session.voice.start = async () => {
      session.voiceStarted = true;
      session.state.partialNext({ connection: { kind: "disconnected", reason: "ended" } } as Partial<SessionState>);
    };

    await screen.talk();

    expect(screen.get().isVoiceShown).toBe(true);
    expect(screen.get().voice!.state.getLatestValue().phase.kind).toBe("failed");
    expect(voiceCall.joins).toBe(0);
  });

  it("shows over the call only the UI the agent made on it, not the chat's from before", async () => {
    const { deps, sessions, open } = router();
    const screen = screenOf(undefined, deps, () => undefined);
    open();
    await screen.use();
    const session = sessions[0]!;
    const card = (id: string): Turn => ({
      id,
      speaker: "agent",
      text: "",
      ui: { format: "a2ui", status: "complete", content: "{}" },
      at: 0,
    });
    // A plan the chat wrote, with its card, before voice mode opened.
    session.state.partialNext({ turns: [card("chat-plan")] });
    const shown = () => latestCallUITurn(session.state.getLatestValue().turns, screen.get().turnsBeforeCall)?.id;
    expect(shown()).toBeUndefined();

    await screen.talk();
    expect(shown()).toBeUndefined();

    session.state.partialNext({ turns: [card("chat-plan"), card("call-card")] });
    expect(shown()).toBe("call-card");
  });

  it("closes voice mode when the agent leaves the call, which the session's socket does not say", async () => {
    const { deps, open } = router();
    const screen = screenOf(undefined, deps, () => undefined);
    open();
    voiceCall.state.remoteParticipants$.next([]);
    await screen.talk();
    voiceCall.state.remoteParticipants$.next([AGENT_ON_CALL]);
    expect(screen.get().isVoiceShown).toBe(true);

    voiceCall.state.remoteParticipants$.next([]);

    await until(() => !screen.get().isVoiceShown);
  });

  it("closes voice mode when the agent leaves the call though somebody else stays on it", async () => {
    const { deps, open } = router();
    const screen = screenOf(undefined, deps, () => undefined);
    open();
    voiceCall.state.remoteParticipants$.next([]);
    await screen.talk();
    voiceCall.state.remoteParticipants$.next([AGENT_ON_CALL, GUEST]);
    expect(screen.get().isVoiceShown).toBe(true);

    voiceCall.state.remoteParticipants$.next([GUEST]);

    await until(() => !screen.get().isVoiceShown);
  });

  it("keeps voice mode and the agent's call when somebody else comes and goes before the agent joins", async () => {
    const { deps, sessions, open } = router();
    const screen = screenOf(undefined, deps, () => undefined);
    open();
    voiceCall.state.remoteParticipants$.next([]);
    await screen.talk();

    voiceCall.state.remoteParticipants$.next([GUEST]);
    voiceCall.state.remoteParticipants$.next([]);
    await settle();

    expect(screen.get().isVoiceShown).toBe(true);
    expect(sessions[0]?.voiceStarted).toBe(true);
  });

  it("shows a listed conversation's messages before its socket is open", async () => {
    const { deps, sessions } = router(new FakeChannel(EARLIER));
    const screen = screenOf("session-1", deps, () => undefined);

    await until(() => conversationOf(screen).messages.length === 2);
    expect(conversationOf(screen).messages.map((message) => [message.id, message.role])).toEqual([
      ["q1", "user"],
      ["r1", "assistant"],
    ]);
    // Still carried on by the router: its socket waits for it.
    expect(conversationOf(screen).connection.kind).toBe("connecting");
    expect(sessions[0]?.state.getLatestValue().connection.kind).toBe("disconnected");
  });

  it("lets go of the conversation StrictMode's first mount opened, and opens it afresh for the second", async () => {
    const { deps, sessions, asked, open } = router(new FakeChannel(EARLIER));
    let screen: ChatScreen | undefined;
    function Pane() {
      screen = useChatScreen({ sessionId: "session-1", deps, onStarted: () => undefined });
      return null;
    }
    const page = createRoot(document.createElement("div"));
    pages.push(page);
    act(() => page.render(createElement(StrictMode, null, createElement(Pane))));
    open();

    await until(() => screen !== undefined && conversationOf(screen).connection.kind === "ready");
    await until(() => sessions[0]?.detached === 1);
    expect(asked).toEqual(["session-1", "session-1"]);
    expect(conversationOf(screen!).session).toBe(sessions[1]);
    expect(sessions[1]?.detached).toBe(0);
  });

  it("carries a listed conversation on without naming it to the list again", async () => {
    const { deps, asked, sessions, open } = router();
    const started: string[] = [];
    const screen = screenOf("session-1", deps, (id) => started.push(id));
    open();

    screen.state.createResponse("Make it three days");
    await until(() => sessions[0]?.asked.length === 1);

    expect(asked).toEqual(["session-1"]);
    expect(started).toEqual([]);
  });

  it("detaches a listed conversation on leaving, whether or not anything was asked", async () => {
    const { deps, sessions, open } = router(new FakeChannel(EARLIER));
    const screen = screenOf("session-1", deps, () => undefined);
    open();
    await until(() => conversationOf(screen).connection.kind === "ready");

    screen.leave();
    await until(() => sessions[0]!.detached > 0);

    expect(sessions[0]?.deleted).toBe(0);
    expect(sessions[0]?.closed).toBe(0);
  });

  it("says why a conversation could not be opened, and opens it on Try again", async () => {
    const { deps, sessions, open } = router();
    let refuse = true;
    const flaky: ChatScreenDeps = {
      ...deps,
      open: async (sessionId) => (refuse ? Promise.reject(new Error("the router is down")) : deps.open(sessionId)),
    };
    const screen = screenOf("session-1", flaky, () => undefined);
    open();

    await until(() => conversationOf(screen).connection.kind === "failed");
    const { connection } = conversationOf(screen);
    expect(connection.kind === "failed" && connection.message).toContain("the router is down");

    refuse = false;
    screen.state.retry();
    await until(() => conversationOf(screen).connection.kind === "ready");
    expect(sessions).toHaveLength(1);
  });

  it("asks nothing more of the router once the screen is left", async () => {
    const { deps, asked, open } = router();
    const screen = screenOf(undefined, deps, () => undefined);
    open();
    screen.leave();

    screen.state.createResponse("Anyone there?");
    await settle();

    expect(asked).toEqual([]);
    expect(conversationOf(screen).messages).toEqual([]);
  });
});


describe("a card's own tool", () => {
  const tables: DiningTable[] = [
    { id: "T1", zone: "Terrace", seats: 2, available: false },
    { id: "T4", zone: "Terrace", seats: 4, available: true },
  ];

  /** A carried-on conversation whose session is open. */
  async function opened() {
    const { deps, sessions, open } = router();
    const screen = screenOf("session-1", deps, () => undefined);
    open();
    await until(() => conversationOf(screen).connection.kind === "ready");
    return { screen, session: sessions[0]! };
  }

  it("is given to the session once, however often its card shows", async () => {
    const { screen, session } = await opened();
    const tool = () => reserveTable(tables, "Alex", (made) => screen.reserved(made));

    await screen.bring(RESERVE_TABLE, offerOf(tables), tool());
    await screen.bring(RESERVE_TABLE, offerOf(tables), tool());

    expect([...session.added.keys()]).toEqual([RESERVE_TABLE]);
    expect(screen.get().failure).toBeUndefined();
  });

  it("is given once the socket of a conversation carried on is open, not before", async () => {
    const { deps, sessions, open } = router(new FakeChannel(EARLIER));
    const screen = screenOf("session-1", deps, () => undefined);
    await until(() => screen.get().session !== undefined);

    const bringing = screen.bring(RESERVE_TABLE, offerOf(tables), reserveTable(tables, "Alex", () => undefined));
    await settle();
    expect(sessions[0]!.added.size).toBe(0);

    open();
    await bringing;
    expect([...sessions[0]!.added.keys()]).toEqual([RESERVE_TABLE]);
  });

  it("can be given again once the router refused it, and says why it was refused", async () => {
    const { screen, session } = await opened();
    const tool = () => reserveTable(tables, "Alex", (made) => screen.reserved(made));
    session.refuseNext = "a tool by that name is the agent's own";

    await screen.bring(RESERVE_TABLE, offerOf(tables), tool());
    expect(screen.get().failure).toContain("the agent's own");
    expect(session.added.size).toBe(0);

    await screen.bring(RESERVE_TABLE, offerOf(tables), tool());
    expect([...session.added.keys()]).toEqual([RESERVE_TABLE]);
  });

  it("keeps the booking it made and is taken back from the session", async () => {
    const { screen, session } = await opened();
    await screen.bring(RESERVE_TABLE, offerOf(tables), reserveTable(tables, "Alex", (made) => screen.reserved(made)));

    const tools = session.added.get(RESERVE_TABLE)!;
    await tools.call(
      RESERVE_TABLE,
      JSON.stringify({ table_id: "T4", when: "tonight at 8pm", summary: "Terrace, for 4, tonight at 8pm" }),
      new AbortController().signal,
    );
    await until(() => session.added.size === 0);

    expect(screen.get().reservations.map((each) => each.table.id)).toEqual(["T4"]);
    expect(screen.get().reservations[0]?.when).toBe("tonight at 8pm");
    expect(screen.get().failure).toBeUndefined();
  });

  /** Books `table` with whichever tool the session has now, as the agent would. */
  async function book(session: FakeSession, table: string) {
    await session.added.get(RESERVE_TABLE)!.call(
      RESERVE_TABLE,
      JSON.stringify({ table_id: table, when: "tonight at 8pm", summary: `${table}, tonight at 8pm` }),
      new AbortController().signal,
    );
    await until(() => !session.added.has(RESERVE_TABLE));
  }

  const courtyard: DiningTable[] = [
    { id: "C1", zone: "Courtyard", seats: 6, available: true },
    { id: "C2", zone: "Courtyard", seats: 2, available: false },
  ];

  it("is taken over by a second card, for that card's tables", async () => {
    const { screen, session } = await opened();
    await screen.bring(RESERVE_TABLE, offerOf(tables), reserveTable(tables, "Alex", (made) => screen.reserved(made)));

    await screen.bring(RESERVE_TABLE, offerOf(courtyard), reserveTable(courtyard, "Alex", (made) => screen.reserved(made)));
    await book(session, "C1");

    expect(screen.get().failure).toBeUndefined();
    expect(screen.get().reservations.map((each) => each.table.id)).toEqual(["C1"]);
  });

  it("is taken over by the same tables once others are free", async () => {
    const { screen, session } = await opened();
    const freed = tables.map((each) => ({ ...each, available: true }));
    await screen.bring(RESERVE_TABLE, offerOf(tables), reserveTable(tables, "Alex", (made) => screen.reserved(made)));

    await screen.bring(RESERVE_TABLE, offerOf(freed), reserveTable(freed, "Alex", (made) => screen.reserved(made)));
    await book(session, "T1");

    expect(screen.get().reservations.map((each) => each.table.id)).toEqual(["T1"]);
  });

  it("keeps each card's booking when a later card books too", async () => {
    const { screen, session } = await opened();
    await screen.bring(RESERVE_TABLE, offerOf(tables), reserveTable(tables, "Alex", (made) => screen.reserved(made)));
    await book(session, "T4");

    await screen.bring(RESERVE_TABLE, offerOf(courtyard), reserveTable(courtyard, "Alex", (made) => screen.reserved(made)));
    await book(session, "C1");

    expect(screen.get().reservations.map((each) => each.tables)).toEqual([["T1", "T4"], ["C1", "C2"]]);
    expect(session.added.size).toBe(0);
    expect(screen.get().failure).toBeUndefined();
  });

  it("is not given before the conversation has a session", async () => {
    const { deps, asked } = router();
    const screen = screenOf(undefined, deps, () => undefined);

    await screen.bring(RESERVE_TABLE, offerOf(tables), reserveTable(tables, "Alex", () => undefined));

    expect(screen.get().failure).toBeUndefined();
    expect(screen.get().session).toBeUndefined();
    expect(asked).toEqual([]);
  });
});
