import type { Backend, StreamCredentials, StreamUser } from "./backend.js";
import { ConfigurationError } from "./errors/index.js";
import { agentsLoggerSystem, described } from "./logger.js";

const logger = agentsLoggerSystem.getLogger("agents:stream");

/** The parts of a `StreamChat` this package touches. */
export interface ChatClient {
  /** Who it is connected as, in stream-chat 10. */
  readonly userId?: string | undefined;
  /** Who it is connected as, in stream-chat 9 (a deprecated alias of `userId` in 10). */
  readonly userID?: string | undefined;
  channel(type: string, id: string): unknown;
  connectUser(user: { id: string }, token: string | (() => Promise<string>)): Promise<unknown>;
  disconnectUser(): Promise<unknown>;
}

/** The parts of a `StreamVideoClient` this package touches. */
export interface VideoClient {
  readonly streamClient: { readonly userID?: string };
  call(type: string, id: string): unknown;
  disconnectUser(): Promise<unknown>;
}

/** Stream clients the app already holds, handed over with `client.use`. */
export interface StreamClients {
  chat?: ChatClient;
  video?: VideoClient;
}

/** `StreamChat`, typed as far as this package uses it. */
export type ChatConstructor = new (apiKey: string) => ChatClient;

/** The `version` stream-chat exports from 10.0.2 on, as far as this package reads it. */
export interface ChatVersion {
  readonly major: number;
}

/** `StreamVideoClient`, typed as far as this package uses it. */
export type VideoConstructor = new (options: {
  apiKey: string;
  user: { id: string };
  tokenProvider: () => Promise<string>;
}) => VideoClient;

/**
 * The Stream classes `@stream-io/stream-agents/chat` and `/video` registered on import.
 *
 * Those entry points are what import the optional peers, statically, so a bundler resolves
 * them for an app that asked and never sees them in one that did not. This package imports
 * neither: it has no dependencies, and two large ones would be paid for by everybody.
 */
const registered: { chat?: ChatConstructor; chatVersion?: ChatVersion | undefined; video?: VideoConstructor } = {};

/**
 * Called by `@stream-io/stream-agents/chat`, with the `version` the installed stream-chat
 * exports, which 9 does not.
 */
export function registerChat(StreamChat: ChatConstructor, version?: ChatVersion): void {
  registered.chat = StreamChat;
  registered.chatVersion = version;
}

/**
 * Whether the stream-chat `@stream-io/stream-agents/chat` registered keeps a message's own
 * fields under `custom`, as 10 does, rather than top level, as 9 does.
 */
export function chatKeepsCustom(): boolean {
  return takesCustom(registered.chatVersion);
}

/** Called by `@stream-io/stream-agents/video`. */
export function registerVideo(StreamVideoClient: VideoConstructor): void {
  registered.video = StreamVideoClient;
}

/**
 * Stream's own chat and video clients: the app's, or else built from the identity `setUser`
 * gave.
 *
 * One of each per key and user, however many sessions ask: a second connection as the same
 * person is a second socket for nothing, and on a phone the SDKs refuse one outright. Each
 * built one is handed a token function rather than a token, so it outlives the token it
 * started with.
 *
 * Only the signed-in user's are kept. Signing out, or in as somebody else, disconnects the ones
 * built for whoever was there before, since they would go on receiving that person's messages
 * and calls, and one built next waits for that, so two of a kind are never connected at once.
 */
export class StreamPeers {
  private readonly backend: Backend;
  private readonly given: StreamClients = {};
  private readonly chats = new Map<string, Built<ChatClient>>();
  private readonly videos = new Map<string, Built<VideoClient>>();
  /** Disconnecting the clients of whoever signed out or was replaced, which one built next waits for. */
  private leaving: Promise<void> = Promise.resolve();
  /** Somebody was signed in and nobody is now: an app's own client still connected is theirs. */
  private signedOut = false;
  /** Who `followUser` last saw signed in, so a `clearUser` with nobody signed in is no sign-out. */
  private followed = "";
  /** Bumped each time clients built here are let go, so whatever holds one knows to ask again. */
  private generationValue = 0;

  constructor(backend: Backend) {
    this.backend = backend;
  }

  /** Uses the app's own clients from now on, whoever signs in, rather than building others. */
  use(clients: StreamClients): void {
    if (clients.chat) {
      this.given.chat = clients.chat;
    }
    if (clients.video) {
      this.given.video = clients.video;
    }
  }

  /** The connected `StreamChat` for the current user. */
  async chat(): Promise<ChatClient> {
    if (this.given.chat) {
      return this.sameUser("chat", this.given.chat, this.given.chat.userId ?? this.given.chat.userID);
    }
    return this.shared("chat", this.chats, async () => {
      const credentials = await this.credentials("chat");
      const StreamChat = installed(registered.chat, "chat");
      const client = new StreamChat(credentials.apiKey);
      await client.connectUser(
        chatUser(registered.chatVersion, credentials.user),
        streamTokens(this.backend, credentials, "chat"),
      );
      return client;
    });
  }

