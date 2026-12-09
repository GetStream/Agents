import type { ScopedLogger } from "../logger.js";

/**
 * Reports what a listener or handler threw, without stopping the read it was called from or the
 * listeners after it. It is logged at `error`, so the app's sink hears of it, and also reported
 * the way a browser reports a DOM event listener's error, through `reportError`, where there is
 * one. Where there is none (Node, React Native) it goes to `console.error`, so a sink that keeps
 * the SDK quiet does not hide the app's own bug, and React Native still shows it in LogBox. Never
 * thrown again: a throw from nowhere would end a worker process over one page's mistake.
 *
 * `what` names what the listener was told, for the log line: `"message events"`.
 */
export function reportListenerError(cause: unknown, logger: ScopedLogger, what: string): void {
  logger.error(`a handler of ${what} threw, and goes on hearing them`, cause);
  const report = (globalThis as { reportError?: (error: unknown) => void }).reportError;
  if (typeof report === "function") {
    report(cause);
  } else {
    console.error(cause);
  }
}
