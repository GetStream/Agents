import * as scopedLogger from "@stream-io/logger";
import {RouterError, SocketClosedError} from "./errors/index.js";

/**
 * The parts of the SDK that log, each configured on its own or through `default`:
 *
 * - `agents:dispatch`: a worker running the app's tools, the tools it runs and how their calls went.
 * - `agents:session`: a session's socket dropping, being dialled again and resuming, and the
 *   app's own listeners that threw.
 * - `agents:stream`: the Stream Chat and Video clients built for the user.
 */
export type AgentsLoggerScope = "agents:dispatch" | "agents:session" | "agents:stream";

/** @internal */
export type ScopedLogger = scopedLogger.Logger<AgentsLoggerScope>;

export { LogLevelEnum } from "@stream-io/logger";
export type { ConfigureLoggersOptions, LogLevel, Sink } from "@stream-io/logger";

/**
 * Where everything this SDK logs goes, as `chatLoggerSystem` and `videoLoggerSystem` are for
 * Stream Chat and Video: at `info` and above, to the console, until it is configured. One
 * configuration covers every client in the app, not only the one it was given to:
 *
 * ```ts
 * agentsLoggerSystem.configureLoggers({
 *   default: { level: "warn", sink: (level, message, ...data) => myLogger[level](message, ...data) },
 *   "agents:dispatch": { level: "info" },
 * });
 * ```
 */
export const agentsLoggerSystem = scopedLogger.createLoggerSystem<AgentsLoggerScope>();

/** How far down a chain of causes is looked, which a cause that loops back would make endless. */
const MAX_CAUSES = 16;

/**
 * @internal
 * What `error` is written to the log as: its name, and its message where that names nothing of
 * the network. A router's refusal is its status, code and the request id support asks for, since
 * its reason is the router's own text. A socket that closed is its code: its message can name
 * the router's URL. A request that got no answer, or a failure caused by one, is its name alone:
 * its message, and its cause's, can name the router's host and port. Anything else, such as what
 * the app's own tool, handler or token source threw, keeps its message.
 */
export function described(error: unknown): string {
  if (!(error instanceof Error)) {
    return String(error);
  }
  if (error instanceof RouterError) {
    if (error.status === 0) {
      return `${error.name}, no answer${error.requestId ? `, request ${error.requestId}` : ""}`;
    }
    return `HTTP ${error.status}${error.code ? ` ${error.code}` : ""}${error.requestId ? `, request ${error.requestId}` : ""}`;
  }
  if (error instanceof SocketClosedError) {
    return error.code === undefined ? error.name : `${error.name} ${error.code}`;
  }
  if (reachedForTheNetwork(error) || !error.message) {
    return error.name;
  }
  return `${error.name}: ${error.message}`;
}

/** Whether what caused this was a failure to reach the router, whose message can name its host. */
function reachedForTheNetwork(error: Error): boolean {
  let at: unknown = error;
  for (let depth = 0; depth < MAX_CAUSES && at instanceof Error; depth += 1) {
    if ((at instanceof RouterError && at.status === 0) || at instanceof SocketClosedError) {
      return true;
    }
    const next: unknown = at.cause;
    if (next === at) {
      break;
    }
    at = next;
  }
  return false;
}
