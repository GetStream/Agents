import assert from "node:assert/strict";
import { describe, it } from "node:test";

import { StateStore } from "@stream-io/state-store";

import type { Schemas } from "../src/client.js";
import { SessionFold } from "../src/session-state.js";
import type { AgentChatState, ClientState, DispatchState, SessionState } from "../src/state-types.js";
import type { VoiceSessionState } from "../src/voice-session.js";

describe("the state each object is to hold", () => {
  it("is what a StateStore takes", () => {
    // Checked by the compiler: a state that is not a record of its fields is refused here.
    const stores = [
      new StateStore<ClientState>({ user: undefined }),
      new StateStore<DispatchState>({
        connection: { kind: "connecting" },
        workerId: undefined,
        activeCount: 0,
        refusal: undefined,
      }),
      new StateStore<VoiceSessionState>({
        call: undefined,
        client: undefined,
        status: "idle",
        isMuted: false,
        isCameraEnabled: false,
        failure: undefined,
      }),
      new StateStore<AgentChatState>({
        session: undefined,
        messages: [],
        hasOlderMessages: false,
        isLoaded: false,
        activity: undefined,
        reasoning: {},
        isUsed: false,
        failure: undefined,
      }),
    ];
    assert.equal(stores.length, 4);
  });

  it("tells a selector only of the fields it reads", () => {
    const fold = new SessionFold({ session: { id: "s1" } as Schemas["Session"], connection: { kind: "connected" } });
    const store = new StateStore<SessionState>(fold.state);
    const seen: string[] = [];
    store.subscribeWithSelector(
      (state) => ({ activity: state.activity }),
      ({ activity }) => seen.push(activity.kind),
    );
    for (const frame of [
      { type: "responding", turn_id: "t1" },
      // A reply streams a delta per few words: a page showing only what the agent is doing
      // must not be woken for each.
      { type: "response_delta", turn_id: "t1", text: "Hel" },
      { type: "response_delta", turn_id: "t1", text: "lo" },
      { type: "responded", turn_id: "t1", text: "Hello" },
    ]) {
      fold.apply({ type: "frame", frame });
      store.next(fold.state);
    }
    assert.deepEqual(seen, ["idle", "responding", "idle"]);
  });

  // What every store here counts on from the dependency, which 1.2.0 did not do: a page's
  // mistake in a handler must not stop the socket's read loop that set the value, and a handler
  // that sets a value must not leave the others on an older one.
  it("reports a handler that throws and tells the ones after it, so the code setting the value carries on", () => {
    const reported: unknown[] = [];
    const global = globalThis as { reportError?: ((error: unknown) => void) | undefined };
    const before = global.reportError;
    global.reportError = (error) => reported.push(error);
    try {
      const store = new StateStore({ count: 0 });
      store.subscribe(({ count }) => {
        if (count > 0) throw new Error("the page's mistake");
      });
      const seen: number[] = [];
      store.subscribe(({ count }) => seen.push(count));

      store.partialNext({ count: 1 });

      assert.deepEqual(seen, [0, 1]);
      assert.match(String(reported[0]), /the page's mistake/);
    } finally {
      if (before) {
        global.reportError = before;
      } else {
        delete global.reportError;
      }
    }
  });

  it("tells every handler each value in the order it was set when a handler sets one, ending on the newest", () => {
    const store = new StateStore({ count: 0 });
    store.subscribe(({ count }) => {
      if (count === 1) store.partialNext({ count: 2 });
    });
    const seen: number[] = [];
    store.subscribe(({ count }) => seen.push(count));

    store.partialNext({ count: 1 });

    assert.deepEqual(seen, [0, 1, 2]);
    assert.equal(store.getLatestValue().count, 2);
  });

  it("tells a selector of a selection that shrank, as a message taken out of a list", () => {
    // state-store 1.3.0 compared only the keys of the new selection, so an array that lost its
    // last item read as unchanged and a page kept showing it.
    const store = new StateStore<{ messages: readonly string[] }>({ messages: [] });
    const lengths: number[] = [];
    store.subscribeWithSelector(({ messages }) => messages, (messages) => lengths.push(messages.length));

    store.partialNext({ messages: ["m1"] });
    store.partialNext({ messages: [] });

    assert.deepEqual(lengths, [0, 1, 0]);
  });
});
