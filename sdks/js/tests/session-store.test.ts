import assert from "node:assert/strict";
import { afterEach, beforeEach, describe, it } from "node:test";

import {
  Client,
  EventsOverrunError,
  Session,
  Tools,
  isLive,
  type ReconnectOptions,
  type SessionOptions,
  type SessionState,
} from "../src/index.js";
import { TestRouter, type Connection } from "./router.js";
import { until } from "./stream-chat.js";

const QUICK: ReconnectOptions = { baseDelayMs: 10, maxDelayMs: 40, windowMs: 2_000, steadyMs: 60_000 };

const WRITTEN = {
  id: "sess_1",
  call_id: "",
  call_type: "agent",
  user_id: "john",
  agent_id: "john",
  state: "live",
  created_at: "2026-01-01T00:00:00Z",
};

/** Every value the session's state takes from now on. */
function values(session: Session): SessionState[] {
  const seen: SessionState[] = [];
  let first = true;
  session.state.subscribe((state) => {
    if (!first) {
      seen.push(state);
    }
    first = false;
  });
  return seen;
}

/** A tool that asks the person first, and says when it ran. */
function refunds(ran: string[] = []): Tools {
  return new Tools().register({
    name: "refund",
    description: "Refund an order",
    parameters: { type: "object", properties: {} },
    approval: { title: "Refund it?" },
    run: () => {
      ran.push("refund");
      return "refunded";
    },
  });
}

