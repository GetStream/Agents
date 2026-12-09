import assert from "node:assert/strict";
import { describe, it } from "node:test";

import type { Schemas } from "../src/client.js";
import type { ConnectionState } from "../src/reconnect.js";
import type { ToolApprovalRequest } from "../src/session.js";
import { SessionFold, isLive, type SessionInput } from "../src/session-state.js";
import type { SessionState } from "../src/state-types.js";

type Frame = Record<string, unknown>;

const CONNECTED: ConnectionState = Object.freeze({ kind: "connected" });
const ENDED: ConnectionState = Object.freeze({ kind: "disconnected", reason: "ended" });
/** A session with the agent on a call, the only place what was typed is heard back. */
const ON_CALL: Partial<Schemas["Session"]> = { call_id: "agent:s1" };

describe("SessionFold", () => {
  /** A fold of a session with no call, whose participant turns are named `p1`, `p2` and on. */
  function fold(session: Partial<Schemas["Session"]> = {}): SessionFold {
    let named = 0;
    return new SessionFold({
      session: { id: "s1", ...session } as Schemas["Session"],
      connection: CONNECTED,
      newId: () => `p${++named}`,
    });
  }

  /** The state each frame leaves, one after another, a millisecond apart from 1000. */
  function folded(...frames: Frame[]): SessionState[] {
    const into = fold();
    return frames.map((frame, index) => {
      into.apply({ type: "frame", frame }, 1000 + index);
      return into.state;
    });
  }

  /** The state all of `frames` leave. */
  function after(...frames: Frame[]): SessionState {
    return folded(...frames).at(-1)!;
  }

  describe("what the agent is doing", () => {
    it("starts idle, and live", () => {
      const state = fold().state;
      assert.deepEqual(state.activity, { kind: "idle", skills: [] });
      assert.equal(isLive(state), true);
    });

    it("follows somebody talking, the model answering, and the answer ending", () => {
      const kinds = folded(
        { type: "hearing" },
        { type: "heard", text: "hello" },
        { type: "responding", turn_id: "t1" },
        { type: "response_delta", turn_id: "t1", text: "Hi" },
        { type: "responded", turn_id: "t1", text: "Hi" },
      ).map((state) => state.activity.kind);
      assert.deepEqual(kinds, ["listening", "idle", "responding", "responding", "idle"]);
    });

    it("goes idle when the reply is cut off", () => {
      assert.equal(after({ type: "responding", turn_id: "t1" }, { type: "interrupted", turn_id: "t1" }).activity.kind, "idle");
    });

    it("stays on a reply whose work is still to come, and leaves it once the turn that carries it on is done", () => {
      // The turn with work pending never ends itself: were it what kept the agent busy, a
      // page would show it answering for ever.
      const kinds = folded(
        { type: "responding", turn_id: "t1" },
        { type: "responded", turn_id: "t1", text: "One moment.", pending_work: true },
        { type: "responding", turn_id: "t2" },
        { type: "responded", turn_id: "t2", text: "Done." },
      ).map((state) => state.activity.kind);
      assert.deepEqual(kinds, ["responding", "responding", "responding", "idle"]);
    });

    it("is done with a reply whose work is still to come once the turn that carries it on begins", () => {
      const states = folded(
        { type: "responding", turn_id: "t1" },
        { type: "responded", turn_id: "t1", text: "One moment.", pending_work: true },
        { type: "heard", text: "Thanks." },
        { type: "responding", turn_id: "t2" },
      );
      assert.equal(states[2]!.turns[0]!.done, undefined);
      // A page showing each turn would otherwise show the first being written for ever.
      assert.deepEqual(
        states[3]!.turns.map((turn) => [turn.id, turn.done]),
        [["t1", true], ["p1", undefined], ["t2", undefined]],
      );
    });

    it("leaves a reply whose tools were stopped, since no turn comes to carry it on", () => {
      const call = { tool_call_id: "c1", tool: "search", turn_id: "t1", started_at: "2026-01-01T00:00:00Z" };
      const other = { ...call, tool_call_id: "c2" };
      const states = folded(
        { type: "responding", turn_id: "t1" },
        { type: "tool_call.started", ...call, status: "in_progress" },
        { type: "tool_call.started", ...other, status: "in_progress" },
        { type: "responded", turn_id: "t1", text: "", pending_work: true },
        // The person stopped the reply while its tools ran: the router cancels each and says no more.
        { type: "tool_call.finished", ...call, status: "cancelled" },
        { type: "tool_call.finished", ...other, status: "cancelled" },
      );
      assert.deepEqual(
        states.slice(3).map((state) => [state.activity.kind, state.turns[0]!.done]),
        [["responding", undefined], ["responding", undefined], ["idle", true]],
      );
    });

    it("stays on a reply whose call the person declined, which the model answers in a turn of its own", () => {
      const call = { tool_call_id: "c1", tool: "refund", turn_id: "t1", started_at: "2026-01-01T00:00:00Z" };
      const state = after(
        { type: "responding", turn_id: "t1" },
        { type: "tool_call.started", ...call, status: "waiting" },
        { type: "responded", turn_id: "t1", text: "", pending_work: true },
        { type: "tool_call.finished", ...call, status: "cancelled", rejected_at: "2026-01-01T00:00:05Z" },
      );
      assert.equal(state.activity.kind, "responding");
    });

    it("names the skills working, and answers once the last is done", () => {
      const states = folded(
        { type: "responding", turn_id: "t1" },
        { type: "delegated", skill: "vision", task_id: "a" },
        { type: "delegated", skill: "search", task_id: "b" },
        { type: "task_settled", skill: "vision", task_id: "a" },
        { type: "task_cancelled", skill: "search", task_id: "b" },
      );
      assert.deepEqual(
        states.map((state) => [state.activity.kind, ...state.activity.skills]),
        [["responding"], ["working", "vision"], ["working", "vision", "search"], ["working", "search"], ["responding"]],
      );
    });

    it("keeps a skill working while another task of the same skill is still out", () => {
      const state = after(
        { type: "delegated", skill: "search", task_id: "a" },
        { type: "delegated", skill: "search", task_id: "b" },
        { type: "task_settled", skill: "search", task_id: "a" },
      );
      assert.deepEqual(state.activity, { kind: "working", skills: ["search"] });
    });

    it("keeps following the agent after it leaves a call, since the conversation goes on in writing", () => {
      // A voice switch sends `joined` for the agent taking over and then `left` for the one it
      // took over from. Taken for the end, the `left` left every later reply looking idle.
      const states = folded(
        { type: "joined" },
        { type: "left" },
        { type: "responding", turn_id: "t1" },
      );
      assert.deepEqual(
        states.map((state) => [state.activity.kind, isLive(state)]),
        [["idle", true], ["idle", true], ["responding", true]],
      );
    });

    it("is still answering when the person types over the reply", () => {
      const into = fold();
      into.apply({ type: "frame", frame: { type: "responding", turn_id: "t1" } });
      into.apply({ type: "said", id: "mine", text: "wait" });
      assert.equal(into.state.activity.kind, "responding");
    });

    it("is idle once the socket is gone for good, and the reply it was on is over", () => {
      const into = fold();
      into.apply({ type: "frame", frame: { type: "hearing" } });
      into.apply({ type: "frame", frame: { type: "responding", turn_id: "t1" } });
      into.apply({ type: "frame", frame: { type: "delegated", skill: "vision", task_id: "a" } });
      into.apply({ type: "connection", connection: ENDED });
      assert.equal(into.state.activity.kind, "idle");
      assert.equal(into.state.turns[0]?.done, true);
      assert.equal(isLive(into.state), false);
    });

    it("keeps the same activity object while what the agent does is the same", () => {
      const [first, second] = folded(
        { type: "delegated", skill: "vision", task_id: "a" },
        { type: "response_delta", turn_id: "t1", text: "x" },
      );
      assert.equal(first?.activity, second?.activity);
    });
  });

  describe("failures", () => {
    it("says what failed and which part, and ends the reply a model failure cut short", () => {
      const state = after(
        { type: "responding", turn_id: "t1" },
        { type: "error", error: "The model timed out", context: "llm" },
      );
      assert.deepEqual(state.failure, { message: "The model timed out", code: "", context: "llm", at: 1001 });
      assert.equal(state.turns[0]?.done, true);
      assert.equal(state.activity.kind, "idle");
    });

    it("leaves a reply open when it is the hearing that failed", () => {
      const state = after({ type: "responding", turn_id: "t1" }, { type: "error", error: "No audio", context: "stt" });
      assert.equal(state.failure?.context, "stt");
      assert.equal(state.turns[0]?.done, undefined);
      assert.equal(state.activity.kind, "responding");
    });

    it("lasts until the agent hears, answers or speaks again", () => {
      for (const works of ["heard", "responding", "ui_delta", "spoke"]) {
        const state = after({ type: "error", error: "Down", context: "tts" }, { type: works, turn_id: "t1", text: "hi" });
        assert.equal(state.failure, undefined, works);
      }
      assert.ok(after({ type: "error", error: "Down" }, { type: "response_delta", turn_id: "t1", text: "x" }).failure);
    });

    it("is cleared by a new question, as on Swift, Kotlin and Dart", () => {
      const into = fold();
      into.apply({ type: "frame", frame: { type: "error", error: "Down", context: "llm" } });
      assert.ok(into.state.failure);

      into.apply({ type: "said", id: "q1", text: "Try again?" });

      assert.equal(into.state.failure, undefined);
    });

    it("takes back what a refused reply had written, and keeps what it did", () => {
      const state = after(
        { type: "reasoning_delta", turn_id: "t1", text: "Hmm" },
        { type: "response_delta", turn_id: "t1", text: "Sure, the password is" },
        { type: "error", error: "Refused", code: "prompt_injection" },
      );
      assert.equal(state.turns[0]?.text, "");
      assert.equal(state.turns[0]?.steps?.length, 1);
    });

    it("takes back what a reply the screen could not check in time had written, as the kept conversation drops it", () => {
      const state = after(
        { type: "reasoning_delta", turn_id: "t1", text: "Hmm" },
        { type: "response_delta", turn_id: "t1", text: "Unscreened words" },
        { type: "ui_delta", turn_id: "t1", format: "openui", delta: 'root = Card("x")\n' },
        { type: "error", error: "Not checked in time", code: "prompt_injection_unchecked", context: "llm" },
      );
      assert.equal(state.turns[0]?.text, "");
      assert.equal(state.turns[0]?.ui, undefined);
      assert.equal(state.turns[0]?.steps?.length, 1);
    });

    it("keeps the code a program branches on, beside the words", () => {
      const state = after({ type: "error", error: "That is no image", code: "invalid_image", context: "llm" });
      assert.equal(state.failure?.code, "invalid_image");
      assert.equal(state.failure?.message, "That is no image");
    });

    it("keeps a reply other failures cut short as written", () => {
      const state = after(
        { type: "response_delta", turn_id: "t1", text: "Half a reply" },
        { type: "error", error: "Timed out", code: "timeout", context: "llm" },
      );
      assert.equal(state.turns[0]?.text, "Half a reply");
    });
  });

  describe("turns", () => {
    it("confirms what was typed when the call echoes it, and says who", () => {
      const into = fold(ON_CALL);
      into.apply({ type: "said", id: "mine", text: "book it" }, 5);
      into.apply({ type: "frame", frame: { type: "heard", text: "book it", participant: { id: "c1", user_id: "u1", name: "Ada" } } }, 6);
      assert.deepEqual(into.state.turns, [
        { id: "mine", speaker: "participant", participant: { id: "c1", userId: "u1", name: "Ada" }, text: "book it", at: 5 },
      ]);
    });

    it("shows the same words twice when they were said twice", () => {
      const state = after({ type: "heard", text: "yes" }, { type: "heard", text: "yes" });
      assert.deepEqual(state.turns.map((turn) => turn.id), ["p1", "p2"]);
    });

    it("adds a turn for typed words heard later, once an echo no longer confirms them", () => {
      const into = fold(ON_CALL);
      into.apply({ type: "said", id: "mine", text: "yes" });
      into.apply({ type: "frame", frame: { type: "heard", text: "yes" } });
      into.apply({ type: "frame", frame: { type: "heard", text: "yes" } });
      assert.equal(into.state.turns.length, 2);
    });

    it("shows each of two questions typed on a call once, when both are typed before either comes back", () => {
      // The router hears a typed question back before answering it; matched against the last
      // turn alone, the first echo would find the second question there and add a line.
      const into = fold(ON_CALL);
      into.apply({ type: "said", id: "q1", text: "book a table" });
      into.apply({ type: "said", id: "q2", text: "for two" });
      into.apply({ type: "frame", frame: { type: "heard", text: "book a table" } });
      into.apply({ type: "frame", frame: { type: "responding", turn_id: "t1", prompt: "book a table" } });
      into.apply({ type: "frame", frame: { type: "heard", text: "for two" } });
      assert.deepEqual(
        into.state.turns.map((turn) => [turn.speaker, turn.id]),
        [
          ["participant", "q1"],
          ["participant", "q2"],
          ["agent", "t1"],
        ],
      );
    });

    it("shows a question once when its reply begins before the echo, and the echo carries a note after a blank line", () => {
      const into = fold(ON_CALL);
      into.apply({ type: "said", id: "q1", text: "pick this one" });
      into.apply({ type: "frame", frame: { type: "responding", turn_id: "t0" } });
      into.apply({ type: "frame", frame: { type: "heard", text: "pick this one\n\n(the person chose Lisbon)" } });
      assert.deepEqual(into.state.turns.map((turn) => turn.id), ["q1", "t0"]);
    });

    it("keeps the same words typed twice on a call as two questions, each settled by its own echo", () => {
      const into = fold(ON_CALL);
      into.apply({ type: "said", id: "q1", text: "again" });
      into.apply({ type: "said", id: "q2", text: "again" });
      into.apply({ type: "frame", frame: { type: "heard", text: "again" } });
      // The reply to the first must not settle the second before its own echo comes.
      into.apply({ type: "frame", frame: { type: "responding", turn_id: "t1", prompt: "again" } });
      into.apply({ type: "frame", frame: { type: "heard", text: "again" } });
      assert.deepEqual(into.state.turns.map((turn) => turn.id), ["q1", "q2", "t1"]);
    });

    it("shows words said on a call after the same words were answered in writing", () => {
      // A text session never hears a typed question back: its `responding` answers it, so the
      // same words said later are somebody saying them.
      const into = fold();
      into.apply({ type: "said", id: "q1", text: "yes" });
      into.apply({ type: "frame", frame: { type: "responding", turn_id: "t1", prompt: "yes" } });
      into.apply({ type: "frame", frame: { type: "responded", turn_id: "t1", text: "Done." } });
      into.apply({ type: "frame", frame: { type: "heard", text: "yes" } });
      assert.deepEqual(into.state.turns.map((turn) => turn.id), ["q1", "t1", "p1"]);
    });

    it("shows words said on a call that match a question typed in writing that was never answered", () => {
      // The screen refused the question, so no `responding` names it; voice starts afterwards.
      const into = fold();
      into.apply({ type: "said", id: "q1", text: "cancel it" });
      into.apply({ type: "frame", frame: { type: "error", error: "Refused", code: "prompt_injection" } });
      into.apply({ type: "session", session: { id: "s1", call_id: "agent:s1" } as Schemas["Session"] });
      into.apply({ type: "frame", frame: { type: "heard", text: "cancel it" } });
      assert.deepEqual(into.state.turns.map((turn) => turn.id), ["q1", "p1"]);
    });

    it("shows words said on a later call that match a question typed on a call that ended before its echo", () => {
      const into = fold(ON_CALL);
      into.apply({ type: "said", id: "q1", text: "cancel it" });
      into.apply({ type: "session", session: { id: "s1", call_id: "" } as Schemas["Session"] });
      into.apply({ type: "session", session: { id: "s1", call_id: "agent:s1" } as Schemas["Session"] });
      into.apply({ type: "frame", frame: { type: "heard", text: "cancel it" } });
      assert.deepEqual(into.state.turns.map((turn) => turn.id), ["q1", "p1"]);
    });

    it("shows a line the agent says as written, such as its greeting on a call, as a finished turn", () => {
      const state = after({ type: "said", turn_id: "g1", text: "Hi, I'm Ava. How can I help?", purpose: "greeting" });
      assert.deepEqual(state.turns, [{ id: "g1", speaker: "agent", text: "Hi, I'm Ava. How can I help?", at: 1000, done: true }]);
      assert.equal(state.activity.kind, "idle");
    });

    it("takes back a line the voice refused before any of it was heard, as the router takes it out of what the model was told", () => {
      const state = after({ type: "said", turn_id: "g1", text: "Hello!" }, { type: "interrupted", turn_id: "g1" });
      assert.deepEqual(state.turns, []);
    });

    it("keeps a line said as written that was cut off once it was being heard", () => {
      const spoken = after(
        { type: "said", turn_id: "g1", text: "Hello there" },
        { type: "speaking", turn_id: "g1", synthesis_id: "s1" },
        { type: "interrupted", turn_id: "g1" },
      );
      assert.deepEqual(spoken.turns.map((turn) => [turn.id, turn.done]), [["g1", true]]);
      const synthesised = after({ type: "said", turn_id: "g1", text: "Hello there" }, { type: "interrupted", turn_id: "g1", synthesis_id: "s1" });
      assert.equal(synthesised.turns.length, 1);
    });

    it("takes a question back out when it could not be asked", () => {
      const into = fold();
      into.apply({ type: "said", id: "mine", text: "hello" });
      into.apply({ type: "unsaid", id: "mine" });
      assert.deepEqual(into.state.turns, []);
    });

    it("starts a reply at the first delta it sees, and takes the final text over the deltas", () => {
      const states = folded(
        { type: "response_delta", turn_id: "t1", text: "Hel" },
        { type: "responding", turn_id: "t1" },
        { type: "response_delta", turn_id: "t1", text: "lo" },
        { type: "responded", turn_id: "t1", text: "Hello!" },
      );
      assert.deepEqual(states.map((state) => state.turns.map((turn) => turn.text)), [["Hel"], ["Hel"], ["Hello"], ["Hello!"]]);
      assert.equal(states[3]?.turns[0]?.done, true);
    });

    it("numbers each round of thinking, and times it from when the model took the reply up", () => {
      const state = after(
        { type: "responding", turn_id: "t1" },
        { type: "reasoning_delta", turn_id: "t1", text: "First" },
        { type: "response_delta", turn_id: "t1", text: "So" },
        { type: "reasoning_delta", turn_id: "t1", text: "Second" },
        { type: "responded", turn_id: "t1", text: "So." },
      );
      assert.deepEqual(state.turns[0]?.steps, [
        { kind: "reasoning", id: "r1", status: "completed", text: "First", at: 1000, durationMs: 2 },
        { kind: "reasoning", id: "r2", status: "completed", text: "Second", at: 1002, durationMs: 2 },
      ]);
    });

    it("is the same state after a frame with no bearing on it, and the same turns after one that only moved a call", () => {
      const [first, same, called] = folded(
        { type: "responding", turn_id: "t1" },
        { type: "turn", turn_id: "t1" },
        { type: "tool_call.progress", tool_call_id: "c9", tool: "search", turn_id: "elsewhere", status: "in_progress" },
      );
      assert.equal(same, first);
      assert.notEqual(called, first);
      assert.equal(called?.turns, first?.turns);
    });
  });

  describe("tool calls", () => {
    const started = { type: "tool_started", tool_call_id: "c1", tool: "book_flight", turn_id: "t1", started_at: "2026-12-01T10:00:00Z" };
    const described = (type: string, status: string, more: Frame = {}): Frame => ({
      type,
      tool_call_id: "c1",
      tool: "book_flight",
      turn_id: "t1",
      status,
      started_at: "2026-12-01T10:00:00Z",
      duration_ms: 0,
      ...more,
    });

    it("keeps one record of a call, which its turn only points at", () => {
      const state = after({ type: "responding", turn_id: "t1" }, started);
      assert.deepEqual(state.turns[0]?.steps, [{ kind: "tool_call", id: "c1" }]);
      assert.deepEqual(state.toolCalls.get("c1"), {
        type: "tool_call.started",
        tool_call_id: "c1",
        tool: "book_flight",
        turn_id: "t1",
        status: "in_progress",
        started_at: "2026-12-01T10:00:00Z",
        duration_ms: 0,
        summary: "",
      });
    });

    it("takes the router's own account of a call over its own, and keeps what was said of it", () => {
      const state = after(
        { type: "responding", turn_id: "t1" },
        started,
        { type: "tool_updated", id: "c1", turn_id: "t1", text: "Comparing 40 flights" },
        described("tool_call.started", "waiting", { progress: "Book this flight?" }),
      );
      const call = state.toolCalls.get("c1");
      assert.equal(call?.status, "waiting");
      assert.equal(call?.progress, "Book this flight?");
      assert.equal(call?.summary, "Comparing 40 flights");
      assert.equal(state.turns[0]?.steps?.length, 1);
    });

    it("leaves words to be said as written out of how a call is going", () => {
      const state = after(started, { type: "tool_updated", id: "c1", turn_id: "t1", text: "One moment please.", verbatim: true });
      assert.equal(state.toolCalls.get("c1")?.summary, "");
    });

    it("times a call it ended on this device's clock, not across the router's and this one's", () => {
      const into = fold();
      // The router's clock is a day behind this device's.
      into.apply({ type: "frame", frame: { type: "tool_started", tool_call_id: "c1", tool: "weather", turn_id: "t1", started_at: "2026-11-30T12:00:00Z" } }, Date.parse("2026-12-01T12:00:00Z"));
      into.apply({ type: "frame", frame: { type: "tool_ran", tool_call_id: "c1", turn_id: "t1", error: "" } }, Date.parse("2026-12-01T12:00:00.400Z"));

      const call = into.state.toolCalls.get("c1");
      assert.equal(call?.duration_ms, 400);
      assert.equal(call?.started_at, "2026-11-30T12:00:00Z", "the router's own word on when it began is kept");
    });

    it("leaves a call the router described as the router left it when its result arrives", () => {
      // `tool_ran` goes out just before `tool_call.finished`, and for a call answered with a
      // question goes out with no finish at all: ending the call on it would show a call that
      // still waits for the person as done.
      const state = after(started, described("tool_call.progress", "waiting"), { type: "tool_ran", tool_call_id: "c1", turn_id: "t1", tool: "book_flight" });
      assert.equal(state.toolCalls.get("c1")?.status, "waiting");
    });

    it("ends a call the router never described when its result arrives, with how it went", () => {
      const ran = { type: "tool_ran", tool_call_id: "c1", turn_id: "t1", tool: "book_flight" };
      const fine = after(started, ran).toolCalls.get("c1");
      assert.deepEqual([fine?.type, fine?.status, fine?.error], ["tool_call.finished", "success", undefined]);
      const failed = after(started, { ...ran, error: "No seats" }).toolCalls.get("c1");
      assert.deepEqual([failed?.status, failed?.error], ["failed", "No seats"]);
    });

    it("shows how a call ended, with how long it took", () => {
      const state = after(started, described("tool_call.finished", "success", { duration_ms: 840 }));
      assert.deepEqual([state.toolCalls.get("c1")?.status, state.toolCalls.get("c1")?.duration_ms], ["success", 840]);
    });

    it("never shows the router's question to itself about a call", () => {
      const state = after({ type: "responding", turn_id: "t1" }, { ...started, tool_call_id: "c2", tool: "confirm_tool_call" });
      assert.equal(state.toolCalls.size, 0);
      assert.equal(state.turns[0]?.steps, undefined);
    });

    it("keeps calls in the order they started, whatever their ids", () => {
      const state = after({ ...started, tool_call_id: "2" }, { ...started, tool_call_id: "1" }, { ...started, tool_call_id: "10" });
      assert.deepEqual([...state.toolCalls.keys()], ["2", "1", "10"]);
    });

    it("shows a call whose start was missed under its turn, and starts no turn for one that has none", () => {
      const shown = after({ type: "responding", turn_id: "t1" }, described("tool_call.progress", "in_progress"));
      assert.deepEqual(shown.turns[0]?.steps, [{ kind: "tool_call", id: "c1" }]);
      const alone = after(described("tool_call.progress", "in_progress"));
      assert.deepEqual(alone.turns, []);
      assert.equal(alone.toolCalls.size, 1);
    });
  });

  describe("generated UI", () => {
    it("shows a card a statement at a time, and whole once it is complete", () => {
      const states = folded(
        { type: "ui_delta", turn_id: "t1", format: "openui", delta: 'root = Card("a")\ngauge = Gauge(8' },
        { type: "ui_delta", turn_id: "t1", format: "openui", delta: "6)" },
        { type: "ui_completed", turn_id: "t1", format: "openui", content: 'root = Card("a")\ngauge = Gauge(86)' },
      );
      assert.deepEqual(states.map((state) => state.turns[0]?.ui), [
        { format: "openui", status: "streaming", content: 'root = Card("a")' },
        { format: "openui", status: "streaming", content: 'root = Card("a")' },
        { format: "openui", status: "complete", content: 'root = Card("a")\ngauge = Gauge(86)' },
      ]);
      assert.equal(states[1], states[0]);
    });

    it("merges a patch onto the last card that was completed, never onto one that was cut off", () => {
      const state = after(
        { type: "ui_completed", turn_id: "t1", format: "openui", content: 'root = Card("a")\nn = Text("1")' },
        { type: "responded", turn_id: "t1" },
        { type: "ui_delta", turn_id: "t2", format: "openui", delta: 'n = Text("9")\n' },
        { type: "interrupted", turn_id: "t2" },
        { type: "ui_completed", turn_id: "t3", format: "openui", mode: "patch", content: 'n = Text("2")' },
      );
      assert.equal(state.turns[2]?.ui?.content, 'root = Card("a")\nn = Text("2")');
    });

    it("completes what a cut-off reply had written of its card", () => {
      const state = after(
        { type: "ui_delta", turn_id: "t1", format: "openui", delta: 'root = Card("a")\nhalf = Text("' },
        { type: "interrupted", turn_id: "t1" },
      );
      assert.deepEqual(state.turns[0]?.ui, { format: "openui", status: "complete", content: 'root = Card("a")' });
    });
  });

  describe("a socket that came back", () => {
    function away(complete: boolean): SessionState {
      const into = fold();
      into.apply({ type: "frame", frame: { type: "hearing" } });
      into.apply({ type: "frame", frame: { type: "responding", turn_id: "t1" } });
      into.apply({ type: "frame", frame: { type: "ui_delta", turn_id: "t1", format: "openui", delta: 'root = Card("a")\n' } });
      into.apply({ type: "frame", frame: { type: "delegated", skill: "vision", task_id: "a" } });
      into.apply({ type: "resumed", complete });
      return into.state;
    }

    it("no longer waits for what was under way when some of what it missed is gone", () => {
      // The reply's end may be among what was lost: left open, it would read as being
      // written for as long as the session lasts.
      const state = away(false);
      assert.equal(state.activity.kind, "idle");
      assert.equal(state.turns[0]?.done, true);
      assert.equal(state.turns[0]?.ui?.status, "complete");
    });

    it("carries on where it was when it missed nothing", () => {
      const state = away(true);
      assert.deepEqual(state.activity, { kind: "working", skills: ["vision"] });
      assert.equal(state.turns[0]?.done, undefined);
      assert.equal(state.turns[0]?.ui?.status, "streaming");
    });
  });

  describe("what this side tells it", () => {
    const approval = { id: "c1", name: "book_flight", arguments: "{}", approval: { title: "Book it?" }, reason: "" } as ToolApprovalRequest;

    function applied(...inputs: SessionInput[]): SessionState[] {
      const into = fold();
      return inputs.map((input) => {
        into.apply(input);
        return into.state;
      });
    }

    it("holds the calls waiting for the person, and asks nobody once the socket is gone", () => {
      const [asking, again, gone] = applied(
        { type: "approvals", approvals: [approval] },
        { type: "approvals", approvals: [approval] },
        { type: "connection", connection: ENDED },
      );
      assert.deepEqual(asking?.approvals, [approval]);
      assert.equal(again, asking);
      assert.deepEqual(gone?.approvals, []);
    });

    it("says why a session stopped following its conversation", () => {
      const detached: ConnectionState = { kind: "disconnected", reason: "detached" };
      const [state] = applied({ type: "connection", connection: detached });
      assert.equal(state?.connection, detached);
      assert.equal(isLive(state!), false);
    });

    it("takes the session as the router last described it", () => {
      const renamed = { id: "s1", title: "Flights" } as Schemas["Session"];
      const [state, same] = applied({ type: "session", session: renamed }, { type: "session", session: renamed });
      assert.equal(state?.session, renamed);
      assert.equal(same, state);
    });

    it("knows the agent is on the call from the session as the router last described it", () => {
      assert.equal(fold({ call_id: "agent:s1" }).state.isOnCall, true);
      const into = fold();
      into.apply({ type: "session", session: { id: "s1", call_id: "agent:s1" } as Schemas["Session"] });
      assert.equal(into.state.isOnCall, true);
      into.apply({ type: "session", session: { id: "s1", call_id: "" } as Schemas["Session"] });
      assert.equal(into.state.isOnCall, false);
    });

    it("follows voice started or stopped elsewhere from joined's on_call, and takes no left for the end", () => {
      // Stopped elsewhere: the agent in writing joins with on_call false, then the one on the
      // call leaves. Started again: the agent on the call joins first, then the other leaves.
      const into = fold({ call_id: "agent:s1" });
      into.apply({ type: "frame", frame: { type: "joined", on_call: false } });
      into.apply({ type: "frame", frame: { type: "left" } });
      assert.equal(into.state.isOnCall, false);

      into.apply({ type: "frame", frame: { type: "joined", on_call: true } });
      into.apply({ type: "frame", frame: { type: "left" } });
      assert.equal(into.state.isOnCall, true);
    });

    it("ends a spoken reply still owed once voice stops, since on a call every reply is owed while it is spoken", () => {
      // A call that ends sends nothing more for it: the conversation carried on in writing would
      // show the agent still answering.
      const into = fold({ call_id: "agent:s1" });
      into.apply({ type: "frame", frame: { type: "responding", turn_id: "t1", prompt: "what time is it" } }, 1000);
      into.apply({ type: "frame", frame: { type: "responded", turn_id: "t1", text: "It is five.", pending_work: true } }, 1001);
      assert.equal(into.state.activity.kind, "responding");

      into.apply({ type: "frame", frame: { type: "joined", on_call: false } }, 1002);
      assert.equal(into.state.isOnCall, false);
      assert.equal(into.state.activity.kind, "idle");
      assert.equal(into.state.turns.at(-1)!.done, true);
      into.apply({ type: "frame", frame: { type: "responding", turn_id: "t2", prompt: "" } }, 1003);
      assert.deepEqual(
        into.state.turns.map((turn) => [turn.id, turn.done]),
        [["t1", true], ["t2", undefined]],
        "nothing was owed to end",
      );
    });

    it("leaves a reply still owed when a text agent joins off a call, as each one's joined says", () => {
      const into = fold({});
      into.apply({ type: "frame", frame: { type: "responding", turn_id: "t1", prompt: "book a table" } }, 1000);
      into.apply({ type: "frame", frame: { type: "responded", turn_id: "t1", text: "Booking it.", pending_work: true } }, 1001);
      assert.equal(into.state.activity.kind, "responding");

      into.apply({ type: "frame", frame: { type: "joined", on_call: false } }, 1002);
      assert.equal(into.state.activity.kind, "responding");
      assert.equal(into.state.turns.at(-1)!.done, undefined);
    });

    it("leaves a reply whose call is running owed when voice starts or stops, the router's to settle", () => {
      const call = { tool_call_id: "c1", tool: "search", turn_id: "t1", started_at: "2026-01-01T00:00:00Z" };
      const running = (): SessionFold => {
        const into = fold({ call_id: "agent:s1" });
        into.apply({ type: "frame", frame: { type: "responding", turn_id: "t1" } }, 1000);
        into.apply({ type: "frame", frame: { type: "tool_call.started", ...call, status: "in_progress" } }, 1001);
        into.apply({ type: "frame", frame: { type: "responded", turn_id: "t1", text: "One moment.", pending_work: true } }, 1002);
        return into;
      };

      const on = running();
      on.apply({ type: "frame", frame: { type: "joined", on_call: true } }, 1003);
      assert.equal(on.state.activity.kind, "responding");
      assert.equal(on.state.turns.at(-1)!.done, undefined);

      const off = running();
      off.apply({ type: "frame", frame: { type: "joined", on_call: false } }, 1003);
      assert.equal(off.state.activity.kind, "responding");
      assert.equal(off.state.turns.at(-1)!.done, undefined);

      off.apply({ type: "frame", frame: { type: "tool_call.finished", ...call, status: "success" } }, 1004);
      off.apply({ type: "frame", frame: { type: "responding", turn_id: "t2", prompt: "" } }, 1005);
      assert.deepEqual(
        off.state.turns.map((turn) => [turn.id, turn.done]),
        [["t1", true], ["t2", undefined]],
        "the turn after carries it on",
      );
    });

    it("does not take an agent joining or leaving for the call starting or stopping", () => {
      // An agent in writing sends `joined` too, and starting voice sends the new agent's
      // `joined` before the old one's `left`: read as the call, that order ends with the
      // agent on the call and the state saying it is not.
      const into = fold({ call_id: "agent:s1" });
      into.apply({ type: "frame", frame: { type: "joined" } });
      into.apply({ type: "frame", frame: { type: "left" } });
      assert.equal(into.state.isOnCall, true);
      const written = fold();
      written.apply({ type: "frame", frame: { type: "joined" } });
      assert.equal(written.state.isOnCall, false);
    });

    it("holds where the voice is, and whether a reply is still to be said", () => {
      const speech = { turnId: "t1", synthesisId: "t1", startedAt: 5, interrupted: false, charsPerMs: 0.015 };
      const [state, same] = applied(
        { type: "speech", speech, awaiting: true },
        { type: "speech", speech, awaiting: true },
      );
      assert.equal(state?.speech, speech);
      assert.equal(state?.isAwaitingSpeech, true);
      assert.equal(same, state);
    });
  });

  describe("realtime STS transcripts", () => {
    it("streams live user hearing revisions without empty ghost turns and settles in place when heard arrives after responding", () => {
      const into = fold(ON_CALL);
      into.apply({ type: "frame", frame: { type: "speech_started", line_id: "line-1", participant: { id: "c1", user_id: "u1", name: "Ada" } } }, 10);
      assert.equal(into.state.activity.kind, "listening");
      assert.equal(into.state.turns.length, 0, "speech_started must not create an empty placeholder turn");

      into.apply({ type: "frame", frame: { type: "hearing", line_id: "line-1", text: "Book a", revision: 2, provider_finality: "provisional", capture_status: "complete_so_far" } }, 11);
      // Stale older revision must not overwrite newer text.
      into.apply({ type: "frame", frame: { type: "hearing", line_id: "line-1", text: "Book", revision: 1 } }, 12);
      assert.equal(into.state.turns[0]?.text, "Book a");
      assert.equal(into.state.turns[0]?.at, 10, "keeps the speech_started onset timestamp");
      assert.equal(into.state.turns[0]?.interim, true);
      assert.equal(into.state.turns[0]?.revision, 2);

      // Agent starts and streams a reply BEFORE async STS transcription completes.
      into.apply({ type: "frame", frame: { type: "responding", turn_id: "r1", in_reply_to: "line-1" } }, 13);
      into.apply({ type: "frame", frame: { type: "response_delta", turn_id: "r1", text: "Booked!" } }, 14);
      into.apply({ type: "frame", frame: { type: "heard", line_id: "line-1", text: "Book a table for four.", revision: 3, provider_finality: "final" } }, 15);

      assert.deepEqual(
        into.state.turns.map((turn) => [turn.speaker, turn.id, turn.text, turn.interim]),
        [
          ["participant", "line-1", "Book a table for four.", undefined],
          ["agent", "r1", "Booked!", undefined],
        ],
      );
      assert.equal(into.state.turns[0]?.providerFinality, "final");
      assert.equal(into.state.turns[1]?.inReplyTo, "line-1");
    });

    it("clears interim on open participant turns when the socket disconnects", () => {
      const into = fold(ON_CALL);
      into.apply({ type: "frame", frame: { type: "hearing", line_id: "line-1", text: "Half spoken" } }, 10);
      assert.equal(into.state.turns[0]?.interim, true);
      into.apply({ type: "connection", connection: { kind: "disconnected", reason: "closed" } }, 11);
      assert.equal(into.state.turns[0]?.interim, undefined);
    });

    it("inserts an async heard turn before the agent turn that already named it in in_reply_to", () => {
      const into = fold(ON_CALL);
      into.apply({ type: "frame", frame: { type: "responding", turn_id: "r1", in_reply_to: "line-9" } }, 10);
      into.apply({ type: "frame", frame: { type: "responded", turn_id: "r1", text: "Confirmed." } }, 11);
      into.apply({ type: "frame", frame: { type: "heard", line_id: "line-9", text: "Confirm Saturday." } }, 12);

      assert.deepEqual(
        into.state.turns.map((turn) => [turn.speaker, turn.id, turn.text]),
        [
          ["participant", "line-9", "Confirm Saturday."],
          ["agent", "r1", "Confirmed."],
        ],
      );
    });

    it("replaces agent text instead of appending when response_delta carries replace true", () => {
      const into = fold(ON_CALL);
      into.apply({ type: "frame", frame: { type: "responding", turn_id: "r1" } }, 10);
      into.apply({ type: "frame", frame: { type: "response_delta", turn_id: "r1", text: "I can" } }, 11);
      into.apply({ type: "frame", frame: { type: "response_delta", turn_id: "r1", text: "I can't", replace: true } }, 12);
      assert.equal(into.state.turns[0]?.text, "I can't");
    });

    it("retracts an interim participant turn when decision ignore names its line_id", () => {
      const into = fold(ON_CALL);
      into.apply({ type: "frame", frame: { type: "hearing", line_id: "line-noise", text: "uh" } }, 10);
      assert.equal(into.state.turns.length, 1);
      into.apply({ type: "frame", frame: { type: "decision", kind: "ignore", line_id: "line-noise" } }, 11);
      assert.equal(into.state.turns.length, 0);
    });
  });
});
