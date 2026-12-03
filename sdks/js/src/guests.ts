import type { StreamUser } from "./backend.js";
import type { Client, Schemas } from "./client.js";
import { ConfigurationError } from "./errors/index.js";

/**
 * Where a guest is remembered between page loads. A client's guest is kept under this, then
 * `.` and its app (`guestStorageKey`), so two apps served from one site are two guests.
 */
export const GUEST_STORAGE_KEY = "stream-vision-agents-guest";

/**
 * What a page asking for a guest with no token is told when the router, or Stream's proxy in
 * front of it, admits no anonymous callers.
 */
export const ANONYMOUS_GUEST_REFUSED =
  "this router admits no anonymous callers, so a page cannot mint its own guest: mint it on " +
  "your backend with guestUser and pass it to setUser";

/** How long the cookie a guest is remembered in lasts, in days. */
const COOKIE_DAYS = 30;

/** A guest being minted or renewed for a store, and whether a refused token's renewal asked for it. */
interface Minting {
  readonly minting: Promise<Guest>;
  readonly renewing: boolean;
}

const refreshing = new WeakMap<GuestStore, Map<string, Minting>>();
const browserStores = new WeakMap<object, Map<string, GuestStore>>();
/** The store each guest `guestUser` handed back came from, which `setUser` renews them through. */
const storesOf = new WeakMap<Guest, GuestStore>();

/** A guest being renewed: who they are, and the token the router refused them with. */
interface Renewing {
  readonly id: string;
  readonly refused: string;
}

export interface GuestUserOptions {
  /** What to call them. Shown in chat and video, so "Guest" is the honest default. */
  name?: string;
  /** Anything of the caller's own to keep against them. */
  custom?: Record<string, unknown>;
  /**
   * Mint a new guest even if one is remembered here.
   *
   * For a "not me" button: the person at the keyboard is a different person, and reusing
   * the remembered guest would hand them the previous one's conversations.
   */
  fresh?: boolean;
}

/**
 * Somewhere to keep a guest between page loads.
 *
 * Narrow on purpose, so a caller can pass their own: a React Native app has no cookies and
 * no localStorage, and a server has neither and wants neither.
 */
export interface GuestStore {
  read(): string | undefined;
  write(value: string): void;
  clear(): void;
}

/** A guest as it was minted, which is the id and the token that proves it. */
export type Guest = Schemas["GuestUser"];

/**
 * Gets or creates a guest so somebody can talk to an agent before they sign up.
 *
 * Remembered where there is somewhere to remember it — a cookie, then localStorage — so
 * reloading the page is the same guest and not a second one with an empty history. On a
 * server nothing is remembered, because there is no "this person" there to remember: a
 * process handling two visitors would hand them each other's conversations.
 *
 * A page with only the app's key asks anonymously, which the router must admit. Stream's hosted
 * router admits no anonymous callers, so there a page's call throws a `ConfigurationError`: the
 * app's backend calls this with its secret and hands the page the guest for `setUser`.
 *
 * A remembered guest whose `expires_at` has passed comes back with their id and the
 * `refresh_secret` they were last handed, which the router answers with the same guest, a fresh
 * token and the next secret. The secret works once, so whatever comes back replaces what was
 * remembered; one already spent is answered with a new guest, since a guest id is no proof of
 * anything. Name and custom go along, kept by a returning guest and given to a new one. An
 * expired guest with no secret is minted afresh. One with no `expires_at` is handed back as it
 * is: its token is not verified here, which would mean shipping the key.
 *
 * A guest from a store, handed to `setUser` as it came back, is renewed through that store
 * while the page runs, once the router refuses their token or it is about to expire: the token
 * a guest is minted with stops working a day later.
 */
export async function guestUser(
  client: Client,
  options: GuestUserOptions = {},
  store: GuestStore | undefined = browserStore(client),
): Promise<Guest> {
  const guest = await obtain(client, options, store, undefined);
  if (store) {
    storesOf.set(guest, store);
  }
  return guest;
}

