// @vitest-environment happy-dom
import { StateStore } from "@stream-io/state-store";
import type { AgentHandle, Schemas, Session, SessionState, Tools, Turn } from "@stream-io/stream-agents";
import type { VoiceSession } from "@stream-io/stream-agents/video";
import { act, createElement } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, describe, expect, it } from "vitest";

import { latestCallUITurn, THINK_HARDER_ID, useChatScreen, type ChatScreen, type ChatScreenDeps } from "../src/chatScreen";
import { offerOf, RESERVE_TABLE, reserveTable, type DiningTable } from "../src/reserveTable";

type Message = { id: string; text: string; custom: Record<string, unknown> };

/** A stream-chat 10 channel: its messages are its paginator's. */
class FakeChannel {
  readonly messagePaginator = {
    pageSize: 0,
    state: new StateStore<{ items: Message[] | undefined; hasMoreTail: boolean }>({ items: undefined, hasMoreTail: false }),
    get hasMoreTail() {
      return this.state.getLatestValue().hasMoreTail;
    },
    toTail: async () => undefined,
  };

  constructor(private readonly latest: Message[] = []) {}

  on() {
    return { unsubscribe: () => undefined };
  }
  activate() {
    return () => undefined;
  }
  async watch() {
    this.messagePaginator.state.next({ items: [...this.latest], hasMoreTail: false });
    return this;
  }
}

/** A session on the router, recording what it was asked and how it was let go. */
class FakeSession {
  /** The channel the conversation is kept in, which an incognito session has none of. */
  conversationId = "agent:kept";
  closed = 0;
  detached = 0;
  deleted = 0;
  voiceStarted = false;
  /** How many times voice was asked to stop. */
  voiceStops = 0;
  readonly asked: { text: string; options: Record<string, unknown> }[] = [];
  /** What a session publishes, here as it is when nothing has happened yet. */
  readonly state = new StateStore<SessionState>({
    // `user_id` is who the agent joins the call as: the router's own name for it, by default.
    session: { id: "s", agent_id: "juno", user_id: "vision-agent", call_id: "" } as Schemas["Session"],
    connection: { kind: "connected" },
    turns: [],
    toolCalls: new Map(),
    approvals: [],
    activity: { kind: "idle", skills: [] },
    failure: undefined,
    isOnCall: false,
    speech: undefined,
    isAwaitingSpeech: false,
  });
  readonly responses = {
    create: async (text: string, options: Record<string, unknown> = {}) => {
      this.asked.push({ text, options });
      return {};
    },
  };
  readonly voice = {
    // As the session's own does: the router's answer says the agent is on the call, or not.
    start: async () => {
      this.voiceStarted = true;
      this.state.partialNext({ isOnCall: true });
    },
    stop: async () => {
      this.voiceStops += 1;
      this.voiceStarted = false;
      this.state.partialNext({ isOnCall: false });
    },
  };
  /** The tools given to the session since it opened, by name, as the router holds them. */
  readonly added = new Map<string, Tools>();
  /** Why the router refuses the next tools given, once. */
  refuseNext: string | undefined;

  async addTools(tools: Tools) {
    const refused = this.refuseNext;
    this.refuseNext = undefined;
    if (refused) throw new Error(refused);
    const names = tools.declared().map(({ name }) => name);
    if (names.some((name) => this.added.has(name))) throw new Error("409: the session has a tool by that name");
    for (const name of names) this.added.set(name, tools);
  }
  async removeTool(name: string) {
    if (!this.added.delete(name)) throw new Error(`404: no tool named ${name}`);
  }

  constructor(
    readonly id: string,
    private readonly channel: FakeChannel,
  ) {}

  async chat() {
    return { client: {}, channel: this.channel };
  }
  interrupt() {}
  decide() {}
  asks() {
    return false;
  }
  prunes() {
    return () => undefined;
  }
  declineLogin() {}
  async close() {
    this.closed += 1;
  }
  async detach() {
    this.detached += 1;
  }
  async delete() {
    this.deleted += 1;
  }
}

/**
 * A router whose sessions open when the test says (`open()`), each on `channel`, beside Stream,
 * which hands back the conversation's channel at once.
 */
