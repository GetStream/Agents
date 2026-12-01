import { SocketClosedError } from "./socket-closed-error.js";

/**
 * A socket that went quiet: the router sends a `healthcheck` on a schedule, and nothing at all
 * arrived for several of them. A network that went away without a close (a laptop that slept,
 * a change of wifi) looks like this, since a browser is never shown the WebSocket pings that
 * would say so. The socket is taken for dropped, and dialled again when the session reconnects.
 */
export class SocketSilentError extends SocketClosedError {
  /** How long nothing arrived for, in milliseconds. */
  readonly silentForMs: number;

  constructor(silentForMs: number) {
    super(`nothing arrived on the socket for ${Math.round(silentForMs)} ms, past the router's healthchecks`);
    this.name = "SocketSilentError";
    this.silentForMs = silentForMs;
  }
}