/**
 * @internal What `setUser` acts as `guest` with: their token, and once that is asked for again,
 * as after the router refused it, a renewal through the store they came from. Undefined for a
 * guest from no store, who keeps the token they were minted with.
 */
export function guestTokens(client: Client, guest: Guest): (() => Promise<string>) | undefined {
  const store = storesOf.get(guest);
  if (!store) {
    return undefined;
  }
  let given: string | undefined;
  return async () => {
    if (given === undefined && !expired(guest)) {
      given = guest.token;
      return given;
    }
    const renewed = await obtain(client, {}, store, { id: guest.id, refused: given ?? guest.token });
    if (renewed.id !== guest.id) {
      // The secret was spent elsewhere, and the router minted somebody new: acting as them
      // under this guest's name would hand one person's conversations to another.
      throw new ConfigurationError(
        `${guest.id} could not be renewed, and the router minted another guest: pass the guest guestUser gives now to setUser`,
      );
    }
    given = renewed.token;
    return given;
  };
}

/**
 * The guest remembered in `store`, renewed or minted when it has to be. `renewing` names a guest
 * whose token was refused: one still holding it is renewed whatever its expiry says, one holding
 * another was renewed since and is handed back, and one no longer there was forgotten, which is
 * refused rather than answered with somebody new. `share` is whether to wait on a mint for the
 * same guest already under way rather than start one.
 */
async function obtain(
  client: Client,
  options: GuestUserOptions,
  store: GuestStore | undefined,
  renewing: Renewing | undefined,
  share = true,
): Promise<Guest> {
  const usable = (guest: Guest | undefined): boolean =>
    guest !== undefined && !expired(guest) && guest.token !== renewing?.refused;
  const held = options.fresh ? undefined : read(store);
  if (renewing && held?.id !== renewing.id) {
    throw forgotten(renewing);
  }
  if (held && usable(held)) {
    return held;
  }

  const key = JSON.stringify([client.backend.url, client.backend.apiKey, client.backend.customerId, held?.id]);
  let pending = store && !options.fresh ? refreshing.get(store) : undefined;
  if (store && !options.fresh && !pending) {
    pending = new Map();
    refreshing.set(store, pending);
  }
  const shared = share ? pending?.get(key) : undefined;
  if (shared) {
    if (renewing || !shared.renewing) {
      return shared.minting;
    }
    // A renewal refuses what only matters to the guest it renews, such as one forgotten or one
    // with no secret to renew with. An ask of the app's own still waits for it, so the secret is
    // never spent twice, and then asks for itself if it was refused.
    return shared.minting.catch(() => obtain(client, options, store, undefined, false));
  }
  const mint = async (): Promise<Guest> => {
    // Read again, now that this tab holds the lock: another tab may have renewed the guest
    // while this one waited, spending the secret this one read. Presenting a spent secret is
    // read by the router as a stolen one, which mints somebody else or clears the guest's
    // secrets altogether, so the guest the other tab renewed is taken instead.
    const current = options.fresh ? undefined : read(store);
    if (renewing && current?.id !== renewing.id) {
      throw forgotten(renewing);
    }
    if (current && usable(current)) {
      return current;
    }
    // An expired guest with no secret, remembered from before there were any, cannot prove
    // who they are; their token no longer works, so they start again as a new guest.
    const comingBack = current?.refresh_secret ? current : undefined;
    if (renewing && !comingBack) {
      throw new ConfigurationError(`${renewing.id} has no refresh secret to be renewed with: ask guestUser for a guest again`);
    }
    const minted = await client.post("/v1/agents/guests", {
      body: {
        ...(comingBack ? { id: comingBack.id, refresh_secret: comingBack.refresh_secret } : {}),
        ...(options.name ? { name: options.name } : {}),
        ...(options.custom ? { custom: options.custom } : {}),
      },
    });
    // Signed out while this was asked: the guest stays forgotten, and nothing goes on as them.
    // Read again rather than counted, since a sign-out clears through a store of its own.
    const returning = renewing ?? comingBack;
    if (returning && read(store)?.id !== returning.id) {
      throw forgotten(returning);
    }
    try {
      store?.write(JSON.stringify(minted));
    } catch {
      // Remembering it failed, but the router has minted it, and on a refresh spent the secret
      // it replaced: the guest is handed back so this page can go on as them, rather than lost
      // to a failure the person cannot do anything about.
    }
    return minted;
  };
  // Tabs share the store but not this page's memory, so renewing is done under a lock every
  // tab of the site takes, where the browser has one. Without one, as in Node or React Native,
  // where nothing else shares the store, this page's own sharing is all there is.
  const locks = store && !options.fresh ? locksOf(globalThis) : undefined;
  const minting = locks ? locks.request(`${GUEST_STORAGE_KEY}:${key}`, mint) : mint();
  const entry: Minting = { minting, renewing: renewing !== undefined };
  pending?.set(key, entry);
  try {
    return await minting;
  } finally {
    if (pending?.get(key) === entry) {
      pending.delete(key);
    }
  }
}

