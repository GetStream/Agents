import type { Schemas } from "../src/client.js";
import type { ConnectionState } from "../src/reconnect.js";
import { SessionFold } from "../src/session-state.js";
import type { SessionState } from "../src/state-types.js";

/**
 * A session's state folded from frames handed over one at a time, with the time each arrived:
 * what a session makes of its socket, without a socket.
 */
export class Folded {
  private readonly fold: SessionFold;
  private named = 0;

  /** `session` is the session as opened: one with a `call_id` has the agent on a call. */
  constructor(connected = true, session: Partial<Schemas["Session"]> = {}) {
    const connection: ConnectionState = connected ? { kind: "connected" } : { kind: "disconnected", reason: "unwatched" };
    this.fold = new SessionFold({ session: { id: "s1", ...session } as Schemas["Session"], connection });
  }

  /** The state as the frames so far leave it. */
  readonly get = (): SessionState => this.fold.state;

  /** Folds one frame in, as though it arrived at `now`. */
  observe(frame: Record<string, unknown>, now?: number): void {
    this.fold.apply({ type: "frame", frame }, now);
  }

  /** What the caller typed, before the router confirmed hearing it. Returns what takes it back out. */
  said(text: string, now?: number): () => void {
    const id = `typed-${++this.named}`;
    this.fold.apply({ type: "said", id, text }, now);
    return () => this.fold.apply({ type: "unsaid", id });
  }

  /** The socket stopped for good. */
  disconnected(cause?: Error): void {
    this.fold.apply({ type: "connection", connection: { kind: "disconnected", reason: "ended", ...(cause ? { cause } : {}) } });
  }
}
