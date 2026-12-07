import { StateStore } from "@stream-io/state-store";

import {
  Backend,
  type BackendOptions,
  type StreamUser,
  type TokenSource,
  type UserTokenOptions,
  type VerifiedToken,
} from "./backend.js";
import { Connections } from "./connections.js";
import { ConfigurationError, errorOf, retryAfterMs, RouterError } from "./errors/index.js";
import type { components, paths } from "./generated/api.js";
import {
  ANONYMOUS_GUEST_REFUSED,
  browserStore,
  claimGuestUser,
  forgetGuest,
  guestTokens,
  guestUser,
  type Guest,
  type GuestStore,
  type GuestUserOptions,
} from "./guests.js";
import { Dispatch } from "./dispatch.js";
import { AgentHandle } from "./handle.js";
import { Memories } from "./memories.js";
import { Router, type RouterOptions } from "./router.js";
import { ScheduledTasks } from "./scheduled-tasks.js";
import { Simulations } from "./simulations.js";
import { SpendLimits } from "./spend-limits.js";
import type { ClientState } from "./state-types.js";
import { StreamPeers, type StreamClients } from "./stream.js";
import { Teams } from "./teams.js";
import { anySignal, Tools } from "./tools.js";
import { agentsLoggerSystem, type AgentsLoggerScope, type ConfigureLoggersOptions } from "./logger.js";

export interface ClientOptions extends BackendOptions {
  /**
   * Where the SDK's log lines go and from which level, by scope, with `default` for every scope
   * not named: handed to `agentsLoggerSystem.configureLoggers`. Without it the SDK logs at
   * `info` and above to the console. It configures the SDK, not this client alone: every
   * client logs the same way, and a client given none leaves the configuration as it is.
   *
   * ```ts
   * new Client({ logOptions: { default: { level: "warn" }, "agents:dispatch": { level: "info" } } });
   * ```
   */
  logOptions?: ConfigureLoggersOptions<AgentsLoggerScope>;
}

/** The schemas from the spec, so callers can name a request or a response they build. */
export type Schemas = components["schemas"];

/** The methods the router serves. */
export type Method = "get" | "post" | "put" | "patch" | "delete";

type Operation<P extends keyof paths, M extends Method> = M extends keyof paths[P]
  ? NonNullable<paths[P][M]>
  : never;

/** The paths that answer to one method, which is what keeps `get` off a POST-only path. */
export type PathsWith<M extends Method> = {
  [P in keyof paths]: [Operation<P, M>] extends [never] ? never : P;
}[keyof paths];

type ParametersOf<Op> = Op extends { readonly parameters: infer P } ? P : unknown;

/**
 * The parameters an operation takes, with a query value allowed to be undefined.
 *
 * A caller passing one through from somewhere that may not have it should not have to
 * build the object conditionally: an undefined value is left off the query string rather
 * than sent as the word.
 */
type QueryOf<P> = {
  [K in keyof P]: K extends "query"
    ? { [Q in keyof NonNullable<P[K]>]: NonNullable<P[K]>[Q] | undefined }
    : P[K];
};

/**
 * The JSON body an operation takes, required exactly when the spec requires it.
 *
 * Three cases rather than two, because an optional body and no body at all are different:
 * attaching a number takes one and does not need one, and a caller should be able to leave
 * it out without being able to invent one where the spec has none.
 */
type BodyOf<Op> = Op extends {
  readonly requestBody: { readonly content: { readonly "application/json": infer B } };
}
  ? { readonly body: B }
  : Op extends {
        readonly requestBody?: { readonly content: { readonly "application/json": infer B } };
      }
    ? { readonly body?: B }
    : { readonly body?: never };

/**
 * Everything one call needs, taken from the operation.
 *
 * The generated `parameters` already says which of `path` and `query` an operation has and
 * which are required, so it is reused rather than restated: an endpoint that grows a
 * required parameter starts failing to compile here.
 */
export type RequestOptions<Op> = QueryOf<Omit<ParametersOf<Op>, "header" | "cookie">> &
  BodyOf<Op> & {
    readonly signal?: AbortSignal;
    /** Sent alongside the credentials, for a header a deployment of its own wants. */
    readonly headers?: Readonly<Record<string, string>>;
    /**
     * Whether sending the request twice does what sending it once does, so a failure in
     * between may be retried. GET, PUT and DELETE are; a POST or PATCH is only when it says
     * so, such as one carrying a request id the router answers once.
     */
    readonly idempotent?: boolean;
  };

