import { StreamAgentsError } from "./stream-agents-error.js";

/** A socket that is no longer open was written to. */
export class SocketClosedError extends StreamAgentsError {
  /**
   * The close code the socket ended with, when it was closed rather than failed: 1011 or 1012
   * for a router going away, 4009 for a reader that fell behind. Undefined otherwise.
   */
  readonly code: number | undefined;

  constructor(message = "the socket is not open", code?: number) {
    super(message);
    this.name = "SocketClosedError";
    this.code = code;
  }

  /** A socket that dropped can be opened again. */
  override get retryable(): boolean {
    return true;
  }
}