/**
 * Forgets the remembered guest without minting another.
 *
 * What a sign-out does: the account they signed into is who they are now, and the guest they
 * were before must not be handed to whoever uses the browser next.
 */
export function forgetGuest(store: GuestStore | undefined = everyGuest()): void {
  store?.clear();
}

/**
 * Moves a guest's conversations onto the account they turned out to be.
 *
 * Server side only, and the one thing here that most needs to be: only the app's own backend
 * knows that a given guest is a given account, because it is the thing that just
 * authenticated them. A page able to ask this could claim anybody's conversations by guessing
 * a guest id, so the router refuses it from one — this throws first, with a reason, rather
 * than letting a 403 be the explanation.
 */
export function claimGuestUser(
  client: Client,
  guest: Guest | string,
  real: StreamUser | string,
): Promise<Schemas["ClaimGuestResult"]> {
  if (!client.backend.serverSide) {
    throw new ConfigurationError(
      "claiming a guest is server side only: it is the backend that just authenticated the " +
        "account that knows which guest it was",
    );
  }

  const guestId = typeof guest === "string" ? guest : guest.id;
  const userId = typeof real === "string" ? real : real.id;
  if (!guestId || !userId) {
    throw new ConfigurationError("claiming a guest needs the guest and the account");
  }

  return client.post("/v1/agents/guests/claim", {
    body: { guest_id: guestId, user_id: userId },
  });
}

/**
 * The key a client's guest is remembered under: `GUEST_STORAGE_KEY`, a dot, and the app the
 * client talks to, a dot because a cookie's name cannot hold a colon, so two apps on one site, or one app's staging and production, keep a guest each.
 * Each app's router mints its own guests, and a guest one gave is a stranger to the other.
 */
export function guestStorageKey(client: Client): string {
  const { url, apiKey, customerId } = client.backend;
  return `${GUEST_STORAGE_KEY}.${fnv1a(JSON.stringify([url, apiKey, customerId]))}`;
}

/** The part of the Web Locks API a guest's renewal takes. */
interface Locks {
  request<T>(name: string, callback: () => Promise<T>): Promise<T>;
}

function locksOf(global: typeof globalThis): Locks | undefined {
  const locks = (global as { navigator?: { locks?: Partial<Locks> } }).navigator?.locks;
  return typeof locks?.request === "function" ? (locks as Locks) : undefined;
}

/** A short, stable name for a string, which only has to tell apps apart, not hide them. */
function fnv1a(value: string): string {
  let hash = 0x811c9dc5;
  for (let i = 0; i < value.length; i++) {
    hash ^= value.charCodeAt(i);
    hash = Math.imul(hash, 0x01000193);
  }
  return (hash >>> 0).toString(16).padStart(8, "0");
}

