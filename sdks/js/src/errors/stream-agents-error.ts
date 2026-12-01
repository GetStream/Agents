/**
 * What every error this package throws extends, so one `catch` can tell the SDK's failures
 * from anything else, and ask whether trying again could work.
 */
export class StreamAgentsError extends Error {
  /**
   * Whether the same call could work if it were made again, as it is: a request that got no
   * answer or met a failure of the router's own, or a socket that dropped. One the caller has
   * to change first, such as a refused or invalid request, is not.
   */
  get retryable(): boolean {
    return false;
  }
}
