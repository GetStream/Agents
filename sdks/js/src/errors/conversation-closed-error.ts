import { StreamAgentsError } from "./stream-agents-error.js";

/** What an `AgentChat` that was closed answers whatever is asked of it after. */
export class ConversationClosedError extends StreamAgentsError {
  constructor() {
    super("The conversation was closed");
    this.name = "ConversationClosedError";
  }
}