type ResponsesOf<Op> = Op extends { readonly responses: infer R } ? R : never;

/**
 * What a call answers with.
 *
 * 204 has no body and becomes void, which is most of the ways a session is acted on.
 */
export type Result<Op> = {
  [S in Extract<keyof ResponsesOf<Op>, 200 | 201 | 202 | 204>]: ResponsesOf<Op>[S] extends {
    content: { readonly "application/json": infer B };
  }
    ? B
    : ResponsesOf<Op>[S] extends { content: { readonly "text/event-stream": string } }
      ? ReadableStream<Uint8Array>
      : ResponsesOf<Op>[S] extends { content: { readonly "text/plain": string } }
        ? string
        : void;
}[Extract<keyof ResponsesOf<Op>, 200 | 201 | 202 | 204>];

/** Whether the options can be left out entirely, which they can when nothing is required. */
type Arguments<Op> = Record<string, never> extends RequestOptions<Op>
  ? [options?: RequestOptions<Op>]
  : [options: RequestOptions<Op>];

/**
 * The router's API, as resources: `api.simulations`, `api.memories`, `api.agent(name)`.
 *
 * ```ts
 * const api = new Client();
 * const simulation = await api.simulations.create({ name, config_id, scenario, assertion });
 * const session = await api.agent("docs").sessions.create();
 * ```
 *
 * Underneath, `get`, `post`, `put`, `patch` and `delete` take any path in the spec, typed from
 * it. They are what the resources are built on, and the way to reach an endpoint no resource
 * covers yet; code a customer reads uses the resource.
 */
export class Client {
  readonly backend: Backend;
  /** What the app's agents remember about its users. */
  readonly memories: Memories;
  /** Conversations to test an agent with, and their runs. */
  readonly simulations: Simulations;
  /** The reminders and later work agents hold for the user `setUser` named. */
  readonly scheduledTasks: ScheduledTasks;
  /** The customer's spend limits. Server side only. */
  readonly spendLimits: SpendLimits;
  /** The organization's teams and their spend limits. Server side only. */
  readonly teams: Teams;
  /** The accounts the app and its users hold at connectors, such as a user's Linear. Server side only. */
  readonly connections: Connections;
  /**
   * The app's tools, registered once for every agent and run by `runDispatch`. An agent is
   * offered one only where a tool group of its agent.yaml names it.
   */
  readonly tools = new Tools();
  /** @internal The chat and video clients this client's sessions share. */
  readonly peers: StreamPeers;
  /**
   * Who this client acts for, as one value: `user` is the person `setUser` named, only an id
   * for a client given no more than that, or undefined while nobody is signed in. For a page's
   * header, or anything that must change when the person does:
   *
   * ```ts
   * api.state.subscribeWithSelector(({ user }) => ({ user }), ({ user }) => show(user));
   * ```
   */
  readonly state: StateStore<ClientState>;
  /**
   * What is told whose client this is now, each time that changes: the sessions opened on it.
   * Held weakly, so a session nobody else holds, such as one never watched or closed, is not
   * kept alive by the client it was opened on.
   */
  private readonly followers = new Set<{ deref(): UserFollower | undefined }>();
  /** How many followers there may be before the ones gone are swept out. */
  private sweepAt = 64;

  constructor(options: Backend | ClientOptions = {}) {
    if (options instanceof Backend) {
      this.backend = options;
    } else {
      const { logOptions, ...backend } = options;
      this.backend = new Backend(backend);
      if (logOptions) {
        agentsLoggerSystem.configureLoggers(logOptions);
      }
    }
    this.memories = new Memories(this);
    this.simulations = new Simulations(this);
    this.scheduledTasks = new ScheduledTasks(this);
    this.spendLimits = new SpendLimits(this);
    this.teams = new Teams(this, this.spendLimits);
    this.connections = new Connections(this);
    this.peers = new StreamPeers(this.backend);
    this.state = new StateStore<ClientState>(Object.freeze({ user: userOf(this.backend, undefined) }));
    // Also a user changed on the backend itself, rather than through this client.
    this.backend.onUserChange(() => this.userChanged());
  }

