import { StreamAgentsError } from "./stream-agents-error.js";

/**
 * Joining the call, the microphone or the camera failed for a reason of Stream Video's or the
 * browser's, such as a denied permission or a call that could not be reached. Its message is
 * theirs, and `cause` is what they threw, so `voice.state.failure` is one type whatever failed.
 */
export class CallFailedError extends StreamAgentsError {
  constructor(cause: unknown) {
    super(cause instanceof Error ? cause.message : String(cause), { cause });
    this.name = "CallFailedError";
  }
}

/** `cause` as it was when it is one of this package's errors, and as a `CallFailedError` otherwise. */
export function callFailure(cause: unknown): StreamAgentsError {
  return cause instanceof StreamAgentsError ? cause : new CallFailedError(cause);
}