  /** The `StreamVideoClient` for the current user. */
  async video(): Promise<VideoClient> {
    if (this.given.video) {
      return this.sameUser("video", this.given.video, this.given.video.streamClient.userID);
    }
    return this.shared("video", this.videos, async () => {
      const credentials = await this.credentials("video");
      const StreamVideoClient = installed(registered.video, "video", "@stream-io/video-client");
      return new StreamVideoClient({
        apiKey: credentials.apiKey,
        user: credentials.user,
        tokenProvider: streamTokens(this.backend, credentials, "video"),
      });
    });
  }

  /**
   * Disconnects every client built here, once those of a user who signed out are. The app's own
   * are left connected.
   */
  async disconnect(): Promise<void> {
    const opened = [...this.chats.values(), ...this.videos.values()];
    this.chats.clear();
    this.videos.clear();
    this.generationValue += 1;
    const before = this.leaving;
    const gone = (async () => {
      await before;
      await Promise.all(opened.map(async ({ opening }) => (await opening).disconnectUser()));
    })();
    // A client built next waits for this as for a sign-out, so two of a kind never overlap.
    // Its failure is the caller's to see, not the next client's.
    const { timeoutMs } = this.backend;
    this.leaving = atMost(
      gone.catch(() => undefined),
      timeoutMs,
    );
    await gone;
  }

  /**
   * @internal How many times clients built here were let go. A session holding a channel or a
   * call opened on one asks again once this has moved: the client under it was disconnected.
   */
  get generation(): number {
    return this.generationValue;
  }

  /**
   * Lets go of the clients built for anybody but the user signed in now, all of them when nobody
   * is: they are taken out at once and disconnected in the background. A client built next waits
   * for that, after any let go before, but no longer than the backend's `timeoutMs`: one still
   * opening may never finish, and is disconnected whenever it does.
   */
  followUser(): void {
    const user = this.backend.userId;
    // Nobody now after somebody, or still nobody after a sign-out.
    this.signedOut = !user && (this.followed !== "" || this.signedOut);
    this.followed = user;
    const left = [
      ...leave(this.chats, user).map((built) => ({ what: "chat", built })),
      ...leave(this.videos, user).map((built) => ({ what: "video", built })),
    ];
    if (left.length === 0) {
      return;
    }
    this.generationValue += 1;
    const gone = Promise.all(
      left.map(async ({ what, built: { opening } }) => {
        // One that never opened has nothing to disconnect, and its opener was told why. A
        // goodbye that fails leaves nothing to retry, and must not keep the next user waiting:
        // nobody waits to hear of it, so it is said in the log.
        const client = await opening.catch(() => undefined);
        await client?.disconnectUser().catch((cause: unknown) => {
          logger.warn(`the Stream ${what} client could not be disconnected (${described(cause)})`);
        });
      }),
    ).then(() => undefined);
    const { timeoutMs } = this.backend;
    this.leaving = this.leaving.then(() => atMost(gone, timeoutMs));
  }

  /**
   * The app's client, unless it is connected as somebody other than the user `setUser` named.
   * One still connected once the user signed out and nobody else signed in is the last user's:
   * used, it would open their conversation and join their call. An app that never calls
   * `setUser`, which only a local router allows, has nobody to compare it with and is let be.
   */
  private sameUser<T>(what: string, client: T, connected: string | undefined): T {
    const user = this.backend.userId;
    if (connected && !user && this.signedOut) {
      throw new ConfigurationError(
        `the ${what} client is connected as ${connected} but no user is set: call setUser ` +
          `before using the app's own client, or disconnect it when the user signs out`,
      );
    }
    if (connected && user && connected !== user) {
      throw new ConfigurationError(
        `the ${what} client is connected as ${connected} but setUser named ${user}: connect it ` +
          `as the same user, or the conversation is somebody else's`,
      );
    }
    return client;
  }

  private async credentials(what: string, refresh = false): Promise<StreamCredentials> {
    const credentials = await this.backend.streamCredentials(refresh);
    if (!credentials) {
      throw new ConfigurationError(
        `${what} connects to Stream rather than to this router, so it needs a Stream key and ` +
          `a user: pass apiKey and call setUser, or pass apiKey with apiSecret and userId`,
      );
    }
    return credentials;
  }

