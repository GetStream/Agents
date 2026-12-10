import { VERSION } from "./backend.js";
import { millisecondsOf } from "./branches.js";
import { agentsLoggerSystem, described } from "./logger.js";
import type { ChatClient } from "./stream.js";

const DEFAULT_CHAT_BASE_URL = "https://chat.stream-io-api.com";
const TOKEN_EXPIRED_CODE = 40;
const WS_CLOSED_SUCCESS = 1000;
const PING_INTERVAL_MS = 25_000;
const CONNECTION_CHECK_TIMEOUT_MS = 35_000;
const CONNECT_TIMEOUT_MS = 15_000;
const CONNECTION_ID_WAIT_MS = 15_000;
const RECONNECT_BASE_MS = 500;
const RECONNECT_MAX_MS = 15_000;

const logger = agentsLoggerSystem.getLogger("agents:stream");

/** Minimal Stream Chat message held by `LiteChatChannel`. */
export interface LiteChatMessage {
  readonly id: string;
  readonly cid?: string | undefined;
  readonly created_at?: unknown;
  readonly parent_id?: string | undefined;
  readonly show_in_channel?: boolean | undefined;
  readonly [field: string]: unknown;
}

/** An event arriving over the Stream Chat v2 WebSocket. */
export interface LiteChatEvent {
  readonly type: string;
  readonly cid?: string | undefined;
  readonly channel?: { readonly cid?: string | undefined } | undefined;
  readonly message?: LiteChatMessage | undefined;
  readonly hard_delete?: boolean | undefined;
  readonly online?: boolean | undefined;
  readonly connection_id?: string | undefined;
  readonly error?: { readonly code?: number; readonly StatusCode?: number; readonly message?: string } | undefined;
  readonly [field: string]: unknown;
}

export interface LiteChatSubscription {
  unsubscribe(): void;
}

type EventHandler = (event: LiteChatEvent) => void;

type TokenSource = string | (() => Promise<string>);

export interface LiteChatClientOptions {
  /** Base HTTP URL of the Stream Chat API. Defaults to `https://chat.stream-io-api.com`. */
  readonly baseURL?: string | undefined;
  /** Custom `fetch` implementation, for tests. Defaults to `globalThis.fetch`. */
  readonly fetch?: typeof fetch | undefined;
  /** Custom `WebSocket` constructor, for tests. Defaults to `globalThis.WebSocket`. */
  readonly webSocket?: (new (url: string) => WebSocket) | undefined;
  /** Ping interval in ms. Defaults to 25 000. */
  readonly pingIntervalMs?: number | undefined;
  /** Silence watchdog timeout in ms. Defaults to 35 000. */
  readonly connectionCheckTimeoutMs?: number | undefined;
}

interface QueryOptions {
  readonly watch?: boolean | undefined;
  readonly state?: boolean | undefined;
  readonly presence?: boolean | undefined;
  readonly messages?: { readonly limit?: number | undefined; readonly id_lt?: string | undefined } | undefined;
}

interface QueryResponse {
  readonly channel?: Record<string, unknown> | undefined;
  readonly messages?: readonly LiteChatMessage[] | undefined;
  readonly [field: string]: unknown;
}

interface ConnectionIdWaiter {
  resolve(id: string): void;
  reject(error: Error): void;
  timer: ReturnType<typeof setTimeout>;
}

interface ChatError extends Error {
  code?: number | undefined;
  status?: number | undefined;
}

function randomId(): string {
  if (typeof globalThis.crypto?.randomUUID === "function") {
    return globalThis.crypto.randomUUID();
  }
  return `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 12)}`;
}

function userAgent(): string {
  const runtime = typeof process !== "undefined" && Boolean(process.versions?.node) ? "node" : "browser";
  return `stream-agents-js-v${VERSION}-${runtime}`;
}

