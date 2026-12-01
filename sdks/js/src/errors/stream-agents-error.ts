/**
 * What every error this package throws extends, so one `catch` can tell the SDK's failures
 * from anything else, and ask whether trying again could work.
 */
export class StreamAgentsError extends Error {
  /**
   * Whether the same call is safe to make again, as it is, and could work: a request that got
   * no answer or met a failure of the router's own and repeats nothing if it did arrive, or a
   * socket that dropped. One the caller has to change first, such as a refused or invalid
   * request, is not, and nor is one that may already have done its work, such as a POST that
   * got no answer: making it again could make a spend grant twice.
   */
  get retryable(): boolean {
    return false;
  }
}