  /**
   * Says who this client is acting for, and hands over the token that proves it.
   *
   * ```ts
   * const api = new Client({ url: accelerate, apiKey });
   * await api.setUser({ id: "jlahey", name: "Jim Lahey" }, userToken);
   * ```
   *
   * From here on the conversations this client opens belong to that user, and the ones it
   * lists are that user's own. A browser gets the token from the app's own backend, which is
   * the thing that authenticated them; nothing here mints it, because minting it needs the
   * secret and a secret in a page is a secret published.
   *
   * Another user than the one set disconnects the Stream clients `session.chat()` and
   * `session.video()` built for the last one, which would go on receiving what was theirs; the
   * next ones open once they are. The sessions this client opened as the last one let go of
   * their conversations, as `detach` does, and say so: their `connection` is `disconnected`
   * with `signed_out`. The same user with a new token keeps both.
   */
  setUser(user: StreamUser | string, token: TokenSource): Promise<void>;
  /**
   * Acts as a guest from `guestUser`, with the token it was minted with. One from a store is
   * renewed through it once the router refuses that token or it is about to expire.
   */
  setUser(guest: Guest): Promise<void>;
  async setUser(user: StreamUser | string | Guest, token?: TokenSource): Promise<void> {
    if (isGuest(user)) {
      const renewing = token === undefined ? guestTokens(this, user) : undefined;
      // Only who they are goes on, never the token they carry, which would otherwise be sent to
      // Stream Chat and Video as a field of the user.
      await this.backend.setUser(
        { id: user.id, ...(user.name ? { name: user.name } : {}) },
        token ?? renewing ?? user.token,
        { renewsGuest: renewing !== undefined },
      );
    } else {
      await this.backend.setUser(user, token as TokenSource);
    }
  }

  /**
   * The token a backend hands to one user's device, naming the user's team and usage
   * categories, fixed when it is signed so the device cannot move its work to another team.
   * Server side only: it is signed with the secret.
   *
   * ```ts
   * const token = await api.createUserToken("user-42", { team: "finance" });
   * ```
   */
  createUserToken(userId: string, options: UserTokenOptions = {}): Promise<string> {
    return this.backend.createUserToken(userId, options);
  }

  /**
   * The claims of a token this app signed, or undefined when it is not one, as
   * `Backend.verifyUserToken`. Server side only. Read it before acting on a token a page sent,
   * such as claiming the guest it names:
   *
   * ```ts
   * const guest = await api.verifyUserToken(guestToken);
   * if (guest) await api.claimGuestUser(guest.user_id, account.id);
   * ```
   */
  verifyUserToken(token: string): Promise<VerifiedToken | undefined> {
    return this.backend.verifyUserToken(token);
  }

  /**
   * Forgets the user, which is what signing out is, and disconnects the Stream clients
   * `session.chat()` and `session.video()` built for them, so the device stops receiving their
   * messages and calls. It returns at once and the disconnect runs in the background; a client
   * opened next waits for it, up to `timeoutMs`, and `disconnect` does too. The sessions this
   * client opened as them let go of their conversations, which go on for the person's other
   * devices: each one's `connection` is `disconnected` with `signed_out`, and it is carried on
   * with `sessions.attach(id)` by whoever may. The clients the app gave with `use` stay
   * connected.
   */
  clearUser(): void {
    this.backend.clearUser();
  }

  /**
   * @internal Tells `follower` the id of whoever is signed in, the empty string for nobody, each
   * time `setUser` or `clearUser` is called, until the returned function is called or nothing
   * else holds `follower`.
   */
  onUser(follower: UserFollower): () => void {
    if (this.followers.size >= this.sweepAt) {
      for (const each of this.followers) {
        if (!each.deref()) {
          this.followers.delete(each);
        }
      }
      this.sweepAt = Math.max(64, this.followers.size * 2);
    }
    // Hermes, React Native's engine, has no WeakRef: there a follower is held until it lets go,
    // which a session does when it ends.
    const held = typeof WeakRef === "function" ? new WeakRef(follower) : { deref: () => follower };
    this.followers.add(held);
    return () => {
      this.followers.delete(held);
    };
  }

