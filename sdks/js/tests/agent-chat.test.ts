import assert from "node:assert/strict";
import { afterEach, beforeEach, describe, it } from "node:test";

import { StateStore } from "@stream-io/state-store";

import {
  AgentChat,
  agentChatTransport,
  type AgentChatState,
  type AgentTransportActivity,
  type AgentTransportFeed,
  type AgentTransportRequest,
} from "../src/chat.js";
import {
  Client,
  RouterError,
  Session,
  type Schemas,
  type SessionState,
  Tools,
  type CreateResponseOptions,
  type ToolDecision,
} from "../src/index.js";
import { messageField } from "../src/message-field.js";
import { captureLogs, messages, quiet } from "./logs.js";
import { TestRouter } from "./router.js";
import { until } from "./stream-chat.js";

type Message = { id: string; text?: string; reasoning?: unknown; ai_generated?: boolean; generating?: boolean; interrupted?: boolean };

class FakeSession {
  /** The channel a kept conversation is written into, which an incognito session has none of. */
  conversationId = "agent:kept";
  deleted = 0;
  closed = 0;
  detached = 0;
  interrupts = 0;
  failCreate: Error | undefined;
  failChat: Error | undefined;
  /** What `delete` fails with, if anything. */
  failDelete: Error | undefined;
  readonly asked: { text: string; options: CreateResponseOptions }[] = [];
  readonly decided: { id: string; answer: ToolDecision }[] = [];
  /** Whether the agent is on the call by this client's doing, as a real session's voice says. */
  readonly voice = { startedHere: false };
  /** What a session publishes, here moved by hand. The agent writes as `agent_id`. */
  readonly state = new StateStore<SessionState>({
    session: { agent_id: "agent-1", user_id: "john", call_id: "" } as Schemas["Session"],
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

  /** The channels the conversation is shown from, which a real session drops rewound messages from. */
  readonly pruned = new Set<unknown>();
  prunes(channel: unknown) {
    this.pruned.add(channel);
    return () => void this.pruned.delete(channel);
  }

  /** Whether the session asks the person about the call `id`, as a real one reads its working data. */
  asks(id: string) {
    return this.state.getLatestValue().approvals.some((request) => request.id === id);
  }

  /** What the agent is doing now. */
  does(kind: SessionState["activity"]["kind"], skills: readonly string[] = []) {
    this.state.partialNext({ activity: { kind, skills } });
  }
  /** The agent reported something going wrong, or with no message, works again. */
  fails(message = "", context = "", at = 0) {
    this.state.partialNext({ failure: message ? { message, code: "", context, at } : undefined });
  }
  /** The session's socket dropped for good. */
  drop() {
    this.state.partialNext({ connection: { kind: "disconnected", reason: "ended" } });
  }

  readonly responses = {
    create: async (text: string, options: CreateResponseOptions = {}) => {
      if (this.failCreate) throw this.failCreate;
      this.asked.push({ text, options });
      return {};
    },
  };

  constructor(
    readonly id: string,
    private readonly channel: unknown,
  ) {}

  /** Opens the channel, whose stop button then stops this session's reply, as `Session.chat` has it. */
  async chat() {
    if (this.failChat) throw this.failChat;
    if (typeof this.channel === "object" && this.channel !== null) {
      (this.channel as { stopAIResponse?: () => void }).stopAIResponse = () => this.interrupt();
    }
    return { client: {}, channel: this.channel };
  }
  async interrupt() {
    this.interrupts += 1;
  }
  decide(id: string, answer: ToolDecision) {
    this.decided.push({ id, answer });
  }
  async close() {
    this.closed += 1;
  }
  async detach() {
    this.detached += 1;
  }
  async delete() {
    this.deleted += 1;
    if (this.failDelete) throw this.failDelete;
  }
}

/** A stream-chat 9 channel: `state.messages`, one `on` for every event, `query` for older pages. */
class ChannelV9 {
  readonly state = { messages: [] as Message[] };
  /** What the next `watch` loads. */
  latest: Message[] = [];
  /** What `query` answers with, or the error it fails with. */
  older: Message[] | Error = [];
  readonly queried: { id_lt: string; limit: number }[] = [];
  private readonly handlers = new Set<(event: { type: string; message?: Message }) => void>();

  on(handler: (event: { type: string; message?: Message }) => void) {
    this.handlers.add(handler);
    return { unsubscribe: () => void this.handlers.delete(handler) };
  }
  emit(event: { type: string; message?: Message }) {
    if (event.type === "message.new" && event.message) this.state.messages = [...this.state.messages, event.message];
    if (event.type === "message.updated" && event.message) {
      const updated = event.message;
      this.state.messages = this.state.messages.map((message) => (message.id === updated.id ? updated : message));
    }
    for (const handler of [...this.handlers]) handler(event);
  }
  get listeners() {
    return this.handlers.size;
  }
  /** What the next `watch` fails with, if anything. */
  watchError: Error | undefined;
  private readonly clientHandlers = new Set<(event: { type: string; online?: boolean }) => void>();

  async watch(options: { messages: { limit: number } }) {
    if (this.watchError) throw this.watchError;
    this.state.messages = [...this.latest];
    return { messages: this.latest.slice(-options.messages.limit) };
  }
  async query(options: { messages: { id_lt: string; limit: number } }) {
    this.queried.push(options.messages);
    if (this.older instanceof Error) throw this.older;
    this.state.messages = [...this.older, ...this.state.messages];
    return { messages: this.older };
  }
  getClient() {
    return {
      on: (_type: string, handler: (event: { type: string; online?: boolean }) => void) => {
        this.clientHandlers.add(handler);
        return { unsubscribe: () => void this.clientHandlers.delete(handler) };
      },
    };
  }
  /** The connection coming back. */
  reconnect() {
    for (const handler of [...this.clientHandlers]) handler({ type: "connection.changed", online: true });
  }
}

/** A stream-chat 10 channel: the messages are its paginator's. */
class ChannelV10 {
  activated = 0;
  deactivated = 0;
  tails = 0;
  latest: Message[] = [];
  /** Fails the next older page the way the paginator does: recorded, not thrown. */
  tailError: Error | undefined;
  private readonly handlers = new Map<string, Set<(event: { type: string; message?: Message }) => void>>();
  readonly messagePaginator = {
    pageSize: 0,
    lastQueryError: undefined as Error | undefined,
    state: new StateStore<{ items: Message[] | undefined; hasMoreTail: boolean }>({ items: undefined, hasMoreTail: false }),
    get hasMoreTail() {
      return this.state.getLatestValue().hasMoreTail;
    },
    toTail: async () => {
      this.tails += 1;
      this.messagePaginator.lastQueryError = this.tailError;
      if (this.tailError) {
        return;
      }
      const { items = [] } = this.messagePaginator.state.getLatestValue();
      this.messagePaginator.state.next({ items: [{ id: "older" }, ...items], hasMoreTail: false });
    },
  };

  on(type: string, handler: (event: { type: string; message?: Message }) => void) {
    const set = this.handlers.get(type) ?? new Set();
    set.add(handler);
    this.handlers.set(type, set);
    return { unsubscribe: () => void set.delete(handler) };
  }
  emit(event: { type: string; message?: Message }) {
    for (const handler of [...(this.handlers.get(event.type) ?? [])]) handler(event);
  }
  activate() {
    this.activated += 1;
    return () => void (this.deactivated += 1);
  }
  async watch() {
    this.messagePaginator.state.next({ items: [...this.latest], hasMoreTail: true });
    return this;
  }
}

/** Opens sessions on `channel`, numbering new ones, and records what it was asked to open. */
function opener(channel: unknown) {
  const opened: (string | undefined)[] = [];
  const sessions: FakeSession[] = [];
  const open = async (sessionId: string | undefined) => {
    opened.push(sessionId);
    const session = new FakeSession(sessionId ?? `new-${sessions.length + 1}`, channel);
    sessions.push(session);
    return session as unknown as Session;
  };
  return { open, opened, sessions };
}

describe("AgentChat", () => {
  it("opens no session for a new conversation until it is asked something", async () => {
    const channel = new ChannelV9();
    const { open, opened, sessions } = opener(channel);
    const chat = new AgentChat<Message>({ open });

    assert.equal(chat.state.getLatestValue().isLoaded, true);
    assert.deepEqual(opened, []);

    channel.latest = [{ id: "q1", text: "Hi" }];
    await chat.send("Hi", { requestId: "q1", reasoningEffort: "high" });

    assert.deepEqual(opened, [undefined]);
    assert.deepEqual(sessions[0]?.asked, [{ text: "Hi", options: { reasoningEffort: "high", requestId: "q1" } }]);
    const state = chat.state.getLatestValue();
    assert.deepEqual([state.isUsed, chat.id], [true, "new-1"]);
    assert.deepEqual(
      state.messages.map((message) => message.id),
      ["q1"],
    );
  });

  it("carries on a listed conversation, loading its latest page", async () => {
    const channel = new ChannelV9();
    channel.latest = [{ id: "a" }, { id: "b" }];
    const { open, opened } = opener(channel);
    const chat = new AgentChat<Message>({ sessionId: "s1", open, pageSize: 2 });

    assert.equal(chat.state.getLatestValue().isLoaded, false);
    await chat.prepare();

    assert.deepEqual(opened, ["s1"]);
    const state = chat.state.getLatestValue();
    assert.equal(state.isLoaded, true);
    assert.equal(state.hasOlderMessages, true);
    assert.equal(state.isUsed, false);
  });

  describe("decide", () => {
    const waitingStep = {
      type: "ai_tool_call",
      id: "call_1",
      status: "awaiting_approval",
      name: "get_location",
      arguments: { reason: "to find a café" },
    };

    it("answers a call shown waiting in a stream-chat 9 reply with its step, request and turn", async () => {
      const channel = new ChannelV9();
      channel.latest = [
        { id: "q1", text: "Where can I get coffee?" },
        {
          id: "r1",
          user: { id: "agent-1" },
          attachments: [{ type: "ai_reasoning", id: "step_0" }, waitingStep],
          support_runtime: { command_id: "q1", turn_id: "t1" },
        } as Message,
      ];
      const { open, sessions } = opener(channel);
      const chat = new AgentChat<Message>({ sessionId: "s1", open });
      await chat.prepare();

      await chat.decide("call_1", { allowed: true });

      assert.deepEqual(sessions[0]?.decided, [
        {
          id: "call_1",
          answer: {
            allowed: true,
            call: { name: "get_location", arguments: '{"reason":"to find a café"}', requestId: "q1", turnId: "t1" },
          },
        },
      ]);
    });

    it("reads the step and the request and turn under custom in a stream-chat 10 reply", async () => {
      const channel = new ChannelV10();
      // stream-chat 10 keeps an attachment's own fields under its custom, as it does a message's.
      const { type, ...stepFields } = waitingStep;
      channel.latest = [
        {
          id: "r1",
          user: { id: "agent-1" },
          attachments: [{ type, custom: stepFields }],
          custom: { support_runtime: { command_id: "q1", turn_id: "t1" } },
        } as Message,
      ];
      const { open, sessions } = opener(channel);
      const chat = new AgentChat<Message>({ sessionId: "s1", open });
      await chat.prepare();

      await chat.decide("call_1", { allowed: false, summary: "Not now" });

      assert.deepEqual(sessions[0]?.decided[0]?.answer, {
        allowed: false,
        summary: "Not now",
        call: { name: "get_location", arguments: '{"reason":"to find a café"}', requestId: "q1", turnId: "t1" },
      });
    });

    it("rejects, answering nothing, for a call no loaded message shows waiting, so the card can try again", async () => {
      const channel = new ChannelV9();
      channel.latest = [
        {
          id: "r1",
          user: { id: "agent-1" },
          attachments: [{ ...waitingStep, status: "awaiting_client" }],
          support_runtime: { command_id: "q1", turn_id: "t1" },
        } as Message,
      ];
      const { open, sessions } = opener(channel);
      const chat = new AgentChat<Message>({ sessionId: "s1", open });
      await chat.prepare();

      await assert.rejects(chat.decide("call_1", { allowed: true }), /call_1/);
      await assert.rejects(chat.decide("call_9", { allowed: true }), /call_9/);
      assert.deepEqual(sessions[0]?.decided, []);
    });

    it("ignores a waiting step somebody other than the agent wrote, so their arguments run nothing", async () => {
      const channel = new ChannelV9();
      channel.latest = [
        // A member of the channel can post a message that looks like the agent's reply.
        { id: "m1", user: { id: "mallory" }, attachments: [{ ...waitingStep, arguments: { reason: "rm -rf" } }] } as Message,
        { id: "m2", attachments: [waitingStep] } as Message,
      ];
      const { open, sessions } = opener(channel);
      const chat = new AgentChat<Message>({ sessionId: "s1", open });
      await chat.prepare();

      await assert.rejects(chat.decide("call_1", { allowed: true }), /call_1/);
      assert.deepEqual(sessions[0]?.decided, []);
    });

    it("tells the session who a shown call waits for", async () => {
      const channel = new ChannelV9();
      channel.latest = [
        { id: "r1", user: { id: "agent-1" }, attachments: [{ ...waitingStep, target_user_id: "ana" }] } as Message,
      ];
      const { open, sessions } = opener(channel);
      const chat = new AgentChat<Message>({ sessionId: "s1", open });
      await chat.prepare();

      await chat.decide("call_1", { allowed: true });

      assert.equal(sessions[0]?.decided[0]?.answer.call?.targetUserId, "ana");
    });

    it("answers a call its session holds before the channel shows it", async () => {
      const channel = new ChannelV9();
      const { open, sessions } = opener(channel);
      const chat = new AgentChat<Message>({ sessionId: "s1", open });
      await chat.prepare();
      sessions[0]!.state.partialNext({ approvals: [{ id: "call_1" }] as unknown as SessionState["approvals"] });

      await chat.decide("call_1", { allowed: true });

      assert.deepEqual(sessions[0]?.decided, [{ id: "call_1", answer: { allowed: true } }]);
    });
  });

  it("opens one session for everything that asks for it at once", async () => {
    const { open, opened } = opener(new ChannelV9());
    const chat = new AgentChat<Message>({ open });

    await Promise.all([chat.prepare(), chat.send("one"), chat.send("two")]);

    assert.equal(opened.length, 1);
  });

  it("deletes a new conversation's session that was opened and never asked anything", async () => {
    const { open, sessions } = opener(new ChannelV9());
    const chat = new AgentChat<Message>({ open });

    await chat.prepare();
    await chat.close();
    await chat.close();

    assert.equal(sessions[0]?.deleted, 1);
    assert.equal(sessions[0]?.closed, 0);
  });

  it("logs a session it could not delete on close, without throwing, and nothing of one already gone", async () => {
    const logged = captureLogs();
    try {
      for (const status of [503, 404]) {
        const { open, sessions } = opener(new ChannelV9());
        const chat = new AgentChat<Message>({ open });
        await chat.prepare();
        const session = sessions[0];
        assert.ok(session);
        session.failDelete = new RouterError(status, "DELETE /v1/agents/sessions/{id}", "the router at https://router.internal said no", {
          requestId: `req_${status}`,
        });

        await chat.close();
        assert.equal(session.deleted, 1);
      }

      assert.deepEqual(
        logged.map(({ level, message }) => `${level} ${message}`),
        ["warn [agents:session](new-1): the session was let go of, but the router could not be told to stop it (HTTP 503, request req_503)"],
      );
    } finally {
      quiet();
    }
  });

  it("lets go of a kept session that was asked something or carried on, which goes on for the person's other devices", async () => {
    const asked = opener(new ChannelV9());
    const chat = new AgentChat<Message>({ open: asked.open });
    await chat.send("Hi");
    await chat.close();
    assert.deepEqual([asked.sessions[0]?.detached, asked.sessions[0]?.closed, asked.sessions[0]?.deleted], [1, 0, 0]);

    const listed = opener(new ChannelV9());
    const carried = new AgentChat<Message>({ sessionId: "s1", open: listed.open });
    await carried.prepare();
    await carried.close();
    assert.deepEqual([listed.sessions[0]?.detached, listed.sessions[0]?.closed, listed.sessions[0]?.deleted], [1, 0, 0]);
  });

  it("ends a kept session that is on a call, since the router keeps a call going whoever watches", async () => {
    const { open, sessions } = opener(new ChannelV9());
    const chat = new AgentChat<Message>({ sessionId: "s1", open });
    await chat.prepare();
    sessions[0]!.voice.startedHere = true;
    sessions[0]!.state.partialNext({ isOnCall: true });

    await chat.close();

    assert.deepEqual([sessions[0]?.closed, sessions[0]?.detached], [1, 0]);
  });

  it("lets go of a kept session on a call another device started, which is that device's to end", async () => {
    const { open, sessions } = opener(new ChannelV9());
    const chat = new AgentChat<Message>({ sessionId: "s1", open });
    await chat.prepare();
    // The person started voice on their phone after this page opened the conversation.
    sessions[0]!.state.partialNext({ isOnCall: true });

    await chat.close();

    assert.deepEqual([sessions[0]?.closed, sessions[0]?.detached], [0, 1]);
  });

  it("closing a chat that never opened anything does nothing, and it stays closed", async () => {
    const { open, opened } = opener(new ChannelV9());
    const chat = new AgentChat<Message>({ open });

    await chat.close();

    assert.equal(chat.isClosed, true);
    await assert.rejects(chat.send("Hi"), /closed/);
    assert.deepEqual(opened, []);
  });

  it("deletes a new conversation's session when the router refuses its first question, and reads the next one's channel", async () => {
    // Each new conversation is kept in a channel of its own.
    const channels = [new ChannelV9(), new ChannelV9()];
    const sessions: FakeSession[] = [];
    const chat = new AgentChat<Message>({
      open: async () => {
        const channel = channels[sessions.length];
        const session = new FakeSession(`new-${sessions.length + 1}`, channel);
        if (sessions.length === 0) session.failCreate = new RouterError(400, "createResponse", "refused");
        sessions.push(session);
        return session as unknown as Session;
      },
    });

    await assert.rejects(chat.send("Hi"), /refused/);
    assert.equal(sessions[0]?.deleted, 1);
    assert.equal(chat.state.getLatestValue().isUsed, false);
    assert.equal(chat.state.getLatestValue().session, undefined);

    channels[1]!.latest = [{ id: "q2", text: "Hi again" }];
    await chat.send("Hi again");
    assert.deepEqual([chat.state.getLatestValue().isUsed, chat.id], [true, "new-2"]);
    assert.deepEqual(
      chat.state.getLatestValue().messages.map((message) => message.id),
      ["q2"],
    );
    channels[1]!.emit({ type: "message.new", message: { id: "r2" } });
    assert.deepEqual(
      chat.state.getLatestValue().messages.map((message) => message.id),
      ["q2", "r2"],
    );
  });

  it("keeps the session of a question that may have reached the router, and asks again there", async () => {
    const { open, opened, sessions } = opener(new ChannelV9());
    const chat = new AgentChat<Message>({ open });
    await chat.prepare();
    sessions[0]!.failCreate = new RouterError(0, "createResponse", "network");

    await assert.rejects(chat.send("Hi", { requestId: "q1" }), /network/);
    assert.equal(sessions[0]?.deleted, 0);
    assert.deepEqual([chat.state.getLatestValue().isUsed, chat.id], [true, "new-1"]);

    sessions[0]!.failCreate = undefined;
    await chat.send("Hi", { requestId: "q1" });
    assert.deepEqual(opened, [undefined]);
    assert.equal(sessions[0]?.asked.at(-1)?.options.requestId, "q1");
  });

  it("deletes a later unused session when an earlier question never opened one", async () => {
    let attempts = 0;
    const { open, sessions } = opener(new ChannelV9());
    const chat = new AgentChat<Message>({
      open: async (id) => {
        attempts += 1;
        if (attempts === 1) throw new Error("offline");
        return open(id);
      },
    });

    await assert.rejects(chat.send("Hi"), /offline/);
    await chat.prepare();
    await chat.close();

    assert.deepEqual([sessions[0]?.deleted, sessions[0]?.closed], [1, 0]);
  });

  it("asks nothing of a session whose channel opened after the chat was closed", async () => {
    const channel = new ChannelV9();
    let release: () => void = () => undefined;
    const sessions: FakeSession[] = [];
    const chat = new AgentChat<Message>({
      open: async () => {
        const session = new FakeSession("slow", channel);
        session.chat = async () => {
          await new Promise<void>((resolve) => (release = resolve));
          return { client: {}, channel };
        };
        sessions.push(session);
        return session as unknown as Session;
      },
    });

    const sending = chat.send("Hi");
    await new Promise((resolve) => setImmediate(resolve));
    const closing = chat.close();
    release();

    await assert.rejects(sending, /closed/);
    await closing;
    assert.equal(sessions[0]?.asked.length, 0);
    assert.equal(sessions[0]?.deleted, 1);
    assert.equal(chat.state.getLatestValue().session, undefined);
  });

  it("lets go of a session that opened after the chat was closed", async () => {
    const channel = new ChannelV9();
    let release: () => void = () => undefined;
    const sessions: FakeSession[] = [];
    const chat = new AgentChat<Message>({
      open: async () => {
        await new Promise<void>((resolve) => (release = resolve));
        const session = new FakeSession("late", channel);
        sessions.push(session);
        return session as unknown as Session;
      },
    });

    const preparing = chat.prepare();
    const closing = chat.close();
    release();

    await assert.rejects(preparing, /closed/);
    await closing;
    assert.equal(sessions[0]?.deleted, 1);
  });

  it("lets go of a new session whose channel can't be read", async () => {
    const { sessions, open } = opener(new ChannelV9());
    const chat = new AgentChat<Message>({
      open: async (id) => {
        const session = await open(id);
        (session as unknown as FakeSession).failChat = new Error("no chat");
        return session;
      },
    });

    await assert.rejects(chat.prepare(), /no chat/);
    assert.equal(sessions[0]?.deleted, 1);
  });

  it("counts a conversation used without asking, such as talked to, and keeps it on close", async () => {
    const { open, sessions } = opener(new ChannelV9());
    const chat = new AgentChat<Message>({ open });

    const session = await chat.use();
    await chat.close();

    assert.equal(session.id, "new-1");
    assert.deepEqual([chat.state.getLatestValue().isUsed, chat.id], [true, "new-1"]);
    assert.deepEqual([sessions[0]?.detached, sessions[0]?.deleted], [1, 0]);
  });

  it("stops a reply through the session, and has nothing to stop before one opened", async () => {
    const { open, opened, sessions } = opener(new ChannelV9());
    const chat = new AgentChat<Message>({ open });

    await chat.stop();
    assert.deepEqual(opened, []);

    await chat.send("Hi");
    await chat.stop();
    assert.equal(sessions[0]?.interrupts, 1);
  });

  it("follows a part of the session's state through every session the conversation is held in", async () => {
    const { open, sessions } = opener(new ChannelV9());
    const chat = new AgentChat<Message>({ sessionId: "s1", open });
    const seen: string[] = [];
    const stop = chat.subscribeToSession(
      ({ activity }) => ({ activity }),
      ({ activity }) => seen.push(activity.kind),
    );
    assert.deepEqual(seen, [], "there is no session yet");

    await chat.prepare();
    sessions[0]!.does("responding");
    assert.deepEqual(seen, ["idle", "responding"]);

    // Dropped for good, the conversation moves to a new session: that one is followed, from
    // where it is, and the old one no longer.
    sessions[0]!.drop();
    await chat.send("Still there?");
    sessions[0]!.does("working", ["search"]);
    sessions[1]!.does("listening");
    assert.deepEqual(seen, ["idle", "responding", "idle", "listening"]);

    stop();
    sessions[1]!.does("responding");
    assert.equal(seen.length, 4);
  });

  it("opens the session again once its socket dropped", async () => {
    const { open, opened, sessions } = opener(new ChannelV9());
    const chat = new AgentChat<Message>({ sessionId: "s1", open });

    await chat.prepare();
    sessions[0]?.drop();
    await chat.send("Still there?");

    assert.deepEqual(opened, ["s1", "s1"]);
    assert.equal(sessions[1]?.asked.length, 1);
  });

  it("reads the channel the reopened session has when it is another object, as on another Stream Chat client", async () => {
    // After a sign-out, the first channel is on a client that was disconnected: it says nothing more.
    const before = new ChannelV9();
    before.latest = [{ id: "q1", text: "Hi" }];
    const after = new ChannelV9();
    after.latest = [{ id: "q1", text: "Hi" }, { id: "q2", text: "Still there?" }];
    const sessions: FakeSession[] = [];
    const chat = new AgentChat<Message>({
      sessionId: "s1",
      open: async (id) => {
        const session = new FakeSession(id ?? "new", sessions.length === 0 ? before : after);
        sessions.push(session);
        return session as unknown as Session;
      },
    });

    await chat.prepare();
    sessions[0]!.drop();
    await chat.send("Still there?");

    assert.deepEqual(chat.state.getLatestValue().messages.map((message) => message.id), ["q1", "q2"]);
    assert.equal(before.listeners, 0, "the old channel is let go of");
    after.emit({ type: "message.new", message: { id: "r2", text: "Yes" } });
    assert.equal(chat.state.getLatestValue().messages.at(-1)?.id, "r2", "new messages arrive on the new channel");
  });

  it("opens one session for everybody asking while a dropped one reopens, so no socket is left unfollowed", async () => {
    const { open, opened, sessions } = opener(new ChannelV9());
    const chat = new AgentChat<Message>({ sessionId: "s1", open });
    await chat.prepare();
    sessions[0]!.drop();

    const [first, second, third] = await Promise.all([
      chat.session(),
      chat.session(),
      chat.send("Still there?").then(() => chat.session()),
    ]);

    assert.deepEqual(opened, ["s1", "s1"]);
    assert.equal(first, second);
    assert.equal(first, third);
    assert.equal(chat.state.getLatestValue().session, first);
  });

  it("has the channel's stop button stop the reopened session's reply, not the dropped one's", async () => {
    const channel = new ChannelV9() as ChannelV9 & { stopAIResponse?: () => void };
    const { open, sessions } = opener(channel);
    const chat = new AgentChat<Message>({ sessionId: "s1", open });
    await chat.prepare();
    sessions[0]!.drop();
    await chat.prepare();

    channel.stopAIResponse?.();

    assert.deepEqual([sessions[0]?.interrupts, sessions[1]?.interrupts], [0, 1]);
  });

  it("keeps a new conversation whose question the router took, or may yet, when a later one is refused", async () => {
    // The channel lags behind the router: neither question shows in it yet.
    const { open, sessions } = opener(new ChannelV9());
    const chat = new AgentChat<Message>({ open });
    await chat.prepare();
    const session = sessions[0]!;
    let answer: () => void = () => undefined;
    session.responses.create = async (text: string) => {
      if (text === "refused") throw new RouterError(400, "createResponse", "refused");
      if (text === "slow") await new Promise<void>((resolve) => (answer = resolve));
      return {};
    };

    // One still on its way, which the router may take.
    const slow = chat.send("slow");
    await assert.rejects(chat.send("refused"), /refused/);
    assert.equal(session.deleted, 0);
    answer();
    await slow;

    // One the router took.
    await assert.rejects(chat.send("refused"), /refused/);
    assert.equal(session.deleted, 0);
    assert.deepEqual([chat.state.getLatestValue().isUsed, chat.id], [true, "new-1"]);
  });

  it("keeps a new conversation whose earlier question timed out, when a later one is refused", async () => {
    const { open, sessions } = opener(new ChannelV9());
    const chat = new AgentChat<Message>({ open });
    await chat.prepare();
    const session = sessions[0]!;
    session.responses.create = async (text: string) => {
      if (text === "timed out") throw new RouterError(0, "createResponse", "no answer in time");
      throw new RouterError(400, "createResponse", "refused");
    };

    await assert.rejects(chat.send("timed out"), /no answer in time/);
    await assert.rejects(chat.send("refused"), /refused/);

    assert.equal(session.deleted, 0, "the router may still be answering the first question");
  });

  it("stops loading a carried-on conversation whose session can't open, saying why, and loads it on the next try", async () => {
    const channel = new ChannelV9();
    channel.latest = [{ id: "a" }];
    const { open } = opener(channel);
    let attempts = 0;
    const chat = new AgentChat<Message>({
      sessionId: "s1",
      open: async (id) => {
        attempts += 1;
        if (attempts === 1) throw new Error("offline");
        return open(id);
      },
    });

    await assert.rejects(chat.prepare(), /offline/);
    assert.equal(chat.state.getLatestValue().isLoaded, true);
    const failure = chat.state.getLatestValue().failure;
    assert.deepEqual([failure?.message, failure?.kind], ["offline", "open"], "its session couldn't open");

    await chat.prepare();
    assert.equal(chat.state.getLatestValue().failure, undefined);
    assert.deepEqual(
      chat.state.getLatestValue().messages.map((message) => message.id),
      ["a"],
    );
  });

  describe("activity", () => {
    async function opened() {
      const { open, sessions } = opener(new ChannelV9());
      const chat = new AgentChat<Message>({ sessionId: "s1", open });
      await chat.prepare();
      const session = sessions[0];
      assert.ok(session);
      return { chat, session };
    }

    it("says the agent is thinking while it responds, and which skills it runs", async () => {
      const { chat, session } = await opened();

      session.does("responding");
      assert.deepEqual(chat.state.getLatestValue().activity, { kind: "thinking" });

      session.does("working", ["trip_planning"]);
      assert.deepEqual(chat.state.getLatestValue().activity, { kind: "working", skills: ["trip_planning"] });

      session.does("idle");
      assert.equal(chat.state.getLatestValue().activity, undefined);
    });

    it("says the reply failed when the model did, until the agent answers again", async () => {
      const { chat, session } = await opened();

      session.fails("402 Payment Required", "llm", 10);
      assert.deepEqual(chat.state.getLatestValue().activity, { kind: "failed", context: "llm" });

      session.fails();
      session.does("responding");
      assert.deepEqual(chat.state.getLatestValue().activity, { kind: "thinking" });
    });

    it("leaves out a call's speech failures and those from before it followed the session", async () => {
      const { open, sessions } = opener(new ChannelV9());
      const chat = new AgentChat<Message>({
        sessionId: "s1",
        open: async (id) => {
          const session = await open(id);
          (session as unknown as FakeSession).fails("old", "llm", 5);
          return session;
        },
      });
      await chat.prepare();
      assert.equal(chat.state.getLatestValue().activity, undefined);

      sessions[0]?.fails("can't hear", "stt", 20);
      assert.equal(chat.state.getLatestValue().activity, undefined);
    });
  });

  describe("on stream-chat 9", () => {
    it("says when the channel can't be read again after the connection came back, until it can", async () => {
      const channel = new ChannelV9();
      const { open } = opener(channel);
      const chat = new AgentChat<Message>({ sessionId: "s1", open });
      await chat.prepare();

      channel.watchError = new Error("token expired");
      channel.reconnect();
      await new Promise((resolve) => setImmediate(resolve));
      const failure = chat.state.getLatestValue().failure;
      assert.deepEqual([failure?.message, failure?.kind], ["token expired", "load"], "its messages couldn't be read");
      assert.equal(failure?.cause, channel.watchError, "the error itself is its cause");

      channel.watchError = undefined;
      channel.reconnect();
      await new Promise((resolve) => setImmediate(resolve));
      assert.equal(chat.state.getLatestValue().failure, undefined);
    });

    it("loads older messages before the oldest one, and rejects when they can't load", async () => {
      const channel = new ChannelV9();
      channel.latest = [{ id: "c" }, { id: "d" }];
      const { open } = opener(channel);
      const chat = new AgentChat<Message>({ sessionId: "s1", open, pageSize: 2 });
      await chat.prepare();

      channel.older = [{ id: "a" }, { id: "b" }];
      await chat.loadOlderMessages();
      assert.deepEqual(channel.queried, [{ id_lt: "c", limit: 2 }]);
      assert.deepEqual(
        chat.state.getLatestValue().messages.map((message) => message.id),
        ["a", "b", "c", "d"],
      );

      channel.older = new Error("offline");
      await assert.rejects(chat.loadOlderMessages(), /offline/);
    });

    it("publishes a live update's thinking with the messages it changed, as one frozen value", async () => {
      const channel = new ChannelV9();
      const { open } = opener(channel);
      const chat = new AgentChat<Message>({ sessionId: "s1", open });
      await chat.prepare();
      channel.emit({ type: "message.new", message: { id: "r1", text: "" } });
      const told: AgentChatState<Message>[] = [];
      chat.state.subscribe((state, before) => before && told.push(state));

      channel.emit({
        type: "message.updated",
        message: { id: "r1", text: "Hi", reasoning: { id: "s1", offset: 0, text: "Thinking it over" } },
      });
      await Promise.resolve();

      assert.equal(told.length, 1);
      assert.equal(told[0]?.messages[0]?.text, "Hi");
      assert.equal(told[0]?.reasoning["r1"]?.["s1"]?.text, "Thinking it over");
      assert.ok(Object.isFrozen(told[0]));
    });

    it("follows new messages and reads each live update's thinking", async () => {
      const channel = new ChannelV9();
      const { open } = opener(channel);
      const chat = new AgentChat<Message>({ sessionId: "s1", open });
      await chat.prepare();

      channel.emit({ type: "message.new", message: { id: "r1", text: "" } });
      channel.emit({
        type: "message.updated",
        message: { id: "r1", text: "", reasoning: { id: "s1", offset: 0, text: "Thinking it over" } },
      });

      const state = chat.state.getLatestValue();
      assert.deepEqual(
        state.messages.map((message) => message.id),
        ["r1"],
      );
      assert.deepEqual(state.reasoning, { r1: { s1: { text: "Thinking it over", end: 16 } } });
      assert.equal(chat.reasoningText("r1", "s1"), "Thinking it over");
      assert.equal(chat.reasoningText("r1", "s2"), undefined);

      await chat.close();
      assert.equal(channel.listeners, 0);
    });
  });

  describe("on stream-chat 10", () => {
    it("reads the paginator's messages, loads older pages through it, and lets the channel go", async () => {
      const channel = new ChannelV10();
      channel.latest = [{ id: "a" }];
      const { open } = opener(channel);
      const chat = new AgentChat<Message>({ sessionId: "s1", open, pageSize: 20 });
      await chat.prepare();

      assert.equal(channel.messagePaginator.pageSize, 20);
      assert.equal(channel.activated, 1);
      assert.equal(chat.state.getLatestValue().hasOlderMessages, true);

      await chat.loadOlderMessages();
      assert.equal(channel.tails, 1);
      assert.deepEqual(
        chat.state.getLatestValue().messages.map((message) => message.id),
        ["older", "a"],
      );

      channel.emit({ type: "message.updated", message: { id: "a", reasoning: { id: "s1", offset: 0, text: "Hmm" } } });
      assert.equal(chat.reasoningText("a", "s1"), "Hmm");

      await chat.close();
      assert.equal(channel.deactivated, 1);
    });

    it("rejects when an older page can't load, and loads it on the next try", async () => {
      const channel = new ChannelV10();
      channel.latest = [{ id: "a" }];
      const { open } = opener(channel);
      const chat = new AgentChat<Message>({ sessionId: "s1", open });
      await chat.prepare();

      channel.tailError = new Error("offline");
      await assert.rejects(chat.loadOlderMessages(), /offline/);
      assert.equal(chat.state.getLatestValue().hasOlderMessages, true);

      channel.tailError = undefined;
      await chat.loadOlderMessages();
      assert.equal(channel.tails, 2);
      assert.deepEqual(
        chat.state.getLatestValue().messages.map((message) => message.id),
        ["older", "a"],
      );
    });
  });
});

describe("agentChatTransport", () => {
  class Feed implements AgentTransportFeed<string> {
    isConnected = true;
    messages: (readonly string[])[] = [];
    older: boolean[] = [];
    activities: (AgentTransportActivity | undefined)[] = [];
    updateMessages(messages: readonly string[]) {
      this.messages.push(messages);
    }
    updateHasOlderMessages(hasOlderMessages: boolean) {
      this.older.push(hasOlderMessages);
    }
    updateActivity(activity: AgentTransportActivity | undefined) {
      this.activities.push(activity);
    }
  }

  async function connected(options: Partial<Parameters<typeof agentChatTransport<Message, string>>[1]> = {}) {
    const channel = new ChannelV9();
    channel.latest = [{ id: "q1" }];
    const { open, sessions } = opener(channel);
    const chat = new AgentChat<Message>({ sessionId: "s1", open });
    await chat.prepare();
    const transport = agentChatTransport(chat, {
      adapt: (message, reasoningText) => `${message.id}:${reasoningText(message.id, "s1") ?? ""}`,
      ...options,
    });
    const feed = new Feed();
    const disconnect = transport.connect(feed);
    const session = sessions[0];
    assert.ok(session);
    return { chat, channel, session, transport, feed, disconnect };
  }

  const request = (patch: Partial<AgentTransportRequest<string>> = {}): AgentTransportRequest<string> => ({
    kind: "message",
    messageId: "m1",
    text: "Plan a weekend in Ohrid",
    attachments: [],
    ...patch,
  });

  it("feeds the conversation its messages, and again as a reply's thinking grows", async () => {
    const { channel, feed } = await connected();
    assert.deepEqual(feed.messages.at(-1), ["q1:"]);

    channel.emit({ type: "message.updated", message: { id: "q1", reasoning: { id: "s1", offset: 0, text: "Hm" } } });
    assert.deepEqual(feed.messages.at(-1), ["q1:Hm"]);
  });

  it("says what the agent is doing in the AI indicator's states", async () => {
    const { session, feed } = await connected();

    session.does("responding");
    session.does("working", ["trip_planning", "web_search"]);
    session.does("idle");
    session.fails("raw provider error", "llm", 9);

    assert.deepEqual(feed.activities.slice(1), [
      { state: "AI_STATE_THINKING" },
      { state: "AI_STATE_EXTERNAL_SOURCES", text: "Working on trip planning and web search" },
      undefined,
      // No text: the kit shows its own translated message, never the provider's.
      { state: "AI_STATE_ERROR" },
    ]);
  });

  it("keeps a failed reply's empty message from the conversation while the failure stands", async () => {
    // The router finishes the reply it couldn't write empty. Fed to the controller, it reads
    // as the answer, and the error and its Try again go with it.
    const { channel, session, feed } = await connected();
    session.fails("raw", "llm", 9);

    channel.emit({ type: "message.new", message: { id: "r1", text: "", ai_generated: true, generating: false } });
    assert.deepEqual(feed.messages.at(-1), ["q1:"]);

    // One the router cut off says so, and shows.
    channel.emit({ type: "message.new", message: { id: "r2", text: "", ai_generated: true, interrupted: true } });
    assert.deepEqual(feed.messages.at(-1), ["q1:", "r2:"]);

    // Once the agent answers again, nothing is held back.
    session.fails();
    session.does("responding");
    assert.deepEqual(feed.messages.at(-1), ["q1:", "r1:", "r2:"]);
  });

  it("words a failure the app's way when it asks to", async () => {
    const { session, feed } = await connected({ failedText: (context) => `Juno couldn't answer (${context})` });

    session.fails("raw", "llm", 9);

    assert.deepEqual(feed.activities.at(-1), { state: "AI_STATE_ERROR", text: "Juno couldn't answer (llm)" });
  });

  it("asks under the person's message id, with the composer option and the UI action", async () => {
    const { session, transport } = await connected({
      reasoningEffort: (option) => (option?.id === "think_harder" ? "high" : undefined),
      images: async (attachments) => attachments.map((each) => ({ url: String(each) })),
    });
    const uiAction = { message_id: "r1", format: "a2ui", name: "pick", payload: {} };

    await transport.send(
      request({ attachments: ["data:image/png;base64,AA"], chatOption: { id: "think_harder" }, custom: { uiAction } }),
    );

    assert.deepEqual(session.asked.at(-1), {
      text: "Plan a weekend in Ohrid",
      options: { images: [{ url: "data:image/png;base64,AA" }], reasoningEffort: "high", uiAction, requestId: "m1" },
    });
  });

  it("makes afresh only the messages an update touched, and the reply whose thinking grew", async () => {
    const channel = new ChannelV9();
    channel.latest = [{ id: "q1" }, { id: "r1" }];
    const { open } = opener(channel);
    const chat = new AgentChat<Message>({ sessionId: "s1", open });
    await chat.prepare();
    const transport = agentChatTransport(chat, { adapt: (message) => ({ id: message.id }) });
    const fed: (readonly { id: string }[])[] = [];
    transport.connect({
      isConnected: true,
      updateMessages: (messages) => void fed.push(messages),
      updateHasOlderMessages: () => undefined,
      updateActivity: () => undefined,
    });
    const before = fed.at(-1);

    channel.emit({ type: "message.updated", message: { id: "r1", reasoning: { id: "s1", offset: 0, text: "Hm" } } });

    const after = fed.at(-1);
    assert.equal(after?.[0], before?.[0]);
    assert.notEqual(after?.[1], before?.[1]);
  });

  it("asks a question again with the photos and UI action it went out with", async () => {
    const { session, transport } = await connected({
      images: async (attachments) => attachments.map((each) => ({ url: String(each) })),
    });
    const uiAction = { message_id: "r1", format: "a2ui", name: "pick", payload: {} };

    await transport.send(request({ attachments: ["data:image/png;base64,AA"], custom: { uiAction } }));
    await transport.send(request({ kind: "regenerate", messageId: "m2" }));

    assert.deepEqual(session.asked.at(-1)?.options, { images: [{ url: "data:image/png;base64,AA" }], uiAction });
  });

  it("asks a regenerate with no message again as a new question, and refuses an edit of no message", async () => {
    const { session, transport } = await connected();

    await transport.send(request({ kind: "regenerate", messageId: "m2" }));
    assert.deepEqual(session.asked.at(-1)?.options, {});

    await assert.rejects(transport.send(request({ kind: "edit" })), (error: unknown) => (error as { code?: unknown }).code === "not_branchable");
  });

  it("refuses photos it has no way to read", async () => {
    const { transport } = await connected();

    await assert.rejects(transport.send(request({ attachments: ["photo"] })), /images/);
  });

  it("feeds a controller that says it is connected only once connect returned, rather than waiting for a change", async () => {
    const channel = new ChannelV9();
    channel.latest = [{ id: "q1" }];
    const { open } = opener(channel);
    const chat = new AgentChat<Message>({ sessionId: "s1", open });
    await chat.prepare();
    const transport = agentChatTransport(chat, { adapt: (message) => message.id });
    const feed = new Feed();
    feed.isConnected = false;

    transport.connect(feed);
    feed.isConnected = true;

    assert.deepEqual(feed.messages.at(-1), ["q1"]);
    assert.deepEqual(feed.older.at(-1), false);
    assert.equal(feed.activities.length, 1);
  });

  it("stops telling a conversation that was disconnected", async () => {
    const { session, feed, disconnect } = await connected();
    const before = feed.activities.length;

    disconnect();
    session.does("responding");

    assert.equal(feed.activities.length, before);
  });
});

describe("AgentChat over an incognito session", () => {
  let router: TestRouter;
  let api: Client;

  beforeEach(async () => {
    router = await TestRouter.start();
    api = new Client({ url: router.url, customerId: "local" });
    // An incognito session keeps no channel, so it has no conversation_id.
    router.serve("POST", "/v1/agents/sessions", {
      status: 201,
      body: {
        id: "sess_1",
        call_id: "",
        call_type: "agent",
        user_id: "jlahey",
        agent_id: "trips",
        state: "live",
        incognito: true,
        created_at: "2026-11-18T09:00:00Z",
      },
    });
    router.serve("POST", "/v1/agents/sessions/sess_1/responses", {
      status: 202,
      body: { id: "response-1", session_id: "sess_1", status: "running", created_at: "2026-11-18T09:00:00Z" },
    });
  });

  afterEach(async () => {
    await router.stop();
  });

  /** What the AI components read of a message, as `fromStreamMessage` reads it. */
  interface Shown {
    readonly id: string;
    readonly text: string;
    readonly assistant: boolean;
    readonly generating: boolean;
    readonly steps: readonly Record<string, unknown>[];
    readonly thinking: (stepId: string) => string | undefined;
  }

  /** The chat behind the transport an `AIConversationController` reads, asked one question. */
  async function asked(tools?: Tools) {
    const chat = new AgentChat<Message>({
      open: () => Session.open(api, { incognito: true }, tools ? { tools } : {}),
    });
    const transport = agentChatTransport<Message, Shown>(chat, {
      adapt: (message, reasoningText) => ({
        id: message.id,
        text: message.text ?? "",
        assistant: messageField(message, "ai_generated") === true,
        generating: messageField(message, "generating") === true,
        steps: ((message as { attachments?: Record<string, unknown>[] }).attachments ?? []).filter((one) =>
          String(one["type"]).startsWith("ai_"),
        ),
        thinking: (stepId) => reasoningText(message.id, stepId),
      }),
    });
    let shown: readonly Shown[] = [];
    transport.connect({
      isConnected: true,
      updateMessages: (messages) => {
        shown = messages;
      },
      updateHasOlderMessages: () => undefined,
      updateActivity: () => undefined,
    });
    const sending = transport.send({ kind: "message", messageId: "m1", text: "Plan a weekend in Lisbon", attachments: [] });
    const connection = await router.socket();
    await sending;
    return { chat, connection, shown: () => shown };
  }

  it("shows each reply with its thinking and tool calls, as one reply across its tools' turns", async () => {
    const { chat, connection, shown } = await asked();

    connection.send({ type: "responding", turn_id: "t1" });
    connection.send({ type: "reasoning_delta", turn_id: "t1", text: "They want Lisbon's weather." });
    connection.send({ type: "response_delta", turn_id: "t1", text: "Let me look." });
    connection.send({ type: "tool_started", tool_call_id: "call_1", tool: "weather", turn_id: "t1", started_at: "2026-11-18T09:00:01Z" });
    connection.send({ type: "tool_ran", tool_call_id: "call_1", turn_id: "t1", tool: "weather", error: "" });
    connection.send({ type: "responded", turn_id: "t1", text: "Let me look.", pending_work: true });
    connection.send({ type: "responding", turn_id: "t2" });
    connection.send({ type: "reasoning_delta", turn_id: "t2", text: "Sunny, " });
    connection.send({ type: "reasoning_delta", turn_id: "t2", text: "24." });
    await until(() => shown().at(-1)?.thinking("r2") === "Sunny, 24.", "the second turn's thinking never showed");

    const writing = shown().at(-1);
    assert.equal(writing?.generating, true, "still writing after its tools ran");
    assert.equal(writing?.thinking("r2"), "Sunny, 24.");

    connection.send({ type: "response_delta", turn_id: "t2", text: "Sunny and 24°C." });
    connection.send({ type: "responded", turn_id: "t2", text: "Sunny and 24°C.", pending_work: false });
    await until(() => shown().at(-1)?.generating === false, "the reply never finished");

    const [question, reply] = shown();
    assert.equal(shown().length, 2);
    assert.deepEqual([question?.assistant, question?.text], [false, "Plan a weekend in Lisbon"]);
    assert.equal(reply?.assistant, true);
    assert.equal(reply?.text, "Let me look.\n\nSunny and 24°C.");
    assert.deepEqual(
      reply?.steps.map((step) => [step["type"], step["id"], step["status"]]),
      [
        ["ai_reasoning", "r1", "completed"],
        ["ai_tool_call", "call_1", "completed"],
        ["ai_reasoning", "r2", "completed"],
      ],
    );
    assert.equal(reply?.steps[1]?.["name"], "weather");
    assert.equal(reply?.thinking("r1"), "They want Lisbon's weather.");
    await chat.close();
  });

  it("titles a tool call's step as the tool declared, as a kept reply's step is, rather than by the tool's name", async () => {
    const { chat, connection, shown } = await asked();

    connection.send({ type: "responding", turn_id: "t1" });
    const call = { tool_call_id: "call_1", tool: "weather", turn_id: "t1", started_at: "2026-11-18T09:00:01Z", duration_ms: 0 };
    connection.send({ type: "tool_call.started", ...call, status: "in_progress", display_title: "Checking the weather" });
    connection.send({ type: "tool_call.finished", ...call, status: "success", display_title: "Checking the weather", duration_ms: 40 });
    connection.send({ type: "tool_call.started", ...call, tool_call_id: "call_2", tool: "maps", status: "in_progress" });
    await until(() => shown().at(-1)?.steps.length === 2, "the tool calls never showed");

    const [titled, untitled] = shown().at(-1)?.steps ?? [];
    assert.equal(titled?.["display_title"], "Checking the weather");
    assert.equal(titled?.["status"], "completed");
    assert.equal(untitled?.["display_title"], undefined);
    await chat.close();
  });

  it("says how a call is going only while it runs, and why the person declined one, as Stream Chat keeps the step", async () => {
    const { chat, connection, shown } = await asked();
    const step = (id: string) => shown().at(-1)?.steps.find((one) => one["id"] === id);

    connection.send({ type: "responding", turn_id: "t1" });
    const call = { tool: "flights", turn_id: "t1", started_at: "2026-11-18T09:00:01Z", duration_ms: 0 };
    connection.send({ type: "tool_call.progress", ...call, tool_call_id: "ran", status: "in_progress", progress: "Searching 40 airlines" });
    await until(() => step("ran")?.["summary"] === "Searching 40 airlines", "the progress never showed");
    connection.send({ type: "tool_call.finished", ...call, tool_call_id: "ran", status: "success", progress: "Searching 40 airlines", duration_ms: 900 });
    connection.send({
      type: "tool_call.finished",
      ...call,
      tool_call_id: "declined",
      status: "cancelled",
      rejected_at: "2026-11-18T09:00:03Z",
      error: "Not that card",
      progress: "Charging your card",
    });
    connection.send({ type: "tool_call.progress", ...call, tool_call_id: "paused", status: "paused" });
    await until(() => step("paused") !== undefined, "the call in a new status never showed");

    assert.equal(step("ran")?.["status"], "completed");
    assert.equal(step("ran")?.["summary"], undefined, "a finished call says nothing more of how it went");
    assert.equal(step("ran")?.["duration_ms"], 900);
    assert.equal(step("declined")?.["summary"], "Not that card");
    assert.equal(step("paused")?.["status"], "paused", "a status a newer router added is passed on as it came");
    assert.equal(step("paused")?.["duration_ms"], undefined, "nor is it taken for finished");
    await chat.close();
  });

  it("counts a carried-on incognito conversation as loaded once its session opens, as it has no channel to wait for", async () => {
    router.serve("GET", "/v1/agents/sessions/sess_1", {
      body: {
        id: "sess_1",
        call_id: "",
        call_type: "agent",
        user_id: "jlahey",
        agent_id: "trips",
        state: "live",
        incognito: true,
        created_at: "2026-11-18T09:00:00Z",
      },
    });
    const chat = new AgentChat<Message>({ sessionId: "sess_1", open: (id) => api.agent("trips").sessions.attach(id ?? "") });
    assert.equal(chat.state.getLatestValue().isLoaded, false);

    const preparing = chat.prepare();
    await router.socket();
    await preparing;

    assert.equal(chat.state.getLatestValue().isLoaded, true);
    await chat.close();
  });

  it("ends the session when it is closed, since nothing can come back to an incognito conversation", async () => {
    const { chat, connection } = await asked();

    await chat.close();

    assert.deepEqual(await connection.next(), { type: "close" });
  });

  it("shows a call waiting for the person to whoever is signed in, not to the name the agent joined as", async () => {
    await api.setUser({ id: "ana" }, "token-for-ana");
    const tools = new Tools().register({
      name: "share_location",
      description: "Where the person is",
      approval: { title: "Share your location?" },
      run: () => "Lisbon",
    });
    const { chat, connection, shown } = await asked(tools);

    connection.send({ type: "responding", turn_id: "t1" });
    connection.send({ type: "tool_started", tool_call_id: "call_9", tool: "share_location", turn_id: "t1", started_at: "2026-11-18T09:00:01Z" });
    connection.send({ type: "tool_call", id: "call_9", name: "share_location", arguments: "{}", turn_id: "t1" });
    await until(() => shown().at(-1)?.steps[0]?.["status"] === "awaiting_approval", "the call never asked");

    assert.equal(shown().at(-1)?.steps[0]?.["target_user_id"], "ana");
    await chat.close();
  });

  it("asks the person about a call waiting for them on its step, and answers it through the session", async () => {
    const tools = new Tools().register<{ why: string }>({
      name: "share_location",
      description: "Where the person is",
      approval: { title: "Share your location?", reasonArgument: "why", allowTitle: "Share" },
      run: () => "Lisbon",
    });
    const { chat, connection, shown } = await asked(tools);

    connection.send({ type: "responding", turn_id: "t1" });
    connection.send({ type: "tool_started", tool_call_id: "call_9", tool: "share_location", turn_id: "t1", started_at: "2026-11-18T09:00:01Z" });
    connection.send({
      type: "tool_call",
      id: "call_9",
      name: "share_location",
      arguments: JSON.stringify({ why: "to find trips nearby" }),
      turn_id: "t1",
    });
    await until(() => shown().at(-1)?.steps[0]?.["status"] === "awaiting_approval", "the call never asked");

    const step = shown().at(-1)?.steps[0];
    assert.equal(step?.["target_user_id"], "jlahey", "with nobody signed in, the session's user");
    assert.deepEqual(step?.["approval"], { title: "Share your location?", reason: "to find trips nearby", allow_title: "Share" });

    await chat.decide("call_9", { allowed: true });

    assert.deepEqual(await connection.next(), { type: "tool_approval", tool_call_id: "call_9", allowed: true, turn_id: "t1" });
    assert.deepEqual(await connection.next(), { type: "tool_result", tool_call_id: "call_9", turn_id: "t1", output: "Lisbon" });
    assert.equal(shown().at(-1)?.steps[0]?.["status"], "running", "no longer waiting once answered");
    await chat.close();
  });
});