function read(store: GuestStore | undefined): Guest | undefined {
  const held = store?.read();
  if (!held) {
    return undefined;
  }
  try {
    const parsed = JSON.parse(held) as Guest;
    return parsed.id && parsed.token ? parsed : undefined;
  } catch {
    // Something else is under the key, or the value was truncated. Minting a fresh guest is
    // the recoverable answer; throwing would leave the page unable to ask anything at all.
    return undefined;
  }
}

function forgotten(renewing: { readonly id: string }): ConfigurationError {
  return new ConfigurationError(`${renewing.id} was forgotten while their token was renewed, so nothing goes on as them`);
}

/** Whether the router said when the guest's token stops working, and that time has passed. */
function expired(guest: Guest): boolean {
  const at = guest.expires_at ? Date.parse(guest.expires_at) : Number.NaN;
  return !Number.isNaN(at) && at <= Date.now();
}

/**
 * Where the browser remembers `client`'s guest: the browser's own storage, localStorage first,
 * under the client's app (`guestStorageKey`), so two apps served from one site are two guests.
 *
 * Both outlive a tab and are shared across them, which is what "the same visitor" means to a
 * person. localStorage is preferred because what is kept is the guest's token and the secret
 * that renews it, and a cookie would send both with every request to the app's own site, into
 * its server's and its CDN's logs. A guest remembered in a cookie by an earlier version is
 * moved into localStorage the first time it is read, so it stays the same guest. The cookie is
 * the fallback for a page whose localStorage is missing or blocked, and neither is available on
 * a server, where this is undefined and nothing is remembered.
 */
export function browserStore(client: Client): GuestStore | undefined {
  return storeAt(guestStorageKey(client));
}

/** The browser's store under `key`, made once per key and storage. */
function storeAt(key: string): GuestStore | undefined {
  const document = (globalThis as { document?: { cookie: string } }).document;
  const storage = localStorageOf(globalThis as { localStorage?: Storage });
  const host = storage ?? document;
  if (!host) {
    return undefined;
  }
  let stores = browserStores.get(host);
  if (!stores) {
    stores = new Map();
    browserStores.set(host, stores);
  }
  let store = stores.get(key);
  if (!store) {
    const cookie = document && typeof document.cookie === "string" ? cookieStore(document, key) : undefined;
    const own = storage ? localStore(storage, cookie, key) : cookie;
    if (!own) {
      return undefined;
    }
    // A guest an earlier version kept for the whole site, under `GUEST_STORAGE_KEY` alone, is not
    // taken: nothing in it says which app it was minted for, and another app's guest would be
    // handed to this one. A returning visitor starts again as a new guest, once. It is left
    // where it is for a page of that earlier version still reading it.
    store = own;
    stores.set(key, store);
  }
  return store;
}

/**
 * Every guest the browser remembers for this site, whichever app it is for, which is what a
 * sign-out with no client to say which app clears: no token is left for the next person.
 */
function everyGuest(): GuestStore | undefined {
  const document = (globalThis as { document?: { cookie: string } }).document;
  const storage = localStorageOf(globalThis as { localStorage?: Storage });
  if (!storage && !document) {
    return undefined;
  }
  const ours = (name: string) => name === GUEST_STORAGE_KEY || name.startsWith(`${GUEST_STORAGE_KEY}.`);
  return {
    read: () => undefined,
    write: () => undefined,
    clear() {
      if (storage) {
        const keys: string[] = [];
        for (let i = 0; i < storage.length; i++) {
          const name = storage.key(i);
          if (name !== null && ours(name)) {
            keys.push(name);
          }
        }
        keys.forEach((name) => storage.removeItem(name));
      }
      if (document && typeof document.cookie === "string") {
        for (const pair of document.cookie.split(";")) {
          const name = pair.trim().split("=")[0] ?? "";
          if (ours(name)) {
            cookieStore(document, name).clear();
          }
        }
      }
    },
  };
}