  /** Whose client this is changed, or their token did: the state, the Stream clients and the sessions follow. */
  private userChanged(): void {
    const { user: before } = this.state.getLatestValue();
    const user = userOf(this.backend, before);
    if (user !== before) {
      this.state.next(Object.freeze({ user }));
    }
    this.peers.followUser();
    for (const held of [...this.followers]) {
      const follower = held.deref();
      if (follower) {
        follower.followUser(this.backend.userId);
      } else {
        this.followers.delete(held);
      }
    }
  }

  /**
   * Hands over the app's own `StreamChat` and `StreamVideoClient`, so every session opens on
   * them rather than on second ones. Connecting them, as the user `setUser` named, stays the
   * app's job, and `disconnect` leaves them alone.
   *
   * ```ts
   * api.use({ chat: streamChat, video: videoClient });
   * ```
   */
  use(clients: StreamClients): void {
    this.peers.use(clients);
  }

  /**
   * Disconnects the Stream chat and video clients `session.chat()` and `session.video()`
   * built, once any a sign-out let go of are. Closing a session leaves them connected, since
   * other sessions share them.
   */
  disconnect(): Promise<void> {
    return this.peers.disconnect();
  }

  /**
   * Search, the one routed modality a device may reach, under a stored router config and with
   * cost labels when given. No request is made until a call.
   *
   * ```ts
   * const answer = await api.router({ config: "healthcare" }).search("what changed in the pricing page");
   * ```
   */
  router(options: RouterOptions = {}): Router {
    return new Router(this, options);
  }

  /**
   * An agent, by the name it is configured under.
   *
   * ```ts
   * const agent = api.agent("docs");
   * ```
   *
   * No request is made: this is the name in a wrapper, and a name that matches nothing is
   * refused when a session is opened rather than here. Which means addressing an agent costs
   * nothing, and is the same line whether the config was written this morning or last year.
   */
  agent(name: string): AgentHandle {
    return new AgentHandle(this, name);
  }

  /**
   * Runs the app's tools for every session they are offered to, whoever opened it, until
   * `signal` aborts. A tool's own `timeoutMs` is how long the router waits for one of its
   * calls; without one it waits 30 seconds. A worker that also answers calls or messages
   * hosts the tools with `dispatch.host(client)` instead.
   *
   * It logs the tools it runs as it starts, a tool that throws, and every minute that saw
   * calls, how many it has handled, how long they took and how many failed, under the
   * `agents:dispatch` scope of `agentsLoggerSystem`.
   *
   * ```ts
   * const client = new Client();
   * client.tools.register({ name: "weather_lookup", description: "Look up the weather", run });
   * await client.runDispatch();
   * ```
   */
  runDispatch(signal?: AbortSignal): Promise<void> {
    return new Dispatch({ client: this }).host(this).run(signal);
  }

  /**
   * Gets or creates a guest, so somebody can talk to an agent before they sign up.
   *
   * Remembered in a cookie or in localStorage where there is one, so reloading the page is
   * the same guest with the same history rather than a stranger. Nothing is remembered on a
   * server, where there is no "this person" to remember.
   *
   * Called from a page, it asks anonymously, which Stream's hosted router refuses with a
   * `ConfigurationError`: there the app's backend calls it with its secret and hands the page
   * the guest for `setUser`.
   */
  guestUser(options: GuestUserOptions = {}, store?: GuestStore): Promise<Guest> {
    return store === undefined
      ? guestUser(this, options)
      : guestUser(this, options, store);
  }

  /** Forgets the remembered guest of this client's app, which is what signing in has to do. */
  forgetGuest(store?: GuestStore): void {
    return forgetGuest(store ?? browserStore(this));
  }

  /**
   * Moves a guest's conversations onto the account they turned out to be.
   *
   * Server side only: only the backend that just authenticated the account knows which guest
   * it was, and a page able to ask could claim anybody's conversations by guessing an id.
   */
  claimGuestUser(
    guest: Guest | string,
    real: StreamUser | string,
  ): Promise<Schemas["ClaimGuestResult"]> {
    return claimGuestUser(this, guest, real);
  }

  get<P extends PathsWith<"get">>(
    path: P,
    ...options: Arguments<Operation<P, "get">>
  ): Promise<Result<Operation<P, "get">>> {
    return this.send("get", path, options[0]);
  }