/** Who else is on a call, as the Video SDK's call state says: told at once, then of each change. */
class Participants {
  private readonly listeners = new Set<(value: { userId: string }[]) => void>();
  constructor(private value: { userId: string }[] = []) {}
  subscribe(listener: (value: { userId: string }[]) => void) {
    this.listeners.add(listener);
    listener(this.value);
    return { unsubscribe: () => void this.listeners.delete(listener) };
  }
  next(value: { userId: string }[]) {
    this.value = value;
    for (const listener of [...this.listeners]) listener(value);
  }
}

/** The agent on the call, as the session's `user_id` names it. */
const AGENT_ON_CALL = { userId: "vision-agent" };
/** Somebody else on the call. */
const GUEST = { userId: "guest" };

/** The call voice mode joins, whose other participants are the agent and whoever else came. */
const voiceCall = { state: { remoteParticipants$: new Participants() } };

function router(channel = new FakeChannel()) {
  const sessions: FakeSession[] = [];
  const asked: (string | undefined)[] = [];
  let release: () => void = () => undefined;
  const opened = new Promise<void>((resolve) => (release = resolve));
  const deps: ChatScreenDeps = {
    open: async (sessionId) => {
      asked.push(sessionId);
      await opened;
      const session = new FakeSession(sessionId ?? `new-${sessions.length + 1}`, channel);
      sessions.push(session);
      return session as unknown as Session;
    },
    channel: async () => channel,
    approver: () => ({ userId: "juno-owner", clientId: "test", decide: async () => undefined }),
    voiceOf: () =>
      ({
        join: async () => undefined,
        leave: async () => undefined,
        state: new StateStore<{ call: unknown }>({ call: voiceCall }),
      }) as unknown as VoiceSession,
  };
  return { deps, sessions, asked, open: () => release() };
}

const settle = () => new Promise((resolve) => setTimeout(resolve, 0));

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

/** The pages a test mounted, unmounted after it. */
const pages: Root[] = [];

afterEach(() => {
  for (const page of pages.splice(0)) act(() => page.unmount());
});