function cidOf(event: LiteChatEvent): string | undefined {
  if (typeof event.cid === "string") {
    return event.cid;
  }
  return typeof event.channel?.cid === "string" ? event.channel.cid : undefined;
}

function unrefTimer(timer: ReturnType<typeof setTimeout>): void {
  if (typeof timer === "object" && timer !== null && "unref" in timer && typeof timer.unref === "function") {
    timer.unref();
  }
}

function chatError(message: string, code?: number, status?: number): ChatError {
  const error: ChatError = new Error(message);
  if (code !== undefined) error.code = code;
  if (status !== undefined) error.status = status;
  return error;
}

function isTopLevel(message: LiteChatMessage): boolean {
  return !message.parent_id || message.show_in_channel === true;
}

function compareMessages(a: LiteChatMessage, b: LiteChatMessage): number {
  const atA = millisecondsOf(a.created_at);
  const atB = millisecondsOf(b.created_at);
  if (Number.isFinite(atA) && Number.isFinite(atB) && atA !== atB) {
    return atA - atB;
  }
  return 0;
}

/**
 * Lightweight, zero-dependency Stream Chat v2 client implementing the exact subset of the Stream
 * Chat protocol used by `@stream-io/stream-agents` (`AgentChat` / `AgentSessionState`):
 *
 * - WebSocket `/api/v2/connect` with auth handshake, health-check pings, silence watchdog,
 *   token refresh on expiry (code 40), and reconnect backoff.
 * - Channel HTTP queries `POST /api/v2/chat/channels/{type}/{id}/query` for `watch` and older-page
 *   pagination (`id_lt`).
 * - Real-time `message.new`, `message.updated`, `message.deleted`, `channel.rewound`, and
 *   `notification.channel_rewound` event delivery into channel state.
 */
export class LiteChatClient implements ChatClient {
  private readonly apiKey: string;
  private readonly baseURL: string;
  private readonly wsBaseURL: string;
  private readonly fetchImpl: typeof fetch;
  private readonly wsImpl: new (url: string) => WebSocket;
  private readonly pingIntervalMs: number;
  private readonly connectionCheckTimeoutMs: number;

  private user: { id: string; [field: string]: unknown } | undefined;
  private clientId = "";
  private tokenSource: TokenSource | undefined;
  private currentToken: string | undefined;
  private tokenRefreshInFlight: Promise<string> | undefined;

  private ws: WebSocket | undefined;
  private wsId = 0;
  private connectionId: string | undefined;
  private connectionIdWaiters: ConnectionIdWaiter[] = [];
  private disconnected = false;
  private connectedOnce = false;
  private healthy = false;
  private tokenExpiredByServer = false;
  private consecutiveFailures = 0;
  private lastEventAt = 0;

  private pingTimer: ReturnType<typeof setTimeout> | undefined;
  private checkTimer: ReturnType<typeof setTimeout> | undefined;
  private reconnectTimer: ReturnType<typeof setTimeout> | undefined;

  private readonly channels = new Map<string, LiteChatChannel>();
  private readonly listeners = new Map<string, Set<EventHandler>>();
  private readonly wildcardListeners = new Set<EventHandler>();

  constructor(apiKey: string, options: LiteChatClientOptions = {}) {
    this.apiKey = apiKey;
    this.baseURL = (options.baseURL ?? DEFAULT_CHAT_BASE_URL).replace(/\/+$/, "");
    this.wsBaseURL = this.baseURL.replace(/^http/, "ws");
    this.fetchImpl = options.fetch ?? globalThis.fetch.bind(globalThis);
    this.wsImpl = (options.webSocket ?? globalThis.WebSocket) as new (url: string) => WebSocket;
    this.pingIntervalMs = options.pingIntervalMs ?? PING_INTERVAL_MS;
    this.connectionCheckTimeoutMs = options.connectionCheckTimeoutMs ?? CONNECTION_CHECK_TIMEOUT_MS;
  }

  get userId(): string | undefined {
    return this.user?.id;
  }