  post<P extends PathsWith<"post">>(
    path: P,
    ...options: Arguments<Operation<P, "post">>
  ): Promise<Result<Operation<P, "post">>> {
    return this.send("post", path, options[0]);
  }

  put<P extends PathsWith<"put">>(
    path: P,
    ...options: Arguments<Operation<P, "put">>
  ): Promise<Result<Operation<P, "put">>> {
    return this.send("put", path, options[0]);
  }

  patch<P extends PathsWith<"patch">>(
    path: P,
    ...options: Arguments<Operation<P, "patch">>
  ): Promise<Result<Operation<P, "patch">>> {
    return this.send("patch", path, options[0]);
  }

  delete<P extends PathsWith<"delete">>(
    path: P,
    ...options: Arguments<Operation<P, "delete">>
  ): Promise<Result<Operation<P, "delete">>> {
    return this.send("delete", path, options[0]);
  }

  private async send<T>(method: Method, template: string, options: unknown): Promise<T> {
    const {
      path,
      query,
      body,
      signal,
      headers,
      idempotent,
      [ON_RETRY]: resending,
      [ON_ARRIVAL]: arrived,
    } = (options ?? {}) as {
      path?: Record<string, string | number>;
      query?: Record<string, unknown>;
      body?: unknown;
      signal?: AbortSignal;
      headers?: Record<string, string>;
      idempotent?: boolean;
      [ON_RETRY]?: () => void;
      [ON_ARRIVAL]?: () => void;
    };

    const operation = `${method.toUpperCase()} ${template}`;
    const anonymously = operation === "POST /v1/agents/guests" && this.backend.anonymous;
    const retryable = idempotent ?? (method === "get" || method === "put" || method === "delete");
    const url = new URL(this.backend.url + fill(template, path));
    for (const [name, value] of Object.entries({ ...this.backend.query(), ...query })) {
      if (value === undefined || value === null) {
        continue;
      }
      for (const one of Array.isArray(value) ? value : [value]) {
        url.searchParams.append(name, String(one));
      }
    }

    // The token the last attempt carried, so a 401 forgets that one and not a newer one, and
    // the user it was sent for, read before the token, so a 401 is retried only as them.
    let sent: string | undefined;
    let sentFor = "";
    const attempt = async (): Promise<Response> => {
      sentFor = this.backend.userId;
      const credentials = await this.backend.headers(anonymously);
      sent = credentials["Authorization"]?.replace(/^Bearer /, "");
      const request: RequestInit = {
        method: method.toUpperCase(),
        headers: { ...credentials, ...headers },
      };
      if (body !== undefined) {
        request.headers = { ...request.headers, "Content-Type": "application/json" };
        request.body = JSON.stringify(body);
      }
      // Timed only until the answer begins: the timer is cleared once fetch resolves, so the
      // body that follows, an event stream above all, is read for as long as it takes.
      const { timeoutMs } = this.backend;
      const late = timeoutMs > 0 ? new AbortController() : undefined;
      const timer = late ? setTimeout(() => late.abort(), timeoutMs) : undefined;
      const stops = [signal, late?.signal].filter((each): each is AbortSignal => each !== undefined);
      if (stops.length > 0) {
        request.signal = anySignal(stops);
      }
      // Read before the request goes: a network that drops while it is on its way may have
      // carried it, and saying offline by the time it fails proves nothing.
      const offline = (globalThis as { navigator?: { onLine?: boolean } }).navigator?.onLine === false;
      try {
        const response = await this.backend.request(url.toString(), request);
        // A refusal is the router not acting on it, whatever it was refused for.
        if (response.status < 400 || response.status >= 500) {
          arrived?.();
        }
        return response;
      } catch (cause) {
        if (!offline && !neverConnected(cause)) {
          arrived?.();
        }
        // The caller's own abort is theirs to see as it is: reported as a router that could
        // not be reached, a caller retrying those would send again what it just cancelled.
        if (signal?.aborted) {
          throw signal.reason ?? cause;
        }
        // A request that never arrived is reported as such rather than as a status, because
        // a caller retrying on a network failure and one retrying on a 500 are different. One
        // the router did not start answering in time is the same: it may never have arrived.
        const why = late?.signal.aborted
          ? `the router did not start answering within ${timeoutMs} ms`
          : `could not reach the router: ${String(cause)}`;
        throw new RouterError(0, operation, why, { cause, idempotent: retryable });
      } finally {
        clearTimeout(timer);
      }
    };

    let retries = 0;
    let refreshed = false;
    while (true) {
      let response: Response;
      try {
        response = await attempt();
      } catch (cause) {
        if (!(cause instanceof RouterError) || !retryable || retries >= this.backend.maxRetries) {
          throw cause;
        }
        await pause(backoff(retries), signal);
        retries += 1;
        resending?.();
        continue;
      }

      // A 401 is the token having expired more often than anything else, so a token function
      // is asked for a fresh one and the request sent once more. Once: a second refusal is the
      // token being wrong rather than old, and asking again would only ask the app's backend
      // the same question in a loop.
      if (response.status === 401 && !refreshed && !anonymously && this.backend.expireToken(sent, sentFor)) {
        refreshed = true;
        await response.body?.cancel();
        continue;
      }

      // A router that is busy or being replaced says so with these, and answers the same
      // request a moment later. Only one that is safe to send twice is, and only a few times:
      // past that the failure is the caller's to see rather than this client's to hide.
      if (retryable && TRANSIENT.has(response.status) && retries < this.backend.maxRetries) {
        const after = retryAfterMs(response);
        if (after === undefined || after <= MAX_RETRY_AFTER_MS) {
          await response.body?.cancel();
          await pause(after ?? backoff(retries), signal);
          retries += 1;
          resending?.();
          continue;
        }
      }

      if (anonymously && response.status === 401) {
        throw new ConfigurationError(ANONYMOUS_GUEST_REFUSED);
      }
      if (!response.ok) {
        throw await errorOf(response, operation, "the router", retryable);
      }
      const mediaType = response.headers.get("Content-Type")?.split(";")[0]?.trim().toLowerCase();
      if (
        response.status === 204 ||
        (response.headers.get("Content-Length") === "0" &&
          mediaType !== "text/plain" && mediaType !== "text/event-stream")
      ) {
        return undefined as T;
      }
      if (mediaType === "text/event-stream") {
        if (!response.body) {
          throw new RouterError(response.status, operation, "the router returned no event stream");
        }
        return response.body as T;
      }
      let content: string;
      try {
        content = await response.text();
      } catch (cause) {
        if (signal?.aborted) {
          throw signal.reason ?? cause;
        }
        if (retryable && retries < this.backend.maxRetries) {
          await pause(backoff(retries), signal);
          retries += 1;
          resending?.();
          continue;
        }
        throw new RouterError(0, operation, "the connection ended before the router's response was read", {
          cause,
          idempotent: retryable,
          requestId: response.headers.get("X-Request-Id") || undefined,
        });
      }
      if (mediaType === "text/plain") {
        return content as T;
      }
      try {
        return JSON.parse(content) as T;
      } catch (cause) {
        throw new RouterError(response.status, operation, "the router returned invalid JSON", {
          cause,
          requestId: response.headers.get("X-Request-Id") || undefined,
        });
      }
    }
  }
}