  /**
   * The client cached for the current key and user, or the one `open` builds once the clients
   * of whoever was signed in before are disconnected. Keyed before any token is asked for, so a
   * session reusing a connection mints nothing. A failed one is not kept.
   */
  private shared<T>(what: string, cache: Map<string, Built<T>>, open: () => Promise<T>): Promise<T> {
    // A user changed on the backend rather than through the client is caught up with here.
    this.followUser();
    const user = this.backend.userId;
    const key = `${this.backend.apiKey}:${user}`;
    const cached = cache.get(key);
    if (cached) {
      return cached.opening;
    }
    const built: Built<T> = {
      user,
      opening: this.leaving.then(() => {
        // Nobody is connected as a user who signed out while this waited.
        if (this.backend.userId !== user) {
          throw new ConfigurationError(`the ${what} client was asked for as ${user}, who has since signed out`);
        }
        return open();
      }),
    };
    cache.set(key, built);
    built.opening.catch(() => {
      if (cache.get(key) === built) {
        cache.delete(key);
      }
    });
    return built.opening;
  }
}

/** A client built here, and who it is connected as. */
interface Built<T> {
  user: string;
  opening: Promise<T>;
}

/** `work`, or nothing once `ms` have passed without it, while it goes on; 0 waits for it. */
function atMost(work: Promise<void>, ms: number): Promise<void> {
  if (ms === 0) {
    return work;
  }
  let timer: ReturnType<typeof setTimeout> | undefined;
  const waited = new Promise<void>((resolve) => {
    timer = setTimeout(resolve, ms);
  });
  return Promise.race([work, waited]).finally(() => clearTimeout(timer));
}

/** Takes the clients built for anybody but `user` out of `cache`, and hands them back. */
function leave<T>(cache: Map<string, Built<T>>, user: string): Built<T>[] {
  const left: Built<T>[] = [];
  for (const [key, built] of cache) {
    if (built.user !== user) {
      cache.delete(key);
      left.push(built);
    }
  }
  return left;
}

/** @internal Refreshes a connection's token only while its original user is still signed in. */
export function streamTokens(
  backend: Backend,
  credentials: StreamCredentials,
  what: string,
): () => Promise<string> {
  let unused: string | undefined = credentials.token;
  const provide = async () => {
    if (backend.userId !== credentials.user.id) {
      throw new ConfigurationError(
        `the ${what} connection belongs to ${credentials.user.id}; disconnect it after changing users`,
      );
    }
    const token = unused ?? (await backend.streamCredentials(true))?.token;
    if (!token) {
      throw new ConfigurationError(`there is no token for the ${what} connection`);
    }
    unused = undefined;
    return token;
  };
  return async () => {
    try {
      return await provide();
    } catch (cause) {
      // Thrown to Stream's own client, which may log nothing of it: said here too.
      logger.warn(`a token for the Stream ${what} connection could not be had (${described(cause)})`);
      throw cause;
    }
  };
}

/** The class an entry point registered, or the error saying which one to import. */
function installed<T>(registered: T | undefined, what: string, peer?: string): T {
  if (!registered) {
    throw new ConfigurationError(
      peer
        ? `${what} needs ${peer}: install it with npm install ${peer}, then import ` +
            `"@stream-io/stream-agents/${what}" once, beside the import of this package`
        : `${what} needs "@stream-io/stream-agents/${what}": import ` +
            `"@stream-io/stream-agents/${what}" once, beside the import of this package`,
    );
  }
  return registered;
}

/** What stream-chat 10 takes of a user top level when connecting; the rest goes under `custom`. */
const CONNECT_FIELDS = new Set(["id", "name", "image", "language", "invisible", "privacy_settings"]);

/**
 * The user `setUser` named, as the installed stream-chat takes it.
 *
 * `StreamUser` keeps the app's own fields top level, which is how stream-chat 9 takes them.
 * 10 takes them only under `custom`. What the app already put under `custom` is kept there.
 */
function chatUser(version: ChatVersion | undefined, user: StreamUser): StreamUser {
  if (!takesCustom(version)) {
    return user;
  }
  const top: StreamUser = { id: user.id };
  const custom: Record<string, unknown> = {};
  for (const [key, value] of Object.entries(user)) {
    if (CONNECT_FIELDS.has(key)) {
      top[key] = value;
    } else if (key !== "custom") {
      custom[key] = value;
    }
  }
  const given = user["custom"];
  if (typeof given === "object" && given !== null && !Array.isArray(given)) {
    Object.assign(custom, given);
  } else if (given !== undefined) {
    custom["custom"] = given;
  }
  return Object.keys(custom).length > 0 ? { ...top, custom } : top;
}

/**
 * Whether the installed stream-chat is 10 or later, which takes a user's own fields only under
 * `custom`. 9 exports no `version`. A `major` of 0 is a build with no version injected (a linked
 * checkout), which stream-chat says to take as the newest.
 */
function takesCustom(version: ChatVersion | undefined): boolean {
  return version !== undefined && (version.major === 0 || version.major >= 10);
}
