import { StreamAgentsError } from "./stream-agents-error.js";

/**
 * What `decide` answers for a call the conversation shows waiting for somebody other than the
 * user signed in here: it is theirs to answer, so nothing is sent.
 */
export class ToolCallNotYoursError extends StreamAgentsError {
  readonly toolCallId: string;
  /** Who the call waits for. */
  readonly waitsFor: string;

  constructor(toolCallId: string, waitsFor: string) {
    super(`The tool call ${toolCallId} waits for ${waitsFor} to answer it, not this user`);
    this.name = "ToolCallNotYoursError";
    this.toolCallId = toolCallId;
    this.waitsFor = waitsFor;
  }
}