const ON_RETRY = Symbol("stream-agents.onRetry");

/**
 * @internal Request options that call `heard` each time the request is sent again, for a caller
 * whose answer means something different when the router may have seen it before.
 */
export function onRetry(heard: () => void): Record<never, never> {
  return { [ON_RETRY]: heard };
}

const ON_ARRIVAL = Symbol("stream-agents.onArrival");

/**
 * @internal Request options that call `heard` once the request may have been acted on: any
 * answer but a refusal (4xx), or a failure after the connection may have carried it, such as one
 * dropped before the answer or a router too slow to begin one. A request whose connection never
 * opened, or that was never sent because its token could not be had, never calls it.
 */
export function onArrival(heard: () => void): Record<never, never> {
  return { [ON_ARRIVAL]: heard };
}

/**
 * The failure codes of a connection that never opened, as Node names them: nothing was sent.
 * A browser names none, so one there counts as never sent only when it said it was offline as
 * the request started.
 */
const NEVER_CONNECTED: ReadonlySet<string> = new Set([
  "ECONNREFUSED",
  "ENOTFOUND",
  "EAI_AGAIN",
  "ENETUNREACH",
  "EHOSTUNREACH",
  "UND_ERR_CONNECT_TIMEOUT",
  // A certificate that did not verify: the handshake ended before anything was sent over it.
  "CERT_HAS_EXPIRED",
  "CERT_NOT_YET_VALID",
  "CERT_REVOKED",
  "DEPTH_ZERO_SELF_SIGNED_CERT",
  "SELF_SIGNED_CERT_IN_CHAIN",
  "UNABLE_TO_GET_ISSUER_CERT",
  "UNABLE_TO_GET_ISSUER_CERT_LOCALLY",
  "UNABLE_TO_VERIFY_LEAF_SIGNATURE",
]);