  get userID(): string | undefined {
    return this.user?.id;
  }

  channel(type: string, id: string): LiteChatChannel {
    const cid = `${type}:${id}`;
    let channel = this.channels.get(cid);
    if (!channel) {
      channel = new LiteChatChannel(this, type, id);
      this.channels.set(cid, channel);
    }
    return channel;
  }

  on(typeOrHandler: string | EventHandler, maybeHandler?: EventHandler): LiteChatSubscription {
    if (typeof typeOrHandler === "function") {
      this.wildcardListeners.add(typeOrHandler);
      return { unsubscribe: () => void this.wildcardListeners.delete(typeOrHandler) };
    }
    if (!maybeHandler) {
      return { unsubscribe: () => undefined };
    }
    let set = this.listeners.get(typeOrHandler);
    if (!set) {
      set = new Set();
      this.listeners.set(typeOrHandler, set);
    }
    set.add(maybeHandler);
    return { unsubscribe: () => void set.delete(maybeHandler) };
  }

  /** Dispatches an event to client-level listeners first, then to the matching channel. */
  dispatchEvent(event: LiteChatEvent): void {
    const typed = this.listeners.get(event.type);
    if (typed) {
      for (const handler of [...typed]) {
        handler(event);
      }
    }
    for (const handler of [...this.wildcardListeners]) {
      handler(event);
    }
    const cid = cidOf(event);
    if (cid) {
      this.channels.get(cid)?._handleEvent(event);
    }
  }

  async connectUser(user: { id: string; [field: string]: unknown }, token: TokenSource): Promise<void> {
    this.disconnected = false;
    this.connectedOnce = false;
    this.consecutiveFailures = 0;
    this.user = user;
    this.clientId = `${user.id}--${randomId()}`;
    this.tokenSource = token;
    this.currentToken = undefined;
    await this.loadToken();
    try {
      await this.openSocket();
    } catch (error) {
      if (this.canRefresh(error)) {
        await this.loadToken();
        await this.openSocket();
        return;
      }
      throw error;
    }
  }

  async disconnectUser(): Promise<void> {
    this.disconnected = true;
    this.wsId += 1;
    this.clearTimers();
    this.setHealth(false);
    this.invalidateConnectionId(new Error("chat client disconnected"));
    const socket = this.ws;
    this.ws = undefined;
    if (socket && (socket.readyState === socket.OPEN || socket.readyState === socket.CONNECTING)) {
      await new Promise<void>((resolve) => {
        const done = () => {
          clearTimeout(fallback);
          resolve();
        };
        const fallback = setTimeout(done, 1_000);
        unrefTimer(fallback);
        socket.onopen = null;
        socket.onmessage = null;
        socket.onerror = null;
        socket.onclose = done;
        try {
          socket.close(WS_CLOSED_SUCCESS, "disconnect");
        } catch {
          done();
        }
      });
    }
    this.user = undefined;
    this.currentToken = undefined;
    this.tokenSource = undefined;
    this.channels.clear();
  }

