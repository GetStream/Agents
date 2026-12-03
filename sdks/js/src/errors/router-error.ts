import type { components } from "../generated/api.js";
import { StreamAgentsError } from "./stream-agents-error.js";

/**
 * The kind of failure, which decides the status: one the spec names, or one a newer router
 * added. Typed open rather than refused, because a failure is worth more read than dropped.
 */
export type RouterErrorType = components["schemas"]["ErrorType"] | (string & {});

/** What the router said went wrong. */
export class RouterError extends StreamAgentsError {
  /** The HTTP status, or 0 when the request never got an answer. */
  readonly status: number;
  /** The method and path that was asked for, for a log line that says which call failed. */
  readonly operation: string;
  /** The kind of failure, or undefined when the body was not the router's. */
  readonly type: RouterErrorType | undefined;
  /**
   * What went wrong. A program branches on it: `not_configured`, `validation_failed`,
   * `not_found` and others. The router adds more codes, so expect a code that this SDK does
   * not know.
   */
  readonly code: string | undefined;
  /** Where the code is explained. */
  readonly docUrl: string | undefined;
  /**
   * The response's `X-Request-Id`, which is what to quote to support: a 500 says only
   * "something went wrong", and this is how the rest of it is found.
   */
  readonly requestId: string | undefined;
  /**
   * How long the router asked to be left before the call is made again, in milliseconds, from
   * its `Retry-After`: a 429 for too many guests minted from one address, a concurrency or user
   * limit, or a 503 while spend cannot be checked. Undefined when it named no wait.
   */
  readonly retryAfterMs: number | undefined;
  /** Whether making the call again repeats nothing it did. */
  private readonly idempotent: boolean;

  constructor(
    status: number,
    operation: string,
    message: string,
    detail: {
      readonly type?: RouterErrorType | undefined;
      readonly code?: string | undefined;
      readonly docUrl?: string | undefined;
      readonly requestId?: string | undefined;
      readonly retryAfterMs?: number | undefined;
      /**
       * Whether making the call again repeats nothing it did, as the request that failed said.
       * Left out, it is read from the method: a GET, a PUT or a DELETE is, a POST is not.
       */
      readonly idempotent?: boolean | undefined;
      /** What failed underneath, such as the network error a request that never arrived hit. */
      readonly cause?: unknown;
    } = {},
  ) {
    super(message, detail.cause === undefined ? undefined : { cause: detail.cause });
    this.name = "RouterError";
    this.status = status;
    this.operation = operation;
    this.type = detail.type;
    this.code = detail.code;
    this.docUrl = detail.docUrl;
    this.requestId = detail.requestId;
    this.retryAfterMs = detail.retryAfterMs;
    this.idempotent = detail.idempotent ?? /^(GET|HEAD|PUT|DELETE) /.test(operation);
  }

  /**
   * A request told to slow down, which the router refused before doing anything, or one that
   * got no answer, timed out or met a router failure, when making it again repeats nothing.
   */
  override get retryable(): boolean {
    if (this.status === 429) {
      return true;
    }
    return this.idempotent && (this.status === 0 || this.status === 408 || this.status >= 500);
  }

  /**
   * The router's `server_side_only` refusal: a path, or a field, that only a backend may
   * send. Not every 403: a suspended account, a tier limit and an app that admits no guests
   * are 403s with codes of their own.
   */
  get isServerSideOnly(): boolean {
    return this.status === 403 && this.code === "server_side_only";
  }
}

/**
 * Turns a response that was not a success into the error it reports.
 *
 * Every failure the router answers is `{"error": {"message", "type", "code", "doc_url"}}`,
 * but a 502 from something in front of it, an empty body or an older router's
 * `{"error": "..."}` is not, so those keep their text as the message and leave the rest
 * undefined rather than fail to parse: a JSON error in place of the router's would hide
 * what went wrong. The request id is read either way, since a proxy may still pass it on.
 */
export async function errorOf(
  response: Response,
  operation: string,
  answeredBy = "the router",
  idempotent?: boolean,
): Promise<RouterError> {
  const requestId = response.headers.get("X-Request-Id") || undefined;
  const retryAfter = retryAfterMs(response);
  const text = await response.text().catch(() => "");
  const error = envelopeOf(text);
  const message = stringOf(error?.["message"]);
  if (!error || !message) {
    return new RouterError(
      response.status,
      operation,
      clipped(text.trim()) || `${answeredBy} answered ${response.status}`,
      { requestId, retryAfterMs: retryAfter, idempotent },
    );
  }
  return new RouterError(response.status, operation, message, {
    type: stringOf(error["type"]),
    code: stringOf(error["code"]),
    docUrl: stringOf(error["doc_url"]),
    requestId,
    retryAfterMs: retryAfter,
    idempotent,
  });
}

/** What the response's `Retry-After` asks for, in milliseconds, as seconds or as a date. */
export function retryAfterMs(response: Response): number | undefined {
  const header = response.headers.get("Retry-After");
  if (!header) {
    return undefined;
  }
  const seconds = Number(header);
  if (Number.isFinite(seconds)) {
    return Math.max(0, seconds * 1000);
  }
  const at = Date.parse(header);
  return Number.isNaN(at) ? undefined : Math.max(0, at - Date.now());
}

/** The envelope's `error` object, or undefined when the body is anything else. */
function envelopeOf(text: string): Record<string, unknown> | undefined {
  let parsed: unknown;
  try {
    parsed = JSON.parse(text);
  } catch {
    return undefined;
  }
  return objectOf(objectOf(parsed)?.["error"]);
}

function objectOf(value: unknown): Record<string, unknown> | undefined {
  return typeof value === "object" && value !== null && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : undefined;
}

function stringOf(value: unknown): string | undefined {
  return typeof value === "string" && value ? value : undefined;
}

/**
 * How much of a body that is not the router's own envelope becomes an error's message. Enough to
 * read what a proxy or a gateway said; past it is a whole HTML page, or a request echoed back,
 * which an app would log and show in full.
 */
const MAX_MESSAGE_CHARS = 1024;

/** `text`, cut to `MAX_MESSAGE_CHARS` with an ellipsis where it was cut, never inside an emoji's pair. */
export function clipped(text: string): string {
  if (text.length <= MAX_MESSAGE_CHARS) {
    return text;
  }
  const high = text.charCodeAt(MAX_MESSAGE_CHARS - 1);
  const end = high >= 0xd800 && high <= 0xdbff ? MAX_MESSAGE_CHARS - 1 : MAX_MESSAGE_CHARS;
  return `${text.slice(0, end)}…`;
}
