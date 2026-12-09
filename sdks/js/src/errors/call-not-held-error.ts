import { StreamAgentsError } from "./stream-agents-error.js";

/** What `disallowInterruptions` rejects with when the call had already been stopped. */
export class CallNotHeldError extends StreamAgentsError {
  constructor(id: string) {
    super(`the call ${id} was stopped before it could be held`);
    this.name = "CallNotHeldError";
  }
}
