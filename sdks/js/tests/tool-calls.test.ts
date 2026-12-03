import assert from "node:assert/strict";
import { afterEach, beforeEach, describe, it } from "node:test";

import { createElement } from "react";

import { Client, Session, toolCallTitle, turnToolCalls, type Schemas, type SessionEvent, type SessionState } from "../src/index.js";
import { useStateStore, useToolCall, useTurnToolCalls } from "../src/react.js";
import { SessionFold } from "../src/session-state.js";
import { mounted } from "./mounted.js";
import { TestRouter, type Connection } from "./router.js";

const started = {
  type: "tool_call.started",
  tool_call_id: "call-1",
  tool: "book_flight",
  turn_id: "turn-1",
  display_title: "Booking your flight",
  status: "waiting",
  started_at: "2026-11-18T12:00:00Z",
  duration_ms: 0,
};

/** The calls a session's state holds after `frames`. */
function callsAfter(...frames: Record<string, unknown>[]): SessionState["toolCalls"] {
  const fold = new SessionFold({ session: { id: "s1" } as Schemas["Session"], connection: { kind: "connected" } });
  for (const frame of frames) {
    fold.apply({ type: "frame", frame });
  }
  return fold.state.toolCalls;
}

describe("a session's tool calls", () => {
  it("reads one turn's calls in the order it called them, as last reported, without React", () => {
    const fold = new SessionFold({ session: { id: "s1" } as Schemas["Session"], connection: { kind: "connected" } });
    for (const frame of [
      { type: "responding", turn_id: "t1" },
      { ...started, turn_id: "t1", tool_call_id: "b", tool: "search_flights", status: "in_progress" },
      { type: "responding", turn_id: "t2" },
      { ...started, turn_id: "t2", tool_call_id: "elsewhere", status: "in_progress" },
      { ...started, turn_id: "t1", tool_call_id: "a", status: "in_progress" },
      { ...started, type: "tool_call.finished", turn_id: "t1", tool_call_id: "b", tool: "search_flights", status: "success" },
    ]) {
      fold.apply({ type: "frame", frame });
    }
    const { state } = fold;
    const [reply, other] = state.turns;

    assert.deepEqual(
      turnToolCalls(state, reply!).map((call) => [call.tool_call_id, call.status]),
      [
        ["b", "success"],
        ["a", "in_progress"],
      ],
    );
    assert.deepEqual(turnToolCalls(state, other!).map((call) => call.tool_call_id), ["elsewhere"]);
  });

  it("keeps the last state of each call, in the order they started", () => {
    const calls = callsAfter(
      started,
      { ...started, tool_call_id: "call-2", tool: "search_flights", status: "in_progress" },
      {
        ...started,
        type: "tool_call.finished",
        status: "success",
        duration_ms: 1200,
        approved_at: "2026-11-18T12:00:00.400Z",
        cursor: "s.4",
      },
    );

    assert.deepEqual([...calls.keys()], ["call-1", "call-2"]);
    assert.deepEqual(calls.get("call-1"), {
      type: "tool_call.finished",
      tool_call_id: "call-1",
      tool: "book_flight",
      turn_id: "turn-1",
      display_title: "Booking your flight",
      status: "success",
      started_at: "2026-11-18T12:00:00Z",
      duration_ms: 1200,
      approved_at: "2026-11-18T12:00:00.400Z",
      summary: "",
    });
    assert.equal(calls.get("call-2")?.status, "in_progress");
  });

  it("titles a call by its tool's display title, or its name without one", () => {
    const calls = callsAfter(started, { ...started, tool_call_id: "call-2", tool: "list_issues", display_title: "" });

    assert.equal(toolCallTitle(calls.get("call-1")!), "Booking your flight");
    assert.equal(toolCallTitle(calls.get("call-2")!), "list_issues");
  });

  it("titles a running or waiting call by its last update, and a finished one by its display title", () => {
    const titled = (frame: Record<string, unknown>) => toolCallTitle(callsAfter({ ...started, ...frame }).get("call-1")!);
    const update = { type: "tool_call.progress", status: "in_progress", progress: "Comparing 40 flights" };

    assert.equal(titled(update), "Comparing 40 flights");
    assert.equal(titled({ progress: "Book the 9:40 to Lisbon?" }), "Book the 9:40 to Lisbon?");
    assert.equal(titled({ ...update, type: "tool_call.finished", status: "success" }), "Booking your flight");
    assert.equal(titled({ ...update, progress: "" }), "Booking your flight");
  });

  it("keeps a call's custom data, and none for a frame without it", () => {
    const calls = callsAfter(
      { ...started, status: "success", type: "tool_call.finished", custom: { cheapest: 129 } },
      { ...started, tool_call_id: "call-2", custom: ["not", "an", "object"] },
    );

    assert.deepEqual(calls.get("call-1")?.custom, { cheapest: 129 });
    assert.equal(calls.get("call-2")?.custom, undefined);
  });

  it("leaves the map alone for frames about no call's state", () => {
    const before = callsAfter(started);
    const after = callsAfter(
      started,
      { type: "responding", turn_id: "turn-1" },
      { type: "tool_call.progress", status: "in_progress" },
      { type: "tool_updated", id: "call-9", text: "a call nobody heard begin" },
    );

    assert.deepEqual([...after.entries()], [...before.entries()]);
  });
});