/** The prefixes of Node's codes for a TLS handshake that failed, before any request went over it. */
const HANDSHAKE_FAILED = ["ERR_SSL_", "ERR_TLS_"];

/** Whether a failed fetch never opened its connection, so the router cannot have seen it. */
function neverConnected(cause: unknown): boolean {
  for (let at: unknown = cause; at instanceof Object; at = (at as { cause?: unknown }).cause) {
    const code = (at as { code?: unknown }).code;
    if (typeof code === "string" && (NEVER_CONNECTED.has(code) || HANDSHAKE_FAILED.some((prefix) => code.startsWith(prefix)))) {
      return true;
    }
    if (at === (at as { cause?: unknown }).cause) {
      break;
    }
  }
  return false;
}

/** The answers that say the router could not take the request just now, rather than that it was wrong. */
const TRANSIENT = new Set([429, 502, 503, 504]);

/** The first wait before a retry; each one after doubles it, up to `MAX_BACKOFF_MS`. */
const BASE_BACKOFF_MS = 250;
const MAX_BACKOFF_MS = 4_000;

/** The longest `Retry-After` waited out; a router asking for longer is reported instead. */
const MAX_RETRY_AFTER_MS = 30_000;

/**
 * How long to wait before retry `retries` (from 0): doubling, with half of it random so a
 * burst of clients refused together does not come back together.
 */
function backoff(retries: number): number {
  const ceiling = Math.min(MAX_BACKOFF_MS, BASE_BACKOFF_MS * 2 ** retries);
  return ceiling / 2 + Math.random() * (ceiling / 2);
}

/** Waits, or rejects with the signal's reason as soon as it aborts. */
function pause(ms: number, signal: AbortSignal | undefined): Promise<void> {
  return new Promise((resolve, reject) => {
    if (signal?.aborted) {
      reject(signal.reason);
      return;
    }
    const aborted = () => {
      clearTimeout(timer);
      reject(signal?.reason);
    };
    const timer = setTimeout(() => {
      signal?.removeEventListener("abort", aborted);
      resolve();
    }, ms);
    signal?.addEventListener("abort", aborted, { once: true });
  });
}

/** Puts the path parameters into the template, so `{id}` is never sent literally. */
function fill(template: string, path: Record<string, string | number> | undefined): string {
  return template.replace(/\{(\w+)\}/g, (_, name: string) => {
    const value = path?.[name];
    if (value === undefined) {
      // Nothing was sent: this is a mistake in the call, which no retry would fix.
      throw new ConfigurationError(`${template} needs a ${name}`);
    }
    const segment = String(value);
    // Encoding leaves these alone, and the URL would then lose or climb a segment: a tool named
    // ".." taken off a session would delete the session itself.
    if (segment === "" || segment === "." || segment === "..") {
      throw new ConfigurationError(`${template} cannot take ${JSON.stringify(segment)} as its ${name}`);
    }
    return encodeURIComponent(segment);
  });
}

/** @internal What a client tells whose client it is now: `followUser` with their id, or the empty string. */
export interface UserFollower {
  followUser(userId: string): void;
}

/**
 * Who `backend` acts for: the person `setUser` named, only an id when that is all it was given,
 * or undefined for nobody. `before` itself when it still says the same.
 */
function userOf(backend: Backend, before: ClientState["user"]): ClientState["user"] {
  const named = backend.identity;
  if (named) {
    return named;
  }
  if (!backend.userId) {
    return undefined;
  }
  return before?.id === backend.userId ? before : Object.freeze({ id: backend.userId });
}

/** Whether `setUser` was handed a guest, which carries the token it was minted with. */
function isGuest(user: StreamUser | string | Guest): user is Guest {
  return typeof user === "object" && typeof user["token"] === "string";
}