/** The screen `useChatScreen` makes in a mounted component, as the app's conversation pane does. */
function screenOf(
  sessionId: string | undefined,
  deps: ChatScreenDeps,
  onStarted: (sessionId: string) => void,
  conversationId?: string,
): ChatScreen {
  let screen: ChatScreen | undefined;
  const agent = { name: "juno" } as AgentHandle;
  function Pane() {
    screen = useChatScreen({ agent, sessionId, deps, onStarted, conversationId });
    return null;
  }
  const page = createRoot(document.createElement("div"));
  pages.push(page);
  act(() => page.render(createElement(Pane)));
  if (!screen) throw new Error("the pane made no screen");
  return screen;
}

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
    await settle();

    screen.leave();
    await settle();

    expect(sessions[0]?.deleted).toBe(1);
    expect(sessions[0]?.closed).toBe(0);
    expect(screen.chat.isClosed).toBe(true);
  });

  it("shows a question at once and asks it under the id it shows with", async () => {
    const { deps, sessions, open } = router();
    const screen = screenOf(undefined, deps, () => undefined);

    screen.conversation.send({ text: "What's on my calendar today?" });
    const pending = screen.conversation.state.getLatestValue().pendingMessage;
    expect(pending?.text).toBe("What's on my calendar today?");

    open();
    await settle();
    // The router stores the person's message under the request id, so Stream's copy replaces it.
    expect(sessions[0]?.asked).toEqual([{ text: "What's on my calendar today?", options: { requestId: pending?.id } }]);
  });

  it("asks with more time to reason when Think harder is picked", async () => {
    const { deps, sessions, open } = router();
    const screen = screenOf(undefined, deps, () => undefined);
    open();

    screen.conversation.send({ text: "Plan a weekend in Lisbon", chatOption: { id: THINK_HARDER_ID, title: "Think harder" } });
    await settle();

    expect(sessions[0]?.asked[0]?.options.reasoningEffort).toBe("high");
  });

  it("sends what the person did in a reply's UI as the question's UI action", async () => {
    const { deps, sessions, open } = router();
    const screen = screenOf(undefined, deps, () => undefined);
    open();
    const uiAction = { message_id: "r1", format: "a2ui", name: "pick", payload: { day: 2 } };

    screen.conversation.send({ text: "Day 2", custom: { uiAction } });
    await settle();

    expect(sessions[0]?.asked[0]?.options.uiAction).toEqual(uiAction);
  });

  it("offers editing and regenerating, which the transport branches", () => {
    const { deps } = router();
    const screen = screenOf(undefined, deps, () => undefined);

    expect(screen.conversation.actions).toMatchObject({ edit: true, regenerate: true, rate: true });
  });

  it("offers neither editing nor regenerating in an incognito chat, which keeps nothing to branch from", () => {
    const { deps } = router();
    const screen = screenOf(undefined, { ...deps, incognito: true }, () => undefined);

    expect(screen.conversation.actions).toMatchObject({ edit: false, regenerate: false, rate: true });
  });

  it("names a new conversation to the list once it is asked something, and keeps it on leaving", async () => {
    const { deps, sessions, open } = router();
    const started: string[] = [];
    const screen = screenOf(undefined, deps, (id) => started.push(id));
    open();

    screen.conversation.send({ text: "Plan a weekend in Lisbon" });
    await settle();
    screen.leave();
    await settle();

    expect(started).toEqual(["new-1"]);
    // Let go of, not ended: the conversation goes on for the person's other devices.
    expect(sessions[0]?.detached).toBe(1);
    expect(sessions[0]?.closed).toBe(0);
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
    await settle();
    expect(started).toEqual(["new-1"]);
    expect(sessions[0]?.deleted).toBe(0);
    expect(sessions[0]?.voiceStarted).toBe(false);
  });

  it("closes voice mode when the conversation ends under it", async () => {
    const { deps, sessions, open } = router();
    const screen = screenOf(undefined, deps, () => undefined);
    open();
    await screen.talk();
    expect(screen.get().isVoiceShown).toBe(true);

    sessions[0]!.state.partialNext({ connection: { kind: "disconnected", reason: "ended" } });

    expect(screen.get().isVoiceShown).toBe(false);
  });

  it("closes voice mode when voice stops on another device, before the agent was seen on the call", async () => {
    const { deps, sessions, open } = router();
    const screen = screenOf(undefined, deps, () => undefined);
    open();
    await screen.talk();
    expect(screen.get().isVoiceShown).toBe(true);

    // The socket's joined with on_call false: the session stays connected, in writing.
    sessions[0]!.state.partialNext({ isOnCall: false });

    expect(screen.get().isVoiceShown).toBe(false);
  });

  it("does not stop voice again when it stopped on another device, which could end a call started since", async () => {
    const { deps, sessions, open } = router();
    const screen = screenOf(undefined, deps, () => undefined);
    open();
    await screen.talk();

    sessions[0]!.state.partialNext({ isOnCall: false });
    await new Promise((resolve) => setTimeout(resolve, 0));

    expect(screen.get().isVoiceShown).toBe(false);
    expect(sessions[0]!.voiceStops).toBe(0);
  });

  it("still stops voice when the person hangs up", async () => {
    const { deps, sessions, open } = router();
    const screen = screenOf(undefined, deps, () => undefined);
    open();
    await screen.talk();

    screen.hangUp();
    await new Promise((resolve) => setTimeout(resolve, 0));

    expect(sessions[0]!.voiceStops).toBe(1);
    expect(sessions[0]!.state.getLatestValue().isOnCall).toBe(false);
  });

  it("closes voice mode at once when the conversation ended as voice started", async () => {
    const { deps, sessions, open } = router();
    const screen = screenOf(undefined, deps, () => undefined);
    open();
    await screen.chat.prepare();
    // The router ends the conversation as voice starts.
    const session = sessions[0]!;
    session.voice.start = async () => {
      session.voiceStarted = true;
      session.state.partialNext({ connection: { kind: "disconnected", reason: "ended" } });
    };

    await screen.talk();

    expect(screen.get().isVoiceShown).toBe(false);
  });

  it("shows over the call only the UI the agent made on it, not the chat's from before", async () => {
    const { deps, sessions, open } = router();
    const screen = screenOf(undefined, deps, () => undefined);
    open();
    await screen.chat.prepare();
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

    expect(screen.get().isVoiceShown).toBe(false);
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

    expect(screen.get().isVoiceShown).toBe(false);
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

  it("shows a listed conversation's messages before its session is open", async () => {
    const earlier: Message[] = [
      { id: "q1", text: "Plan a weekend in Lisbon", custom: {} },
      { id: "r1", text: "Here is a plan", custom: { ai_generated: true } },
    ];
    const { deps, sessions } = router(new FakeChannel(earlier));
    const screen = screenOf("session-1", deps, () => undefined, "agent:session-1");
    expect(screen.chat.state.getLatestValue().isLoaded).toBe(false);

    await settle();
    expect(sessions).toEqual([]);
    expect(screen.chat.state.getLatestValue().isLoaded).toBe(true);
    expect(screen.conversation.state.getLatestValue().messages.map((message) => message.id)).toEqual(["q1", "r1"]);
  });

  it("carries a listed conversation on without naming it to the list again", async () => {
    const { deps, asked, open } = router();
    const started: string[] = [];
    const screen = screenOf("session-1", deps, (id) => started.push(id));
    open();

    screen.conversation.send({ text: "Make it three days" });
    await settle();

    expect(asked).toEqual(["session-1"]);
    expect(started).toEqual([]);
  });

  it("says why a conversation could not be opened", async () => {
    const { deps } = router();
    const failing: ChatScreenDeps = { ...deps, open: async () => Promise.reject(new Error("the router is down")) };
    const screen = screenOf("session-1", failing, () => undefined);

    await settle();
    expect(screen.get().failure).toContain("the router is down");
  });

  it("says why the session would not open once, and not after a question opened one", async () => {
    const { deps, sessions, open } = router();
    let refuse = true;
    const flaky: ChatScreenDeps = {
      ...deps,
      open: async (sessionId) => (refuse ? Promise.reject(new Error("the router refused the socket")) : deps.open(sessionId)),
    };
    const screen = screenOf(undefined, flaky, () => undefined);
    open();

    screen.draftChanged("Remind me");
    await settle();
    expect(screen.get().failure).toContain("refused the socket");

    // The question says why it failed, with Try again: the screen does not say it a second time.
    screen.conversation.send({ text: "Remind me to call mum" });
    await settle();
    await settle();
    expect(screen.conversation.state.getLatestValue().error?.message).toContain("refused the socket");
    expect(screen.get().failure).toBeUndefined();

    refuse = false;
    screen.conversation.retry();
    await settle();
    await settle();

    expect(sessions).toHaveLength(1);
    expect(screen.conversation.state.getLatestValue().error).toBeUndefined();
    expect(screen.get().failure).toBeUndefined();
  });

  it("lets go of why the session would not open once one does", async () => {
    const { deps, open } = router();
    let refuse = true;
    const flaky: ChatScreenDeps = {
      ...deps,
      open: async (sessionId) => (refuse ? Promise.reject(new Error("the router refused the socket")) : deps.open(sessionId)),
    };
    const screen = screenOf(undefined, flaky, () => undefined);
    open();

    screen.draftChanged("Remind me");
    await settle();
    expect(screen.get().failure).toContain("refused the socket");

    refuse = false;
    screen.draftChanged("Remind me to");
    await settle();
    await settle();

    expect(screen.get().session).toBeDefined();
    expect(screen.get().failure).toBeUndefined();
  });

  it("asks nothing more of the router once the screen is left", async () => {
    const { deps, asked, open } = router();
    const screen = screenOf(undefined, deps, () => undefined);
    open();
    screen.leave();

    screen.conversation.send({ text: "Anyone there?" });
    await settle();

    expect(screen.chat.isClosed).toBe(true);
    expect(asked).toEqual([]);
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
    await settle();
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
    await settle();

    expect(screen.get().reservations.map((each) => each.table.id)).toEqual(["T4"]);
    expect(screen.get().reservations[0]?.when).toBe("tonight at 8pm");
    expect(session.added.size).toBe(0);
    expect(screen.get().failure).toBeUndefined();
  });

  /** Books `table` with whichever tool the session has now, as the agent would. */
  async function book(session: FakeSession, table: string) {
    await session.added.get(RESERVE_TABLE)!.call(
      RESERVE_TABLE,
      JSON.stringify({ table_id: table, when: "tonight at 8pm", summary: `${table}, tonight at 8pm` }),
      new AbortController().signal,
    );
    await settle();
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
    const { deps } = router();
    const screen = screenOf(undefined, deps, () => undefined);

    await screen.bring(RESERVE_TABLE, offerOf(tables), reserveTable(tables, "Alex", () => undefined));

    expect(screen.get().failure).toBeUndefined();
    expect(screen.get().session).toBeUndefined();
  });
});