  /** @internal Executes a Stream Chat v2 channel query (`watch` or `query`). */
  async _queryChannel(type: string, id: string, body: QueryOptions): Promise<QueryResponse> {
    const needsConnectionId = body.watch === true;
    const send = async (): Promise<Response> => {
      const connectionId = needsConnectionId ? await this.waitForConnectionId() : this.connectionId;
      const token = this.currentToken ?? (await this.loadToken());
      const params = new URLSearchParams({
        api_key: this.apiKey,
        ...(this.userId ? { user_id: this.userId } : {}),
        ...(connectionId ? { connection_id: connectionId } : {}),
      });
      const url = `${this.baseURL}/api/v2/chat/channels/${encodeURIComponent(type)}/${encodeURIComponent(id)}/query?${params.toString()}`;
      return this.fetchImpl(url, {
        method: "POST",
        headers: {
          Authorization: token,
          "stream-auth-type": "jwt",
          "x-stream-client": userAgent(),
          "x-client-request-id": randomId(),
          "content-type": "application/json",
        },
        body: JSON.stringify(body),
      });
    };

    const attempt = async (retryOnExpiry: boolean): Promise<QueryResponse> => {
      const response = await send();
      const text = await response.text();
      let parsed: Record<string, unknown> = {};
      if (text) {
        try {
          parsed = JSON.parse(text) as Record<string, unknown>;
        } catch {
          if (!response.ok) {
            throw chatError(`Stream Chat request failed (${response.status}): ${text}`, undefined, response.status);
          }
          throw chatError(`Stream Chat returned invalid JSON (${response.status})`, undefined, response.status);
        }
      }
      if (!response.ok) {
        const code = typeof parsed["code"] === "number" ? parsed["code"] : undefined;
        const message = typeof parsed["message"] === "string" ? parsed["message"] : `HTTP ${response.status}`;
        const error = chatError(message, code, response.status);
        if (retryOnExpiry && (response.status === 401 || code === TOKEN_EXPIRED_CODE) && typeof this.tokenSource === "function") {
          await this.loadToken();
          return attempt(false);
        }
        throw error;
      }
      return parsed as QueryResponse;
    };

    return attempt(true);
  }

  private async loadToken(): Promise<string> {
    if (typeof this.tokenSource === "string") {
      this.currentToken = this.tokenSource;
      return this.tokenSource;
    }
    if (!this.tokenSource) {
      throw new Error("no token provided for Stream Chat connection");
    }
    if (!this.tokenRefreshInFlight) {
      const provider = this.tokenSource;
      this.tokenRefreshInFlight = provider()
        .then((token) => {
          this.currentToken = token;
          return token;
        })
        .finally(() => {
          this.tokenRefreshInFlight = undefined;
        });
    }
    return this.tokenRefreshInFlight;
  }

  private canRefresh(error: unknown): boolean {
    return (
      typeof this.tokenSource === "function" &&
      typeof error === "object" &&
      error !== null &&
      (error as ChatError).code === TOKEN_EXPIRED_CODE
    );
  }

  private waitForConnectionId(): Promise<string> {
    if (this.connectionId) {
      return Promise.resolve(this.connectionId);
    }
    if (this.disconnected) {
      return Promise.reject(new Error("chat client disconnected"));
    }
    return new Promise<string>((resolve, reject) => {
      const waiter: ConnectionIdWaiter = {
        resolve: (id) => {
          clearTimeout(waiter.timer);
          resolve(id);
        },
        reject: (error) => {
          clearTimeout(waiter.timer);
          reject(error);
        },
        timer: setTimeout(() => {
          this.connectionIdWaiters = this.connectionIdWaiters.filter((entry) => entry !== waiter);
          reject(new Error("timed out waiting for Stream Chat connection_id"));
        }, CONNECTION_ID_WAIT_MS),
      };
      unrefTimer(waiter.timer);
      this.connectionIdWaiters.push(waiter);
    });
  }

  private resolveConnectionId(id: string): void {
    this.connectionId = id;
    for (const waiter of this.connectionIdWaiters.splice(0)) {
      waiter.resolve(id);
    }
  }

  private invalidateConnectionId(reason?: Error): void {
    this.connectionId = undefined;
    if (reason) {
      for (const waiter of this.connectionIdWaiters.splice(0)) {
        waiter.reject(reason);
      }
    }
  }

