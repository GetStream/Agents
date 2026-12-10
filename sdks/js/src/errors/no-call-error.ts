import { StreamAgentsError } from "./stream-agents-error.js";

/**
 * A session's timeline or decisions were asked for, and it has no call to read them from.
 *
 * A session starts a new call each time voice is started or stopped on it, and the timeline
 * and decisions are its newest call's. A session held only in writing, an incognito one, or
 * one the router does not know has none.
 */
export class NoCallError extends StreamAgentsError {
  /** The session that has no call. */
  readonly sessionId: string;

  constructor(sessionId: string) {
    super(`the session has no call: ${sessionId}`);
    this.name = "NoCallError";
    this.sessionId = sessionId;
  }
}