describe("session.state", () => {
  let router: TestRouter;
  let api: Client;

  beforeEach(async () => {
    router = await TestRouter.start();
    api = new Client({ url: router.url, customerId: "local", maxRetries: 0 });
    router.serve("POST", "/v1/agents/sessions", { status: 201, body: WRITTEN });
    router.serve("GET", "/v1/agents/sessions/sess_1", { body: WRITTEN });
    router.serve("POST", "/v1/agents/sessions/sess_1/stop", { status: 204 });
  });

  afterEach(async () => {
    await router.stop();
  });

  async function opened(options: SessionOptions = {}): Promise<[Session, Connection]> {
    const opening = Session.open(api, {}, { reconnect: QUICK, ...options });
    const connection = await router.socket();
    return [await opening, connection];
  }

  it("starts as the session was opened: connected, idle, with nothing said", async () => {
    const [session] = await opened();

    const state = session.state.getLatestValue();
    assert.equal(state.session.id, "sess_1");
    assert.deepEqual(state.connection, { kind: "connected" });
    assert.deepEqual(state.activity, { kind: "idle", skills: [] });
    assert.deepEqual([state.turns, state.approvals, state.failure, state.isOnCall], [[], [], undefined, false]);
    assert.equal(isLive(state), true);
    await session.close();
  });

  it("publishes one value for everything a frame changed, so nobody sees part of it", async () => {
    const [session, connection] = await opened();
    const seen = values(session);

    connection.send({ type: "responding", turn_id: "t1" });
    connection.send({ type: "tool_started", tool_call_id: "call_1", tool: "weather", turn_id: "t1" });
    await until(() => session.state.getLatestValue().toolCalls.size === 1);

    // A reply beginning is a new turn and the agent responding; a call beginning is the call
    // and its place in the turn. Each pair arrives together or a page shows one without the other.
    assert.deepEqual(
      seen.map((state) => [state.activity.kind, state.turns.length, state.turns[0]?.steps?.length ?? 0, state.toolCalls.size]),
      [
        ["responding", 1, 0, 0],
        ["responding", 1, 1, 1],
      ],
    );
    await session.close();
  });

  it("tells nobody when a frame changed nothing", async () => {
    const [session, connection] = await opened();
    const seen = values(session);

    connection.send({ type: "model_call", turn_id: "t1" });
    connection.send({ type: "tool_updated", id: "call_9", text: "a call nobody heard begin" });
    connection.send({ type: "task_settled", skill: "vision", task_id: "a task nobody heard begin" });
    connection.send({ type: "heard", text: "Hello" });
    await until(() => session.state.getLatestValue().turns.length === 1);

    assert.equal(seen.length, 1, "only the frame that was heard");
    await session.close();
  });

  it("goes on following the agent after one leaves the call, as a switch to or from voice has it", async () => {
    const [session, connection] = await opened();

    // The agent taking over joins before the one it took over from leaves.
    connection.send({ type: "joined" });
    connection.send({ type: "left" });
    connection.send({ type: "responding", turn_id: "t1" });
    await until(() => session.state.getLatestValue().activity.kind === "responding");

    assert.equal(isLive(session.state.getLatestValue()), true);
    await session.close();
  });

  it("says the agent is on the call once voice was started, and off once stopped, as the router answered", async () => {
    const [session] = await opened();
    router.serve("POST", "/v1/agents/sessions/sess_1/voice", { body: { ...WRITTEN, call_id: "sess_1" } });
    router.serve("DELETE", "/v1/agents/sessions/sess_1/voice", { body: WRITTEN });
    const seen = values(session);

    await session.voice.start();
    await session.voice.stop();

    assert.deepEqual(
      seen.map((state) => [state.isOnCall, state.session.call_id]),
      [
        [true, "sess_1"],
        [false, ""],
      ],
    );
    await session.close();
  });

  it("holds the session as the router last described it", async () => {
    const [session] = await opened();
    router.serve("PATCH", "/v1/agents/sessions/sess_1", { body: { ...WRITTEN, title: "Flights to Lisbon" } });

    const updated = await session.update({ title: "Flights to Lisbon" });

    assert.equal(session.state.getLatestValue().session, updated);
    assert.equal(session.state.getLatestValue().session.title, "Flights to Lisbon");
    await session.close();
  });

  it("ends in one value: gone, with nothing in flight and nobody asked", async () => {
    const [session, connection] = await opened({ tools: refunds(), reconnect: false });
    connection.send({ type: "hearing" });
    connection.send({ type: "responding", turn_id: "t1" });
    connection.send({ type: "tool_call", id: "call_1", name: "refund", arguments: "{}", turn_id: "t1" });
    await until(() => session.state.getLatestValue().approvals.length === 1);
    const seen = values(session);

    connection.socket.close(1000);
    await session.wait();

    // Gone while still responding, or still asking the person, is what a page would show for
    // a moment if these arrived one after another.
    assert.equal(seen.length, 1);
    const [ended] = seen;
    assert.deepEqual(ended?.connection, { kind: "disconnected", reason: "ended" });
    assert.deepEqual([ended?.activity.kind, ended?.approvals, ended?.turns[0]?.done], ["idle", [], true]);
    assert.equal(isLive(ended!), false);
  });

  it("says a client that let go detached, and one that ended the conversation closed it", async () => {
    const [left] = await opened();
    await left.detach();
    assert.deepEqual(left.state.getLatestValue().connection, { kind: "disconnected", reason: "detached" });
    assert.equal(router.requestsTo("POST", "/v1/agents/sessions/sess_1/stop").length, 0, "the conversation goes on");

    const [closed, connection] = await opened();
    await closed.close();
    assert.deepEqual(await connection.next(), { type: "close" });
    assert.deepEqual(closed.state.getLatestValue().connection, { kind: "disconnected", reason: "closed" });

    // Let go of first and ended after: it is closed now.
    await left.close();
    assert.deepEqual(left.state.getLatestValue().connection, { kind: "disconnected", reason: "closed" });
  });

  it("answers each request about the session with its own answer, not one that arrived late", async () => {
    const [session] = await opened();
    let releaseFirst = (): void => undefined;
    const first = new Promise<void>((resolve) => (releaseFirst = resolve));
    router.serve("PATCH", "/v1/agents/sessions/sess_1", async (request, calls) => {
      const title = (request.body as { title: string }).title;
      if (calls === 0) await first;
      return { body: { ...WRITTEN, title } };
    });

    const older = session.update({ title: "first" });
    await until(() => router.requestsTo("PATCH", "/v1/agents/sessions/sess_1").length === 1);
    await session.update({ title: "second" });
    releaseFirst();
    await older;

    assert.equal(session.state.getLatestValue().session.title, "second", "the newer request's answer stands");
    await session.close();
  });

  it("keeps what the socket said of the call over the answer to a request asked before it", async () => {
    router.serve("POST", "/v1/agents/sessions", { status: 201, body: { ...WRITTEN, call_id: "sess_1" } });
    const [session, connection] = await opened();
    let release = (): void => undefined;
    const held = new Promise<void>((resolve) => (release = resolve));
    router.serve("PATCH", "/v1/agents/sessions/sess_1", async () => {
      await held;
      // Answered as the router saw it before voice stopped elsewhere.
      return { body: { ...WRITTEN, call_id: "sess_1", pinned_at: "2026-12-02T10:00:00Z" } };
    });

    const pinning = session.pin();
    await until(() => router.requestsTo("PATCH", "/v1/agents/sessions/sess_1").length === 1);
    connection.send({ type: "joined", on_call: false });
    await until(() => session.state.getLatestValue().isOnCall === false);
    release();
    await pinning;

    const state = session.state.getLatestValue();
    assert.equal(state.isOnCall, false, "the newer word on the call stands");
    assert.equal(state.session.pinned_at, "2026-12-02T10:00:00Z", "the rest of the answer is taken");
    await session.close();
  });

  it("says voice is on once start resolves, though the last stop's word came while it was asked", async () => {
    const [session, connection] = await opened();
    let release = (): void => undefined;
    const held = new Promise<void>((resolve) => (release = resolve));
    router.serve("POST", "/v1/agents/sessions/sess_1/voice", async () => {
      await held;
      return { body: { ...WRITTEN, call_id: "sess_1" } };
    });
    let started = false;

    // Hung up, then talked to again at once: the stop's frame comes after the start was asked.
    const starting = session.voice.start().then(() => (started = true));
    await until(() => router.requestsTo("POST", "/v1/agents/sessions/sess_1/voice").length === 1);
    connection.send({ type: "joined", on_call: false });
    // Read in order: once this shows, so has the frame before it.
    connection.send({ type: "heard", text: "Hello?" });
    await until(() => session.state.getLatestValue().turns.length === 1);
    release();
    await new Promise((resolve) => setTimeout(resolve, 50));
    assert.equal(started, false, "not resolved while the state says voice is off");

    // The router's own frame for the start.
    connection.send({ type: "joined", on_call: true });
    await starting;
    assert.equal(session.state.getLatestValue().isOnCall, true, "on, once start resolves");
    await session.close();
  });

  it("goes on reading the socket when a page's handler throws", async () => {
    const reported: unknown[] = [];
    const global = globalThis as { reportError?: ((error: unknown) => void) | undefined };
    const before = global.reportError;
    global.reportError = (error) => reported.push(error);
    try {
      const [session, connection] = await opened();
      session.state.subscribeWithSelector(
        ({ turns }) => ({ turns }),
        ({ turns }) => {
          if (turns.length > 0) throw new Error("the page's mistake");
        },
      );

      connection.send({ type: "heard", text: "Hello" });
      connection.send({ type: "responding", turn_id: "t1" });
      await until(() => session.state.getLatestValue().activity.kind === "responding");

      assert.match(String(reported[0]), /the page's mistake/);
      assert.equal(isLive(session.state.getLatestValue()), true);
      await session.close();
    } finally {
      if (before) {
        global.reportError = before;
      } else {
        delete global.reportError;
      }
    }
  });

  it("leaves every handler on the newest state when one answers a call from inside its notification", async () => {
    const ran: string[] = [];
    const [session, connection] = await opened({ tools: refunds(ran) });
    session.state.subscribeWithSelector(
      ({ approvals }) => ({ approvals }),
      ({ approvals }) => {
        if (approvals[0]) session.decide(approvals[0].id, { allowed: true });
      },
    );
    const waiting: number[] = [];
    session.state.subscribeWithSelector(
      ({ approvals }) => ({ approvals }),
      ({ approvals }, before) => before && waiting.push(approvals.length),
    );

    connection.send({ type: "tool_call", id: "call_1", name: "refund", arguments: "{}" });
    await until(() => ran.length === 1);

    assert.deepEqual(waiting, [1, 0], "told of the call waiting, then of it answered, in that order");
    assert.deepEqual(session.state.getLatestValue().approvals, []);
    await session.close();
  });

  it("does not run a call allowed from the conversation before its arguments came, once the model took it back", async () => {
    const ran: string[] = [];
    const [session, connection] = await opened({ tools: refunds(ran) });
    // Allowed from its card, which did not carry the arguments: it would run when the call comes.
    session.decide("call_7", { allowed: true, call: { name: "refund" } });
    assert.equal((await connection.next())["type"], "tool_approval");

    connection.send({ type: "tool_cancel", id: "call_7" });
    connection.send({ type: "tool_call", id: "call_7", name: "refund", arguments: "{}" });
    connection.send({ type: "heard", text: "marker" });
    await until(() => session.state.getLatestValue().turns.length === 1);

    assert.deepEqual(ran, []);
    await session.close();
  });

  it("does not run a call the model took back that was only shown in the conversation", async () => {
    const ran: string[] = [];
    const [session, connection] = await opened({ tools: refunds(ran) });
    // Never asked on this socket: shown from the channel, then taken back.
    connection.send({ type: "tool_cancel", id: "call_9" });
    connection.send({ type: "heard", text: "marker" });
    await until(() => session.state.getLatestValue().turns.length === 1);

    session.decide("call_9", { allowed: true, call: { name: "refund", arguments: "{}" } });
    await new Promise((resolve) => setTimeout(resolve, 20));

    assert.deepEqual(ran, []);
    await session.close();
    assert.deepEqual(await connection.next(), { type: "close" }, "nothing was sent for the call");
  });

  it("does not run a call the model took back, when the conversation still shows it waiting", async () => {
    const ran: string[] = [];
    const [session, connection] = await opened({ tools: refunds(ran) });
    connection.send({ type: "tool_call", id: "call_1", name: "refund", arguments: "{}" });
    await until(() => session.state.getLatestValue().approvals.length === 1);
    connection.send({ type: "tool_cancel", id: "call_1" });
    await until(() => session.state.getLatestValue().approvals.length === 0);

    // A card read from the channel may still offer Allow: the call is no longer wanted.
    session.decide("call_1", { allowed: true, call: { name: "refund", arguments: "{}" } });
    connection.send({ type: "heard", text: "marker" });
    await until(() => session.state.getLatestValue().turns.length === 1);

    assert.deepEqual(ran, []);
    await session.close();
    assert.deepEqual(await connection.next(), { type: "close" }, "nothing was sent for the call");
  });

  it("shows a call the router ended while its socket was away in one value, with the end of its connection", async () => {
    router.serve("POST", "/v1/agents/sessions", { status: 201, body: { ...WRITTEN, call_id: "sess_1" } });
    const [session, connection] = await opened();
    // A call is looked up before it is dialled again, and the router has ended it.
    router.serve("GET", "/v1/agents/sessions/sess_1", { body: { ...WRITTEN, call_id: "sess_1", state: "ended" } });
    const seen = values(session);

    connection.socket.terminate();
    await session.wait();

    const ended = seen.filter((state) => state.session.state === "ended");
    assert.equal(ended.length, 1);
    assert.equal(ended[0]?.connection.kind, "disconnected", "never ended beside a connection still coming back");
  });

  it("tells whoever paces a reply by its voice when a held reply is let go of, though the state is the same", async () => {
    router.serve("POST", "/v1/agents/sessions", { status: 201, body: { ...WRITTEN, call_id: "sess_1" } });
    const [session, connection] = await opened();
    // Two replies known to be coming on the call, each held for its voice.
    connection.send({ type: "response_delta", turn_id: "t1", text: "Hi" });
    connection.send({ type: "response_delta", turn_id: "t2", text: "Yo" });
    await until(() => session.state.getLatestValue().isAwaitingSpeech);
    let told = 0;
    session.speech.subscribe(() => told++);
    const state = values(session);

    // The first turns out to say nothing, and is let go of; the second is still held.
    connection.send({ type: "responded", turn_id: "t1", text: "" });
    await until(() => session.speech.heard("t1") === undefined, "the reply was never let go of");

    assert.equal(session.state.getLatestValue().isAwaitingSpeech, true);
    assert.ok(told > 0, "a page showing the reply as nothing heard yet would never show it");
    assert.ok(state.every((each) => each.speech === undefined), "nothing in the state says so");
    await session.close();
  });

  describe("when who is signed in changes", () => {
    async function openedAs(user: string): Promise<[Client, Session, Connection]> {
      const page = new Client({ url: router.url, customerId: "local", maxRetries: 0 });
      await page.setUser({ id: user, name: "John" }, `token-for-${user}`);
      const opening = Session.open(page, {}, { reconnect: QUICK });
      const connection = await router.socket();
      return [page, await opening, connection];
    }

    it("says who the client acts for, and when that changes", async () => {
      const page = new Client({ url: router.url, customerId: "local" });
      const seen: (string | undefined)[] = [];
      page.state.subscribeWithSelector(
        ({ user }) => ({ user }),
        ({ user }) => seen.push(user?.id),
      );

      await page.setUser({ id: "john", name: "John" }, "token-for-john");
      const john = page.state.getLatestValue().user;
      await page.setUser({ id: "john", name: "John" }, "another-token-for-john");
      // Changed on the backend itself, not through the client.
      await page.backend.setUser("jane", "token-for-jane");
      page.clearUser();

      assert.deepEqual(john, { id: "john", name: "John" });
      assert.deepEqual(seen, [undefined, "john", "john", "jane", undefined]);
    });

    it("says only an id for a client given no more than that", () => {
      const backend = new Client({ url: router.url, apiKey: "key", apiSecret: "secret", userId: "john" });
      assert.deepEqual(backend.state.getLatestValue().user, { id: "john" });
      assert.equal(new Client({ url: router.url, customerId: "local" }).state.getLatestValue().user, undefined);
    });

    it("lets go of a session opened as the person who signed out, without ending their conversation", async () => {
      const [page, session, connection] = await openedAs("john");
      const closed = new Promise<void>((resolve) => connection.socket.once("close", () => resolve()));

      page.clearUser();
      await session.wait();
      await closed;

      assert.deepEqual(session.state.getLatestValue().connection, { kind: "disconnected", reason: "signed_out" });
      assert.equal(isLive(session.state.getLatestValue()), false);
      assert.equal(router.requestsTo("POST", "/v1/agents/sessions/sess_1/stop").length, 0, "it goes on for their other devices");
    });

    it("lets go when somebody else signs in, and of one nothing watches too", async () => {
      const [page, session] = await openedAs("john");
      const unwatched = await Session.open(page, {}, { watch: false });

      await page.setUser({ id: "jane" }, "token-for-jane");
      await session.wait();

      assert.deepEqual(session.state.getLatestValue().connection, { kind: "disconnected", reason: "signed_out" });
      assert.deepEqual(unwatched.state.getLatestValue().connection, { kind: "disconnected", reason: "signed_out" });
    });

    it("follows who is signed in where there is no WeakRef, as on Hermes", async () => {
      const page = new Client({ url: router.url, customerId: "local" });
      const global = globalThis as { WeakRef?: unknown };
      const weakRef = global.WeakRef;
      const told: string[] = [];
      // Only the client is asked here: Node's own fetch needs WeakRef.
      delete global.WeakRef;
      try {
        page.onUser({ followUser: (userId) => told.push(userId) });
        await page.setUser({ id: "john" }, "token-for-john");
        page.clearUser();
      } finally {
        global.WeakRef = weakRef;
      }
      assert.deepEqual(told, ["john", ""]);
    });

    it("lets go of a session nothing watches when it is detached, so nothing holds it after", async () => {
      const page = new Client({ url: router.url, customerId: "local", maxRetries: 0 });
      await page.setUser({ id: "john" }, "token-for-john");
      const session = await Session.open(page, {}, { watch: false });

      await session.detach();

      assert.deepEqual(session.state.getLatestValue().connection, { kind: "disconnected", reason: "detached" });
      // Signing out tells it nothing more: it has stopped following who is signed in.
      page.clearUser();
      assert.deepEqual(session.state.getLatestValue().connection, { kind: "disconnected", reason: "detached" });
    });

    it("hands out no channel or call of a session let go of before its person signed out", async () => {
      const [page, session] = await openedAs("john");
      await session.detach();

      await page.setUser({ id: "jane" }, "token-for-jane");

      await assert.rejects(session.chat(), /opened as john, who has since signed out/);
      await assert.rejects(session.video(), /opened as john, who has since signed out/);
    });

    it("keeps a session when the same person hands over a new token", async () => {
      const [page, session, connection] = await openedAs("john");

      await page.setUser({ id: "john" }, "another-token-for-john");
      connection.send({ type: "heard", text: "Still here" });
      await until(() => session.state.getLatestValue().turns.length === 1);

      assert.equal(isLive(session.state.getLatestValue()), true);
      await session.close();
    });

    it("leaves a session opened by a client that named nobody, such as a backend's", async () => {
      const backend = new Client({ url: router.url, customerId: "local", maxRetries: 0 });
      const opening = Session.open(backend, {}, { reconnect: QUICK });
      await router.socket();
      const session = await opening;

      await backend.setUser({ id: "john" }, "token-for-john");

      assert.equal(isLive(session.state.getLatestValue()), true);
      await session.close();
    });
  });

  describe("after a socket came back", () => {
    /** A session that said `t1` was being answered, then lost its socket. */
    async function dropped(): Promise<Session> {
      const [session, first] = await opened();
      first.send({ type: "resumed", cursor: "e1.0", complete: true });
      first.send({ type: "responding", turn_id: "t1", cursor: "e1.1" });
      await until(() => session.state.getLatestValue().activity.kind === "responding");
      first.socket.terminate();
      return session;
    }

    it("publishes what it missed as one value, and tells of its events after", async () => {
      const session = await dropped();
      const second = await router.socket();
      await until(() => session.state.getLatestValue().connection.kind === "connected");
      const seen = values(session);
      const told: [string, string | undefined, boolean][] = [];
      for (const kind of ["resumed", "response_delta", "responded"]) {
        session.on(kind, () => {
          const { turns, connection } = session.state.getLatestValue();
          told.push([kind, turns[0]?.text, connection.kind === "connected" && connection.resumed?.complete === true]);
        });
      }

      second.send({ type: "resumed", cursor: "e1.4", complete: true });
      second.send({ type: "response_delta", turn_id: "t1", text: "Lunch ", cursor: "e1.2" });
      second.send({ type: "response_delta", turn_id: "t1", text: "at noon.", cursor: "e1.3" });
      second.send({ type: "responded", turn_id: "t1", text: "Lunch at noon.", cursor: "e1.4" });
      await until(() => session.state.getLatestValue().turns[0]?.done === true);

      // A page would otherwise replay, in a blink, everything said while the socket was away.
      assert.deepEqual(seen.map((state) => [state.turns[0]?.text, state.activity.kind]), [["Lunch at noon.", "idle"]]);
      assert.deepEqual(told, [
        ["resumed", "Lunch at noon.", true],
        ["response_delta", "Lunch at noon.", true],
        ["response_delta", "Lunch at noon.", true],
        ["responded", "Lunch at noon.", true],
      ]);

      // What comes after it is told a frame at a time again.
      second.send({ type: "heard", text: "Thanks", cursor: "e1.5" });
      await until(() => session.state.getLatestValue().turns.length === 2);
      assert.equal(seen.length, 2);
      await session.close();
    });

    it("shows what it has after a moment when the last of what it missed never comes", async () => {
      const session = await dropped();
      const second = await router.socket();
      await until(() => session.state.getLatestValue().connection.kind === "connected");

      second.send({ type: "resumed", cursor: "e1.9", complete: true });
      second.send({ type: "response_delta", turn_id: "t1", text: "Lunch ", cursor: "e1.2" });

      await until(() => session.state.getLatestValue().turns[0]?.text === "Lunch ", "what arrived was never shown");
      await session.close();
    });

    it("shows what it has when the socket drops again part way through", async () => {
      const session = await dropped();
      const second = await router.socket();
      await until(() => session.state.getLatestValue().connection.kind === "connected");
      const seen = values(session);

      second.send({ type: "resumed", cursor: "e1.9", complete: true });
      second.send({ type: "response_delta", turn_id: "t1", text: "Lunch ", cursor: "e1.2" });
      await new Promise((resolve) => setTimeout(resolve, 20));
      second.socket.terminate();
      await until(() => session.state.getLatestValue().connection.kind === "reconnecting");

      assert.equal(seen[0]?.turns[0]?.text, "Lunch ", "before it says it is away again");
      assert.equal(seen[0]?.connection.kind, "connected");
      await session.close();
    });

    it("tells a reader reading along every event of a whole replay and what follows it, rather than taking it to have fallen behind", async () => {
      const session = await dropped();
      const second = await router.socket();
      await until(() => session.state.getLatestValue().connection.kind === "connected");
      const kinds: string[] = [];
      let failure: unknown;
      const reading = (async () => {
        try {
          for await (const event of session.events()) {
            kinds.push(event.kind);
            if (event.kind === "heard" && event.frame["cursor"] === "e1.260") return;
          }
        } catch (cause) {
          failure = cause;
        }
      })();

      // The router replays as much as it keeps, 256 frames.
      second.send({ type: "resumed", cursor: "e1.257", complete: true });
      // Then live frames, straight after: the reader has not yet had the chance to read the replay.
      for (let seq = 2; seq <= 260; seq++) {
        second.send({ type: "heard", text: `line ${seq}`, cursor: `e1.${seq}` });
      }
      await reading;

      assert.equal(failure, undefined);
      assert.equal(kinds.filter((kind) => kind === "heard").length, 259);
      await session.close();
    });

    it("still finds a reader that reads nothing behind, however many replays it is handed", async () => {
      const session = await dropped();
      const second = await router.socket();
      await until(() => session.state.getLatestValue().connection.kind === "connected");
      // A loop that took the first event and then stopped reading.
      const reader = session.events();
      const first = reader.next();
      let failure: unknown;
      let read = 0;

      // Two whole replays and the live frames after each, without it reading any of them.
      second.send({ type: "resumed", cursor: "e1.257", complete: true });
      for (let seq = 2; seq <= 260; seq++) second.send({ type: "heard", text: `line ${seq}`, cursor: `e1.${seq}` });
      await until(() => session.state.getLatestValue().turns.length >= 259);
      second.socket.terminate();
      const third = await router.socket();
      await until(() => session.state.getLatestValue().connection.kind === "connected");
      third.send({ type: "resumed", cursor: "e1.516", complete: true });
      for (let seq = 261; seq <= 520; seq++) third.send({ type: "heard", text: `line ${seq}`, cursor: `e1.${seq}` });
      await until(() => session.state.getLatestValue().turns.length >= 519);
      // Ended, so a reader that was never found behind reads what it holds and stops.
      await session.close();

      await first;
      try {
        for (;;) {
          const next = await reader.next();
          if (next.done) break;
          read += 1;
        }
      } catch (cause) {
        failure = cause;
      }
      assert.ok(failure instanceof EventsOverrunError, "behind, rather than holding all of it");
      assert.ok(read <= 2 * 256, `held ${read}, no more than a replay over the bound`);
    });

    it("publishes what an incomplete resume still sent as one value", async () => {
      const session = await dropped();
      const second = await router.socket();
      await until(() => session.state.getLatestValue().connection.kind === "connected");
      const seen = values(session);

      // The router kept only the last two of what was missed.
      second.send({ type: "resumed", cursor: "e1.9", complete: false });
      second.send({ type: "heard", text: "one", cursor: "e1.8" });
      second.send({ type: "heard", text: "two", cursor: "e1.9" });
      await until(() => session.state.getLatestValue().turns.filter((turn) => turn.speaker === "participant").length === 2);

      assert.equal(seen.length, 1);
      await session.close();
    });

    it("publishes at once when it missed nothing", async () => {
      const session = await dropped();
      const second = await router.socket();
      await until(() => session.state.getLatestValue().connection.kind === "connected");

      second.send({ type: "resumed", cursor: "e1.1", complete: true });
      second.send({ type: "response_delta", turn_id: "t1", text: "Lunch ", cursor: "e1.2" });
      second.send({ type: "response_delta", turn_id: "t1", text: "at noon.", cursor: "e1.3" });
      const seen = values(session);
      await until(() => session.state.getLatestValue().turns[0]?.text === "Lunch at noon.");

      assert.ok(seen.length >= 1 && seen.every((state) => state.turns[0]?.text !== undefined));
      const texts = new Set(seen.map((state) => state.turns[0]?.text));
      assert.ok(texts.has("Lunch "), "a frame at a time, as it is written");
      await session.close();
    });
  });
});
