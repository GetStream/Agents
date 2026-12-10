import { StreamAgentsError } from "./stream-agents-error.js";

/**
 * What `AgentChat.decide` answers for a call neither its session nor a loaded reply of the
 * agent's shows waiting, such as one already answered, so the card can offer to try again.
 */
export class ToolCallNotShownError extends StreamAgentsError {
  readonly toolCallId: string;

  constructor(toolCallId: string) {
    super(`No loaded message shows the tool call ${toolCallId} waiting for an answer`);
    this.name = "ToolCallNotShownError";
    this.toolCallId = toolCallId;
  }
}
