import assert from "node:assert/strict";
import { afterEach, beforeEach, describe, it } from "node:test";

import { AgentSessionState } from "../src/chat.js";
import { Client, Tools } from "../src/index.js";
import { VoiceState, type VoiceStateValue } from "../src/video.js";
import { TestRouter, type Connection } from "./router.js";
import { QUERY_PATH, channelPage, chatClient, until } from "./stream-chat.js";

const SESSIONS = "/v1/agents/sessions";
const VOICE = "/v1/agents/sessions/sess_1/voice";

/** The support agent's session in writing, held in the channel `agent:support-1`. */
const WRITTEN = {
  id: "sess_1",
  conversation_id: "agent:support-1",
  user_id: "agent_user",
  agent_id: "support",
  state: "live",
  created_at: "2026-01-01T00:00:00Z",
};

/** The same session with the agent on its call. */
const ON_CALL = { ...WRITTEN, call_id: "sess_1", call_type: "agent" };

/** An observable with a current value, the shape the Video SDK's call state has. */
class Subject<T> {
  private readonly listeners = new Set<(value: T) => void>();
  constructor(private value: T) {}
  subscribe(listener: (value: T) => void): { unsubscribe(): void } {
    this.listeners.add(listener);
    listener(this.value);
    return { unsubscribe: () => this.listeners.delete(listener) };
  }
  next(value: T): void {
    this.value = value;
    this.listeners.forEach((listener) => listener(value));
  }
}

type Participant = { userId: string; isSpeaking: boolean; audioLevel?: number };

/** A Stream call that records what was done to it. */
function fakeCall(log: string[]) {
  return {
    type: "agent",
    id: "sess_1",
    camera: {
      selectDirection: async () => undefined,
      async enable() {
        log.push("camera.on");
        this.state.status$.next("enabled");
      },
      async disable() {
        this.state.status$.next("disabled");
      },
      state: { mediaStream$: new Subject<unknown>(undefined), status$: new Subject<string | undefined>(undefined) },
    },
    microphone: {
      async enable() {
        log.push("mic.on");
        this.state.status$.next("enabled");
      },
      async disable() {
        log.push("mic.off");
        this.state.status$.next("disabled");
      },
      state: { status$: new Subject<string | undefined>(undefined) },
    },
    join: async () => void log.push("join"),
    leave: async () => void log.push("leave"),
    state: {
      callingState: "joined",
      remoteParticipants$: new Subject<Participant[]>([]),
      localParticipant$: new Subject<{ isSpeaking: boolean; audioLevel?: number } | undefined>(undefined),
    },
  };
}

type FakeCall = ReturnType<typeof fakeCall>;

function refunds(): Tools {
  return new Tools().register({
    name: "refund",
    description: "Refund an order",
    parameters: { type: "object", properties: {} },
    approval: { title: "Refund it?" },
    run: () => "refunded",
  });
}