/** The page's localStorage, or undefined where there is none or reading it throws, as a blocked one does. */
function localStorageOf(global: { localStorage?: Storage }): Storage | undefined {
  try {
    const storage = global.localStorage;
    // Touched once, because a sandboxed frame or blocked site data throws on use rather than on read.
    storage?.getItem(GUEST_STORAGE_KEY);
    return storage ?? undefined;
  } catch {
    return undefined;
  }
}

/**
 * localStorage, taking over a guest an earlier version left in `cookie`.
 *
 * The cookie only ever holds what localStorage could not: a guest from before, which a read
 * moves across, or one whose write localStorage refused, as a full one does. Whatever is written
 * successfully clears it, so a guest minted fresh for the next person at the keyboard never
 * leaves the previous one's token behind in it, to be sent with every request and read back
 * once localStorage is cleared.
 */
function localStore(storage: Storage, cookie: CookieStore | undefined, key: string): GuestStore {
  // Whether the cookie is there is read without decoding it, so one an earlier page left
  // malformed is still cleared rather than stopping a sign-out half way.
  const clearCookie = () => {
    if (cookie?.held()) {
      cookie.clear();
    }
  };
  return {
    read() {
      const held = storage.getItem(key) ?? undefined;
      if (held !== undefined || !cookie) {
        return held;
      }
      const carried = cookie.read();
      if (carried !== undefined) {
        try {
          storage.setItem(key, carried);
          cookie.clear();
        } catch {
          // localStorage refused it; the cookie goes on holding it rather than lose the guest.
        }
      }
      return carried;
    },
    write(value) {
      try {
        storage.setItem(key, value);
      } catch (cause) {
        // A full localStorage refuses the write after the router has already spent the
        // refresh secret this guest replaced, so the guest is kept in the cookie instead, and
        // the stale entry dropped so a read finds the cookie's rather than the spent one.
        if (!cookie) {
          throw cause;
        }
        storage.removeItem(key);
        cookie.write(value);
        return;
      }
      clearCookie();
    },
    clear() {
      storage.removeItem(key);
      clearCookie();
    },
  };
}

/** The guest cookie, which can also say whether it is there without reading what it holds. */
interface CookieStore extends GuestStore {
  held(): boolean;
}

function cookieStore(document: { cookie: string }, key: string): CookieStore {
  // Secure wherever the page is served over https, so the token never goes out in the clear;
  // left off a localhost page served over http, which could not set a Secure cookie at all.
  const secure = (globalThis as { location?: { protocol?: string } }).location?.protocol === "https:"
    ? "; Secure"
    : "";
  /** The cookie's value as it is stored, still encoded, or undefined when there is none. */
  const raw = (): string | undefined => {
    for (const pair of document.cookie.split(";")) {
      const [name, ...rest] = pair.trim().split("=");
      if (name === key) {
        return rest.join("=");
      }
    }
    return undefined;
  };
  return {
    held: () => raw() !== undefined,
    read() {
      const value = raw();
      if (value === undefined) {
        return undefined;
      }
      try {
        return decodeURIComponent(value);
      } catch {
        // Not a value this SDK wrote. Like JSON that does not parse, it is no guest: a fresh one
        // is minted, and writing it clears this.
        return undefined;
      }
    },
    write(value) {
      const expires = new Date(Date.now() + COOKIE_DAYS * 86_400_000).toUTCString();
      // SameSite=Lax rather than Strict: the guest has to survive arriving from a link,
      // which is how most of them arrive.
      document.cookie =
        `${key}=${encodeURIComponent(value)}; path=/; expires=${expires}; SameSite=Lax${secure}`;
    },
    clear() {
      document.cookie = `${key}=; path=/; max-age=0; SameSite=Lax${secure}`;
    },
  };
}
