import { StreamAgentsError } from "./stream-agents-error.js";

/**
 * The router would not run a worker's hosted tools for an agent.
 *
 * Kept apart from RouterError because no request failed: the socket is fine, and asking
 * again would only be told the same thing.
 */
export class HostingRefusedError extends StreamAgentsError {
  /** Why the router said no. */
  readonly reason: string;

  constructor(reason: string) {
    super(`the router refused to host tools: ${reason}`);
    this.name = "HostingRefusedError";
    this.reason = reason;
  }
}
