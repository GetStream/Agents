/**
 * Reports what a listener or handler threw, without stopping the read it was called from or the
 * listeners after it: the way a browser reports a DOM event listener's error, through
 * `reportError`, where there is one. Where there is none, as in Node, it is written to the
 * console rather than thrown again, since a throw from nowhere would end a worker process over
 * one page's mistake.
 */
export function reportListenerError(cause: unknown): void {
  const report = (globalThis as { reportError?: (error: unknown) => void }).reportError;
  if (typeof report === "function") {
    report(cause);
    return;
  }
  console.error(cause);
}