  private openSocket(): Promise<void> {
    if (this.disconnected) {
      return Promise.reject(new Error("chat client disconnected"));
    }
    const id = ++this.wsId;
    this.clearTimers();
    this.tokenExpiredByServer = false;

    const params = new URLSearchParams({
      api_key: this.apiKey,
      "stream-auth-type": "jwt",
      "X-Stream-Client": userAgent(),
    });
    const url = `${this.wsBaseURL}/api/v2/connect?${params.toString()}`;
    const authPayload = JSON.stringify({
      token: this.currentToken || "anonymous",
      user_details: this.user,
      products: ["chat"],
    });

    return new Promise<void>((resolve, reject) => {
      let settled = false;
      const settle = (fn: () => void) => {
        if (!settled) {
          settled = true;
          clearTimeout(connectTimer);
          fn();
        }
      };

      const connectTimer = setTimeout(() => {
        if (this.wsId !== id) return;
        this.destroySocket();
        settle(() => reject(chatError("Stream Chat WebSocket connection timed out")));
      }, CONNECT_TIMEOUT_MS);
      unrefTimer(connectTimer);

      const socket = new this.wsImpl(url);
      this.ws = socket;

      socket.onopen = () => {
        if (this.wsId !== id) return;
        try {
          socket.send(authPayload);
        } catch (error) {
          this.destroySocket();
          settle(() => reject(error instanceof Error ? error : new Error(String(error))));
        }
      };

      socket.onmessage = (event) => {
        if (this.wsId !== id || typeof event.data !== "string") return;
        let data: LiteChatEvent;
        try {
          data = JSON.parse(event.data) as LiteChatEvent;
        } catch {
          return;
        }
        this.lastEventAt = Date.now();
        if (!settled) {
          if (data.error) {
            const err = chatError(
              data.error.message ?? "Stream Chat WebSocket auth failed",
              data.error.code,
              data.error.StatusCode,
            );
            this.destroySocket();
            settle(() => reject(err));
            return;
          }
          if (typeof data.connection_id === "string" && data.connection_id) {
            this.consecutiveFailures = 0;
            this.resolveConnectionId(data.connection_id);
            const wasConnected = this.connectedOnce;
            this.connectedOnce = true;
            this.setHealth(true, wasConnected);
            settle(() => resolve());
          }
        }
        if (data.type === "health.check" || data.type === "connection.ok") {
          this.schedulePing(id);
        }
        if (data.type === "connection.error" && data.error?.code === TOKEN_EXPIRED_CODE) {
          this.tokenExpiredByServer = true;
        }
        this.dispatchEvent(data);
        this.scheduleConnectionCheck(id);
      };

      socket.onerror = () => {
        if (this.wsId !== id) return;
        if (!settled) {
          this.destroySocket();
          settle(() => reject(chatError("Stream Chat WebSocket error")));
          return;
        }
        this.handleDrop(id);
      };

      socket.onclose = (event) => {
        if (this.wsId !== id) return;
        if (!settled) {
          const err = chatError(
            event.reason || `Stream Chat WebSocket closed (${event.code})`,
            event.code,
          );
          settle(() => reject(err));
          return;
        }
        if (event.code === WS_CLOSED_SUCCESS || this.disconnected) {
          this.setHealth(false);
          return;
        }
        this.handleDrop(id);
      };
    });
  }

  private handleDrop(id: number): void {
    if (this.wsId !== id || this.disconnected) return;
    this.wsId += 1;
    this.destroySocket();
    this.clearTimers();
    this.invalidateConnectionId();
    this.setHealth(false, true);
    this.scheduleReconnect(this.tokenExpiredByServer);
  }

  private scheduleReconnect(refreshToken: boolean): void {
    if (this.disconnected || this.reconnectTimer) return;
    const attempt = this.consecutiveFailures++;
    const base = Math.min(RECONNECT_BASE_MS * 2 ** Math.min(attempt, 6), RECONNECT_MAX_MS);
    const delay = Math.round(base * (0.75 + Math.random() * 0.5));
    this.reconnectTimer = setTimeout(() => {
      this.reconnectTimer = undefined;
      if (this.disconnected) return;
      void (async () => {
        try {
          if (refreshToken && typeof this.tokenSource === "function") {
            await this.loadToken();
          }
          await this.openSocket();
        } catch (error) {
          if (this.disconnected) return;
          logger.warn(`Stream Chat reconnect failed (${described(error)}); retrying`);
          this.scheduleReconnect(this.canRefresh(error));
        }
      })();
    }, delay);
    unrefTimer(this.reconnectTimer);
  }