describe("VoiceState", () => {
  let router: TestRouter;
  let api: Client;
  let log: string[];
  let calls: FakeCall[];
  let closing: (() => Promise<void>)[];

  beforeEach(async () => {
    router = await TestRouter.start();
    api = new Client({ url: router.url, customerId: "local", maxRetries: 0 });
    router.serve("POST", SESSIONS, { status: 201, body: WRITTEN });
    router.serve("POST", VOICE, { body: ON_CALL });
    router.serve("DELETE", VOICE, { body: WRITTEN });
    router.serve("POST", QUERY_PATH, channelPage([]));
    log = [];
    calls = [];
    api.use({
      chat: (await chatClient(router.url)) as never,
      video: {
        streamClient: { userID: "john" },
        call: () => {
          const call = fakeCall(log);
          calls.push(call);
          return call;
        },
        disconnectUser: async () => undefined,
      } as never,
    });
    closing = [];
  });

  afterEach(async () => {
    for (const close of closing.splice(0)) {
      await close();
    }
    await router.stop();
  });

  /** A conversation with the support agent, open, and its voice. */
  async function opened(tools?: Tools) {
    const state = AgentSessionState.create(api.agent("support"), tools ? { tools } : {});
    closing.push(() => state.close());
    const connection = await router.socket();
    await until(() => state.state.getLatestValue().connection.kind === "ready", "the session never opened");
    const voice = VoiceState.forSession(state);
    const value = (): VoiceStateValue => voice.state.getLatestValue();
    return { state, connection, voice, value };
  }

  /** Starts the call, and has the agent show up on it. */
  async function onCall(voice: VoiceState, value: () => VoiceStateValue, connection: Connection) {
    voice.start();
    await until(() => value().isCallJoined, "this device never joined the call");
    calls[0]!.state.remoteParticipants$.next([{ userId: "agent_user", isSpeaking: false }]);
    // The router says the agent joined, as it does once it is on the call.
    connection.send({ type: "joined", on_call: true });
  }

  it("puts the agent on the session's call and joins it, then takes it back to writing on hang-up", async () => {
    const { voice, value, state } = await opened();
    assert.equal(value().phase.kind, "idle");

    voice.start();
    assert.equal(value().phase.kind, "connecting");
    assert.equal(value().isActive, true);
    await until(() => value().isCallJoined, "this device never joined the call");
    assert.equal(router.requestsTo("POST", VOICE).length, 1, "the agent was put on the call");
    assert.equal(value().phase.kind, "ready");
    assert.equal(value().call, calls[0] as unknown);
    assert.deepEqual(log, ["mic.on", "join"]);

    voice.hangUp();
    assert.deepEqual([value().phase.kind, value().isCallJoined, value().call], ["idle", false, undefined]);
    await until(() => router.requestsTo("DELETE", VOICE).length === 1, "the agent was never taken off the call");
    assert.ok(log.includes("leave"));
    // The session says so once the router's answer is read, which can come after the request.
    await until(
      () => state.state.getLatestValue().session?.state.getLatestValue().isOnCall === false,
      "the session never said the agent left the call",
    );
  });

  it("turns the camera on and off on the call", async () => {
    const { voice, value } = await opened();
    voice.start();
    await until(() => value().isCallJoined, "this device never joined the call");
    assert.equal(value().isCameraEnabled, false);

    voice.setCameraEnabled(true);
    await until(() => value().isCameraEnabled, "the camera never showed on");
    assert.ok(log.includes("camera.on"));

    voice.hangUp();
    assert.equal(value().isCameraEnabled, false, "a call that is over films nothing");
  });

  it("is the same voice for one state each time", async () => {
    const { state, voice } = await opened();
    assert.equal(VoiceState.forSession(state), voice);
  });

  it("leaves the call and takes the agent off it when the state closes", async () => {
    const { state, voice, value } = await opened();
    voice.start();
    await until(() => value().isCallJoined, "this device never joined the call");

    await state.close();

    assert.ok(log.includes("leave"), "the call was left");
    assert.equal(router.requestsTo("DELETE", VOICE).length, 1, "the agent was taken off the call before the session closed");
  });

  it("hangs up when voice is stopped elsewhere, without stopping it again", async () => {
    const { voice, value, connection } = await opened();
    await onCall(voice, value, connection);

    connection.send({ type: "joined", on_call: false });
    await until(() => value().phase.kind === "idle", "the call was never hung up");
    await until(() => log.includes("leave"), "the call was never left");
    assert.equal(router.requestsTo("DELETE", VOICE).length, 0, "voice was off already");
  });

  it("hangs up and takes the agent off the call when the agent leaves it by itself", async () => {
    const { voice, value, connection } = await opened();
    await onCall(voice, value, connection);

    calls[0]!.state.remoteParticipants$.next([]);

    await until(() => value().phase.kind === "idle", "the call was never hung up");
    await until(() => router.requestsTo("DELETE", VOICE).length === 1, "the agent was never taken off the call");
  });

  it("stays on a call whose participants go while it reconnects", async () => {
    const { voice, value, connection } = await opened();
    await onCall(voice, value, connection);

    calls[0]!.state.callingState = "reconnecting";
    calls[0]!.state.remoteParticipants$.next([]);
    await new Promise((resolve) => setImmediate(resolve));
    calls[0]!.state.callingState = "joined";
    calls[0]!.state.remoteParticipants$.next([{ userId: "agent_user", isSpeaking: false }]);
    await new Promise((resolve) => setImmediate(resolve));

    assert.equal(value().isCallJoined, true);
    assert.equal(router.requestsTo("DELETE", VOICE).length, 0);
  });

  it("shows the session ending under the call, rather than hanging up to idle", async () => {
    const { voice, value, connection } = await opened();
    await onCall(voice, value, connection);

    // The router ended the session, the agent off its call with it, and the socket drops.
    router.serve("GET", "/v1/agents/sessions/sess_1", { body: { ...WRITTEN, state: "ended" } });
    connection.socket.terminate();

    await until(() => value().phase.kind === "failed", "the session ending never showed");
    assert.equal(value().error?.kind, "call");
  });

  it("says a tool's answer was not sent when the call no longer waits on this socket", async () => {
    const { voice, value, connection, state } = await opened(refunds());
    await onCall(voice, value, connection);
    connection.send({ type: "tool_call", id: "call_1", name: "refund", arguments: "{}" });
    await until(() => value().pendingApproval !== undefined, "the question never showed");
    const session = state.state.getLatestValue().session!;
    session.asks = () => false;

    voice.decideTool("call_1", true);

    assert.deepEqual(
      [value().pendingApproval?.isSending, value().pendingApproval?.failed],
      [false, true],
      "the person can answer again",
    );
  });

  it("starts nothing once closed, nor once its session was ended", async () => {
    const { state, voice, value } = await opened();
    voice.start();
    await until(() => value().isCallJoined, "this device never joined the call");
    voice.end();
    assert.equal(value().canStart, false);
    voice.start();
    assert.equal(value().phase.kind, "idle", "an ended session's voice starts no call");

    await state.close();
    assert.equal(value().canStart, false);
  });

  it("does not hang up for somebody else coming or going before the agent arrives", async () => {
    const { voice, value } = await opened();
    voice.start();
    await until(() => value().isCallJoined, "this device never joined the call");

    calls[0]!.state.remoteParticipants$.next([{ userId: "someone", isSpeaking: false }]);
    calls[0]!.state.remoteParticipants$.next([]);
    await new Promise((resolve) => setTimeout(resolve, 20));

    assert.equal(value().isCallJoined, true);
    assert.equal(router.requestsTo("DELETE", VOICE).length, 0);
  });

  it("fails when the agent cannot be put on the call, and joins once started again", async () => {
    router.serve("POST", VOICE, { status: 409, body: { error: { message: "busy", type: "conflict", code: "conflict" } } });
    const { voice, value } = await opened();

    voice.start();
    await until(() => value().phase.kind === "failed", "the failure never showed");
    assert.equal(value().error?.kind, "call");
    assert.equal(value().isActive, false);
    assert.equal(calls.length, 0, "no call was joined");

    router.serve("POST", VOICE, { body: ON_CALL });
    voice.start();
    assert.equal(value().error, undefined, "starting again clears what failed");
    await until(() => value().isCallJoined, "this device never joined the call");
  });

  it("joins nothing when hung up while the agent is being put on the call, and takes the agent back off", async () => {
    let answer: () => void = () => undefined;
    const held = new Promise<void>((resolve) => {
      answer = resolve;
    });
    router.serve("POST", VOICE, async () => {
      await held;
      return { body: ON_CALL };
    });
    const { voice, value } = await opened();

    voice.start();
    await until(() => router.requestsTo("POST", VOICE).length === 1, "the agent was never put on the call");
    voice.hangUp();
    answer();

    await until(() => router.requestsTo("DELETE", VOICE).length === 1, "the agent was left on the call");
    assert.equal(calls.length, 0, "no call was joined");
    assert.equal(value().phase.kind, "idle");
  });

  it("shows a tool's question, and that its answer is on its way, until it is answered", async () => {
    const { voice, value, connection } = await opened(refunds());
    await onCall(voice, value, connection);

    connection.send({ type: "tool_call", id: "call_1", name: "refund", arguments: "{}" });
    await until(() => value().pendingApproval !== undefined, "the question never showed");
    assert.equal(value().pendingApproval?.request.id, "call_1");

    voice.decideTool("call_1", true);

    assert.equal(value().pendingApproval, undefined, "answered, it is no longer asked");
    assert.deepEqual(await connection.next(), { type: "tool_approval", tool_call_id: "call_1", allowed: true });
  });

  it("shows the tools the agent calls on the call until it starts to talk, then only those running or failed", async () => {
    const { voice, value, connection, state } = await opened();
    const call = (id: string, turn: string) => ({ tool_call_id: id, tool: "look_up_order", turn_id: turn, started_at: "2026-01-01T00:00:00Z" });
    const turns = () => state.state.getLatestValue().session?.state.getLatestValue().turns ?? [];
    // Answered in writing before the call: the chat shows that call, not the call screen.
    connection.send({ type: "responding", turn_id: "t0" });
    connection.send({ type: "tool_call.started", ...call("c0", "t0"), status: "in_progress" });
    await until(() => turns().some((turn) => turn.id === "t0"), "the written answer never arrived");
    await onCall(voice, value, connection);
    assert.deepEqual(value().toolCalls, []);

    connection.send({ type: "heard", text: "Where is my order?" });
    connection.send({ type: "responding", turn_id: "t1" });
    connection.send({ type: "tool_call.started", ...call("c1", "t1"), status: "in_progress" });
    await until(() => value().toolCalls.length === 1, "the call never showed");
    assert.deepEqual([value().toolCalls[0]?.id, value().toolCalls[0]?.status], ["c1", "running"]);
    connection.send({ type: "tool_call.finished", ...call("c1", "t1"), status: "success", duration_ms: 840 });
    await until(() => value().toolCalls[0]?.status === "completed", "the call never ended");
    // Done, while the agent has said nothing yet: it stays, as it ended.
    assert.deepEqual(
      value().toolCalls.map((shown) => [shown.id, shown.status, shown.durationMs]),
      [["c1", "completed", 840]],
    );

    // As on a call: the agent says it is on it as it calls the next tool.
    connection.send({ type: "response_delta", turn_id: "t1", text: "Just a second." });
    connection.send({ type: "tool_call.started", ...call("c2", "t1"), status: "in_progress" });
    await until(
      () => value().toolCalls.map((shown) => `${shown.id} ${shown.status}`).join() === "c2 running",
      "the done call stayed once the agent talked, or the running one never showed",
    );
    connection.send({ type: "tool_call.finished", ...call("c2", "t1"), status: "success", duration_ms: 300 });
    await until(() => value().toolCalls.length === 0, "the call stayed once it ended while the agent talked");

    // The router counts the agent on the answer while it talks, so the turn ends with work still
    // pending, and the answer is a turn that carries it on.
    connection.send({ type: "responded", turn_id: "t1", text: "Just a second.", pending_work: true });
    connection.send({ type: "responding", turn_id: "t2", continues: "t1" });
    connection.send({ type: "response_delta", turn_id: "t2", text: "It ships today." });
    await until(() => turns().some((turn) => turn.id === "t2" && turn.text !== ""), "the answer never began");
    assert.deepEqual(value().toolCalls, []);

    // A failure stays once the agent talks: it says what went wrong, and a call has no reply to
    // show it on later.
    connection.send({ type: "tool_call.started", ...call("c3", "t2"), status: "in_progress" });
    connection.send({ type: "tool_call.finished", ...call("c3", "t2"), status: "failed", error: "Orders are down", duration_ms: 90 });
    await until(
      () => value().toolCalls.map((shown) => `${shown.id} ${shown.status} ${shown.detail}`).join() === "c3 failed Orders are down",
      "the failed call went once it ended while the agent talked",
    );
  });

  it("shows a failure of the agent's while the call stays up, until the agent hears again", async () => {
    const { voice, value, connection } = await opened();
    await onCall(voice, value, connection);

    connection.send({ type: "error", error: "stt down", context: "stt" });
    await until(() => value().error !== undefined, "the failure never showed");
    const error = value().error;
    assert.equal(error?.kind === "agent" ? error.failure.context : error?.kind, "stt");
    assert.equal(value().isCallJoined, true);
    assert.notEqual(value().phase.kind, "failed");

    connection.send({ type: "heard", text: "Hello" });
    await until(() => value().error === undefined, "the failure never cleared");
  });

  it("speaks while the agent is heard on the call, after the phase settles", async () => {
    const { voice, value, connection } = await opened();
    await onCall(voice, value, connection);

    calls[0]!.state.remoteParticipants$.next([{ userId: "agent_user", isSpeaking: true }]);

    await until(() => value().phase.kind === "speaking", "the agent never showed speaking");
    calls[0]!.state.remoteParticipants$.next([{ userId: "agent_user", isSpeaking: false }]);
    await until(() => value().phase.kind === "ready", "the agent never went back to ready");
  });

  it("moves with the levels the call reports, without Web Audio to measure the tracks", async () => {
    const { voice, value, connection } = await opened();
    await onCall(voice, value, connection);

    calls[0]!.state.remoteParticipants$.next([{ userId: "agent_user", isSpeaking: true, audioLevel: 0.3 }]);
    await until(() => value().phase.kind === "speaking", "the agent never showed speaking");
    assert.equal(voice.audioLevel(), 0.3);

    calls[0]!.state.remoteParticipants$.next([{ userId: "agent_user", isSpeaking: false, audioLevel: 0 }]);
    calls[0]!.state.localParticipant$.next({ isSpeaking: true, audioLevel: 0.6 });
    await until(() => value().phase.kind === "listening", "the person was never shown talking");
    assert.equal(voice.audioLevel(), 0.6);
  });

  it("hears only the agent as the agent, not somebody else speaking on the call", async () => {
    const { voice, value, connection } = await opened();
    await onCall(voice, value, connection);

    calls[0]!.state.remoteParticipants$.next([
      { userId: "guest", isSpeaking: true },
      { userId: "agent_user", isSpeaking: false },
    ]);
    // Longer than the phase takes to settle on the agent speaking.
    await new Promise((resolve) => setTimeout(resolve, 1000));
    assert.notEqual(value().phase.kind, "speaking", "the guest's voice was taken for the agent's");

    calls[0]!.state.remoteParticipants$.next([
      { userId: "guest", isSpeaking: false },
      { userId: "agent_user", isSpeaking: true },
    ]);
    await until(() => value().phase.kind === "speaking", "the agent never showed speaking");
  });

  it("is a preview for a preview's state, which starts listening and hangs up to idle", async () => {
    const decided: [string, boolean][] = [];
    const voice = VoiceState.preview({ phase: { kind: "idle" }, onDecideTool: (id, allowed) => decided.push([id, allowed]) });
    assert.equal(voice.state.getLatestValue().isActive, false);

    voice.start();
    assert.deepEqual([voice.state.getLatestValue().phase.kind, voice.state.getLatestValue().isCallJoined], ["listening", true]);
    assert.equal(voice.audioLevel(), 0.55);
    voice.decideTool("call_1", false);
    voice.hangUp();

    assert.deepEqual([voice.state.getLatestValue().phase.kind, voice.audioLevel()], ["idle", undefined]);
    assert.deepEqual(decided, [["call_1", false]]);
    assert.equal(VoiceState.forSession(AgentSessionState.preview()).state.getLatestValue().phase.kind, "speaking");
  });
});
