import { StreamAgentsError } from "./stream-agents-error.js";

/** A socket that is no longer open was written to. */
export class SocketClosedError extends StreamAgentsError {
  constructor(message = "the socket is not open") {
    super(message);
    this.name = "SocketClosedError";
  }

  /** A socket that dropped can be opened again. */
  override get retryable(): boolean {
    return true;
  }
}