  private schedulePing(id: number): void {
    if (this.pingTimer) clearTimeout(this.pingTimer);
    this.pingTimer = setTimeout(() => {
      if (this.wsId !== id || this.disconnected) return;
      try {
        this.ws?.send(JSON.stringify([{ type: "health.check", client_id: this.clientId }]));
      } catch {
        // Silence watchdog or close event handles dead sockets.
      }
    }, this.pingIntervalMs);
    unrefTimer(this.pingTimer);
  }

  private scheduleConnectionCheck(id: number): void {
    if (this.checkTimer) clearTimeout(this.checkTimer);
    this.checkTimer = setTimeout(() => {
      if (this.wsId !== id || this.disconnected) return;
      if (Date.now() - this.lastEventAt >= this.connectionCheckTimeoutMs) {
        this.handleDrop(id);
      }
    }, this.connectionCheckTimeoutMs);
    unrefTimer(this.checkTimer);
  }

  private setHealth(online: boolean, notify = false): void {
    if (this.healthy === online) return;
    this.healthy = online;
    if (notify) {
      this.dispatchEvent({ type: "connection.changed", online });
    }
  }

  private destroySocket(): void {
    const socket = this.ws;
    this.ws = undefined;
    if (!socket) return;
    socket.onopen = null;
    socket.onmessage = null;
    socket.onerror = null;
    socket.onclose = null;
    try {
      socket.close();
    } catch {
      // Already closed.
    }
  }

  private clearTimers(): void {
    if (this.pingTimer) {
      clearTimeout(this.pingTimer);
      this.pingTimer = undefined;
    }
    if (this.checkTimer) {
      clearTimeout(this.checkTimer);
      this.checkTimer = undefined;
    }
    if (this.reconnectTimer) {
      clearTimeout(this.reconnectTimer);
      this.reconnectTimer = undefined;
    }
  }
}

/**
 * Lightweight channel backed by `LiteChatClient`, matching the `ChannelV9` and `SetChannel`
 * interfaces read by `AgentChat` and `branches.ts`.
 */
export class LiteChatChannel {
  readonly type: string;
  readonly id: string;
  readonly cid: string;
  initialized = false;

  readonly state: {
    messages: LiteChatMessage[];
    messageSets: [{ messages: LiteChatMessage[] }];
    removeMessage: (message: { id: string; messageSetIndex?: number }) => void;
    initMessages: () => void;
  };

  private readonly client: LiteChatClient;
  private readonly listeners = new Map<string, Set<EventHandler>>();
  private readonly wildcardListeners = new Set<EventHandler>();
  private lastLimit = 30;

  constructor(client: LiteChatClient, type: string, id: string) {
    this.client = client;
    this.type = type;
    this.id = id;
    this.cid = `${type}:${id}`;
    const initial: LiteChatMessage[] = [];
    this.state = {
      messages: initial,
      messageSets: [{ messages: initial }],
      removeMessage: ({ id: messageId }) => {
        const next = this.state.messages.filter((message) => message.id !== messageId);
        this.setMessages(next);
      },
      initMessages: () => {
        this.setMessages([]);
      },
    };
  }

  getClient(): LiteChatClient {
    return this.client;
  }

  on(typeOrHandler: string | EventHandler, maybeHandler?: EventHandler): LiteChatSubscription {
    if (typeof typeOrHandler === "function") {
      this.wildcardListeners.add(typeOrHandler);
      return { unsubscribe: () => void this.wildcardListeners.delete(typeOrHandler) };
    }
    if (!maybeHandler) {
      return { unsubscribe: () => undefined };
    }
    let set = this.listeners.get(typeOrHandler);
    if (!set) {
      set = new Set();
      this.listeners.set(typeOrHandler, set);
    }
    set.add(maybeHandler);
    return { unsubscribe: () => void set.delete(maybeHandler) };
  }