const picked = ({ toolCalls }: SessionState) => ({ toolCalls });

describe("session.state and session.on", () => {
  let router: TestRouter;
  let api: Client;

  beforeEach(async () => {
    router = await TestRouter.start();
    api = new Client({ url: router.url, customerId: "local" });
    router.serve("POST", "/v1/agents/sessions", {
      status: 201,
      body: {
        id: "sess_1",
        call_id: "sess_1",
        call_type: "agent",
        user_id: "john",
        agent_id: "john",
        state: "live",
        created_at: "2026-01-01T00:00:00Z",
      },
    });
  });

  afterEach(async () => {
    await router.stop();
  });

  async function opened(): Promise<[Session, Connection]> {
    const opening = Session.open(api, { start_voice: true });
    const connection = await router.socket();
    return [await opening, connection];
  }

  /** Reads events until one of kind arrives. */
  async function until(session: Session, kind: string): Promise<void> {
    for await (const event of session.events()) {
      if (event.kind === kind) {
        return;
      }
    }
  }

  it("keeps each call's latest state, and a handler hears its kind until it is turned off", async () => {
    const [session, connection] = await opened();
    const heard: string[] = [];
    let finished = 0;
    const off = session.on("tool_call.progress", (event: SessionEvent) => {
      heard.push(String(event.frame["progress"]));
      off();
    });
    // A handler is told once the state holds what its frame changed, so it can read it there.
    const statusWhenTold: (string | undefined)[] = [];
    session.on("tool_call.finished", () => {
      finished++;
      statusWhenTold.push(session.state.getLatestValue().toolCalls.get("call-1")?.status);
    });

    connection.send({ ...started, status: "in_progress" });
    connection.send({ ...started, type: "tool_call.progress", status: "in_progress", progress: "Searching for flights" });
    connection.send({ ...started, type: "tool_call.progress", status: "in_progress", progress: "Comparing prices" });
    connection.send({ ...started, type: "tool_call.finished", status: "failed", error: "the airline is down" });
    await until(session, "tool_call.finished");

    assert.deepEqual(heard, ["Searching for flights"]);
    assert.equal(finished, 1);
    assert.deepEqual(statusWhenTold, ["failed"]);
    const call = session.state.getLatestValue().toolCalls.get("call-1");
    assert.equal(call?.status, "failed");
    assert.equal(call?.error, "the airline is down");
    assert.equal(call?.progress, undefined, "the finished frame carries the whole state");
    await session.close();
  });

  it("renders the calls through the React hooks", async () => {
    const [session, connection] = await opened();
    connection.send({ ...started, type: "tool_call.progress", status: "in_progress", progress: "Booking" });
    await until(session, "tool_call.progress");

    connection.send({ ...started, tool_call_id: "call-2", turn_id: "turn-2", status: "in_progress" });
    await until(session, "tool_call.started");

    function Calls() {
      const { toolCalls: calls } = useStateStore(session.state, picked);
      const call = useToolCall(session, "call-1");
      const turn = useTurnToolCalls(session, "turn-1");
      return createElement(
        "p",
        null,
        `${calls.size} ${call?.status} ${call?.progress} ${turn.map(toolCallTitle).join(",")}`,
      );
    }

    const shown = mounted(createElement(Calls));
    try {
      assert.equal(shown.html(), "<p>2 in_progress Booking Booking</p>");
    } finally {
      await shown.unmount();
    }
    await session.close();
  });
});
