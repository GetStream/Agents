// Request options that let a caller hear what happened to a request on its way to the router.
// The client reads them; the callers pass them. They live apart from the client so a module the
// client imports can pass them without importing the client back.

export const ON_RETRY = Symbol("stream-agents.onRetry");

/**
 * @internal Request options that call `heard` each time the request is sent again, for a caller
 * whose answer means something different when the router may have seen it before.
 */
export function onRetry(heard: () => void): Record<never, never> {
  return { [ON_RETRY]: heard };
}

export const ON_ARRIVAL = Symbol("stream-agents.onArrival");

/**
 * @internal Request options that call `heard` once the request may have been acted on: any
 * answer but a refusal (4xx), or a failure after the connection may have carried it, such as one
 * dropped before the answer or a router too slow to begin one. A request whose connection never
 * opened, or that was never sent because its token could not be had, never calls it.
 */
export function onArrival(heard: () => void): Record<never, never> {
  return { [ON_ARRIVAL]: heard };
}