  async watch(options: QueryOptions = {}): Promise<{ readonly messages: readonly LiteChatMessage[] }> {
    const limit = options.messages?.limit ?? this.lastLimit;
    this.lastLimit = limit;
    const response = await this.client._queryChannel(this.type, this.id, {
      state: true,
      watch: true,
      presence: false,
      ...options,
      messages: { ...options.messages, limit },
    });
    const page = (response.messages ?? []).filter(isTopLevel);
    this.reconcileLatest(page);
    this.initialized = true;
    return { messages: page };
  }

  async query(options: QueryOptions = {}): Promise<{ readonly messages: readonly LiteChatMessage[] }> {
    const hasCursor = Boolean(options.messages?.id_lt);
    const limit = options.messages?.limit ?? this.lastLimit;
    const response = await this.client._queryChannel(this.type, this.id, {
      state: true,
      ...options,
      messages: options.messages ? { ...options.messages, limit } : { limit },
    });
    const page = (response.messages ?? []).filter(isTopLevel);
    if (hasCursor) {
      this.mergeMessages(page);
    } else {
      this.reconcileLatest(page);
    }
    this.initialized = true;
    return { messages: page };
  }

  /** @internal Applies an incoming channel event to local message state and notifies listeners. */
  _handleEvent(event: LiteChatEvent): void {
    if (event.type === "message.new" || event.type === "message.updated") {
      if (event.message && isTopLevel(event.message)) {
        this.upsertMessage(event.message);
      }
    } else if (event.type === "message.deleted") {
      const id = event.message?.id;
      if (id) {
        if (event.hard_delete) {
          this.state.removeMessage({ id });
        } else if (event.message && isTopLevel(event.message)) {
          this.upsertMessage(event.message);
        }
      }
    }
    const typed = this.listeners.get(event.type);
    if (typed) {
      for (const handler of [...typed]) {
        handler(event);
      }
    }
    for (const handler of [...this.wildcardListeners]) {
      handler(event);
    }
  }

  private setMessages(next: LiteChatMessage[]): void {
    this.state.messages = next;
    this.state.messageSets[0].messages = next;
  }

  private upsertMessage(message: LiteChatMessage): void {
    const index = this.state.messages.findIndex((existing) => existing.id === message.id);
    if (index >= 0) {
      const next = [...this.state.messages];
      next[index] = message;
      this.setMessages(next);
      return;
    }
    const next = [...this.state.messages, message];
    next.sort(compareMessages);
    this.setMessages(next);
  }

  private mergeMessages(incoming: readonly LiteChatMessage[]): void {
    if (incoming.length === 0) return;
    const byId = new Map<string, LiteChatMessage>();
    for (const message of this.state.messages) {
      byId.set(message.id, message);
    }
    for (const message of incoming) {
      byId.set(message.id, message);
    }
    const next = [...byId.values()].sort(compareMessages);
    this.setMessages(next);
  }

  /** Replaces the newest window with `page` while keeping any strictly older paginated messages. */
  private reconcileLatest(page: readonly LiteChatMessage[]): void {
    if (page.length === 0) {
      this.setMessages([]);
      return;
    }
    const sortedPage = [...page].sort(compareMessages);
    const oldestInPageAt = millisecondsOf(sortedPage[0]?.created_at);
    const pageIds = new Set(sortedPage.map((message) => message.id));
    const keptOlder = Number.isFinite(oldestInPageAt)
      ? this.state.messages.filter((message) => {
          if (pageIds.has(message.id)) return false;
          const at = millisecondsOf(message.created_at);
          return Number.isFinite(at) && at < oldestInPageAt;
        })
      : [];
    this.setMessages([...keptOlder, ...sortedPage]);
  }
}
