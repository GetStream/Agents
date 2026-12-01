import assert from "node:assert/strict";
import { describe, it } from "node:test";

import { StateStore } from "@stream-io/state-store";

import type { Schemas } from "../src/client.js";
import { SessionFold } from "../src/session-state.js";
import type { AgentChatState, ClientState, DispatchState, SessionState, VoiceState } from "../src/state-types.js";

describe("the state each object is to hold", () => {
  it("is what a StateStore takes", () => {
    // Checked by the compiler: a state that is not a record of its fields is refused here.
    const stores = [
      new StateStore<ClientState>({ user: undefined }),
      new StateStore<DispatchState>({ connection: { kind: "connecting" }, workerId: undefined, activeCount: 0 }),
      new StateStore<VoiceState>({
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
});
