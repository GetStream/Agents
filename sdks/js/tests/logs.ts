import { agentsLoggerSystem, type LogLevel } from "../src/index.js";

/** One line the SDK logged. */
export interface Logged {
  level: LogLevel;
  message: string;
  data: unknown[];
}

/**
 * Keeps the SDK's log out of the test output. Loaded before every test file (`--import` in the
 * `test` scripts), and called again by a test that captured the log, to put it back.
 */
export function quiet(): void {
  agentsLoggerSystem.restoreDefaults();
  agentsLoggerSystem.configureLoggers({ default: { sink: () => undefined } });
}

/** What the SDK logs from now on, at every level, until `quiet()`. */
export function captureLogs(): Logged[] {
  const lines: Logged[] = [];
  agentsLoggerSystem.configureLoggers({
    default: { level: "trace", sink: (level, message, ...data) => lines.push({ level, message, data }) },
  });
  return lines;
}

/** The messages of `lines`, as the console would show them. */
export function messages(lines: readonly Logged[]): string[] {
  return lines.map(({ message }) => message);
}

quiet();
