import assert from "node:assert/strict";
import { after, before, describe, it } from "node:test";
import { inspect } from "node:util";

import * as chat from "../src/chat.js";
import * as node from "../src/node.js";
import * as react from "../src/react.js";
import * as video from "../src/video.js";

import {
  Backend,
  Client,
  ConfigurationError,
  DEFAULT_URL,
  Socket,
  VERSION,
  type BackendOptions,
} from "../src/index.js";
import * as root from "../src/index.js";
import { TestRouter, bearerClaimsOf, claimsOf, wsTokenOf } from "./router.js";
import { regionUrl, signToken } from "../src/backend.js";

/** The client a request from Node and one from a page name themselves as. */
const NODE_CLIENT = `stream-agents-js-v${VERSION}-node`;
const PAGE_CLIENT = `stream-agents-js-v${VERSION}-browser`;

/** What every request from Node says the SDK is, beside who is calling. */
const FROM_NODE = { "X-Stream-Client": NODE_CLIENT, "User-Agent": `stream-agents-js/${VERSION}` };

/** Runs `body` where there is no `process`, as in a page. */
async function inABrowser<T>(body: () => Promise<T>): Promise<T> {
  const process = Object.getOwnPropertyDescriptor(globalThis, "process");
  assert.ok(process);
  Object.defineProperty(globalThis, "process", { value: undefined, configurable: true });
  try {
    return await body();
  } finally {
    Object.defineProperty(globalThis, "process", process);
  }
}

describe("Backend", () => {
  let router: TestRouter;

  before(async () => {
    router = await TestRouter.start();
  });

  after(async () => {
    await router.stop();
  });

  // Refused at first use rather than on construction, because the credential legitimately
  // arrives afterwards: a page builds a client against a URL and a key and calls setUser once
  // its own backend has said who is looking. Throwing on the constructor line would make that
  // shape impossible to write.

  it("names the SDK and its release on every request from Node", async () => {
    // The router counts a call that names no client as the API's, and logs Node's own
    // User-Agent with no release. Which release is the build's to write in, and the client
    // says it runs on Node, as stream-chat-js's does.
    const named = /^stream-agents-js\/\S+$/;
    router.serve("GET", "/v1/teams", { body: [] });
    const api = new Client({ url: router.url, apiKey: "vak_live_x", apiSecret: "shh" });

    await api.teams.list();

    assert.match(router.last.headers["user-agent"] ?? "", named);
    assert.equal(router.last.headers["x-stream-client"], NODE_CLIENT);
    const anonymous = await new Backend({ url: router.url, apiKey: "vak_live_x" }).headers(true);
    assert.match(anonymous["User-Agent"] ?? "", named, "a guest asked for anonymously");
    assert.equal(anonymous["X-Stream-Client"], NODE_CLIENT, "a guest asked for anonymously");
  });

  it("names the SDK alone from a page, whose User-Agent the CORS lists do not allow", async () => {
    const page = new Backend({ url: router.url, apiKey: "vak_live_x" });
    await page.setUser({ id: "jlahey" }, "token-for-jim");

    assert.deepEqual(await inABrowser(() => page.headers()), {
      "X-Stream-Client": PAGE_CLIENT,
      Authorization: "Bearer token-for-jim",
    });
    assert.deepEqual(await inABrowser(() => page.headers(true)), {
      "X-Stream-Client": PAGE_CLIENT,
    });
    assert.deepEqual(page.query(), { api_key: "vak_live_x" });
  });

  it("keeps User-Agent off a page even where a polyfilled process object exists", async () => {
    // Bundlers such as webpack 4 leave a `process` with empty `versions` in a page; testing
    // for the object alone would send the User-Agent the CORS lists refuse.
    const page = new Backend({ url: router.url, apiKey: "vak_live_x" });
    const original = Object.getOwnPropertyDescriptor(globalThis, "process");
    assert.ok(original);
    Object.defineProperty(globalThis, "process", { value: { env: {}, versions: {} }, configurable: true });
    try {
      const headers = await page.headers(true);
      assert.equal(headers["User-Agent"], undefined);
      assert.equal(headers["X-Stream-Client"], PAGE_CLIENT);
    } finally {
      Object.defineProperty(globalThis, "process", original);
    }
  });

  it("names the SDK on the upgrade request of a socket opened from Node", async () => {
    // Without it the router counts every socket open as the API's.
    const backend = new Backend({ url: router.url, apiKey: "vak_live_x", apiSecret: "shh" });
    const opening = router.socket();

    const socket = backend.openSocket(router.url.replace("http", "ws") + "/v1/anything");
    const connection = await opening;
    socket.close();

    assert.equal(connection.headers["x-stream-client"], NODE_CLIENT);
    assert.equal(connection.headers["user-agent"], `stream-agents-js/${VERSION}`);
  });

  it("names the SDK beside the credential a backend's socket carries in its headers", async () => {
    // A backend holding the secret sends its credential as the upgrade's headers; the SDK's own
    // go with it, or the router counts the socket as the API's.
    const backend = new Backend({ url: router.url, apiKey: "vak_live_x", apiSecret: "shh" });
    const opening = router.socket();

    const socket = await Socket.dial(backend, "/v1/dispatch");
    const connection = await opening;
    socket.close();

    assert.ok(connection.headers["authorization"]?.startsWith("Bearer "));
    assert.equal(connection.headers["x-stream-client"], NODE_CLIENT);
    assert.equal(connection.headers["user-agent"], `stream-agents-js/${VERSION}`);
  });

  it("opens a page's socket with the URL alone, naming the SDK in its query", async () => {
    // A browser's WebSocket reads a second argument as protocols and throws on an object, so
    // every page socket would fail if it were given the headers. It sends no headers either, so
    // without the query the router counts every page's socket as the API's.
    const seen: unknown[][] = [];
    class Recording {
      constructor(...args: unknown[]) {
        seen.push(args);
      }
    }
    const original = Object.getOwnPropertyDescriptor(globalThis, "WebSocket");
    Object.defineProperty(globalThis, "WebSocket", { value: Recording, configurable: true, writable: true });
    try {
      await inABrowser(async () => {
        new Backend({ url: router.url, apiKey: "vak_live_x" }).openSocket("ws://x/y?token=t");
      });
    } finally {
      if (original) Object.defineProperty(globalThis, "WebSocket", original);
    }

    assert.equal(seen.length, 1);
    const [args = []] = seen;
    assert.equal(args.length, 1, "no protocols");
    const url = new URL(String(args[0]));
    assert.equal(url.origin + url.pathname, "ws://x/y");
    assert.equal(url.searchParams.get("token"), "t", "the credential stays");
    assert.equal(url.searchParams.get("X-Stream-Client"), PAGE_CLIENT);
  });

  it("opens a socket the app passed in with the URL alone, as it is the app's to configure", () => {
    const seen: unknown[][] = [];
    class Recording {
      constructor(...args: unknown[]) {
        seen.push(args);
      }
    }

    new Backend({
      url: router.url,
      apiKey: "vak_live_x",
      apiSecret: "shh",
      webSocket: Recording as never,
    }).openSocket("ws://x/y");

    assert.deepEqual(seen, [["ws://x/y"]]);
  });

  it("calls a WebSocket class passed in with the URL and protocols alone, even holding the secret", () => {
    // However the class declares its constructor, a subclass of `ws` included, it is called the
    // way a browser's is: the credential is in the protocols, and no options object is passed.
    const seen: unknown[][] = [];
    class Recording {
      constructor(...args: unknown[]) {
        seen.push(args);
      }
    }

    new Backend({
      url: router.url,
      apiKey: "vak_live_x",
      apiSecret: "shh",
      webSocket: Recording as never,
    }).openSocket("ws://x/y", { Authorization: "Bearer tok" }, ["stream-agents.v1", "stream-auth.tok"]);

    assert.deepEqual(seen, [["ws://x/y", ["stream-agents.v1", "stream-auth.tok"]]]);
  });

  it("refuses a request from a backend nobody is billed for", async () => {
    const backend = new Backend({ url: "http://localhost:8080" });

    await assert.rejects(() => backend.headers(), ConfigurationError);
  });

  it("offers acting for a user only through the deprecated actingFor, not a second method", () => {
    const backend = new Backend({ url: router.url, apiKey: "vak_live_x" });
    // @ts-expect-error speakingFor is not on Backend's published type
    assert.equal(backend.speakingFor, undefined);
    assert.equal(typeof backend.actingFor, "function");
    assert.equal(backend.actingFor("ana").actsFor, "ana");
  });

  it("exports speakingFor from no entry point and as no static of Backend", () => {
    assert.equal("speakingFor" in root, false);
    assert.equal("speakingFor" in node, false);
    assert.equal("speakingFor" in chat, false);
    assert.equal("speakingFor" in video, false);
    assert.equal("speakingFor" in react, false);
    assert.equal(Object.getOwnPropertyNames(Backend).includes("speakingFor"), false);
  });

  it("goes to the hosted router, through the proxy, when nothing names another", () => {
    const backend = new Backend({ apiKey: "vak_live_x", token: "token-for-jim" });

    assert.equal(backend.url, DEFAULT_URL);
    assert.equal(backend.url, "https://accelerate.gcp.stream-io-api.com");
    assert.equal(backend.authenticate, true);
  });

  it("authenticates the nearest hosted router even when a customer id is set", () => {
    for (const url of [undefined, `${DEFAULT_URL}/`]) {
      const backend = new Backend({
        ...(url ? { url } : {}),
        customerId: "acme",
        apiKey: "vak_live_x",
        apiSecret: "secret",
      });

      assert.equal(backend.url, DEFAULT_URL);
      assert.equal(backend.authenticate, true);
    }
  });

  it("leaves the proxy off for a router it was pointed at", () => {
    const backend = new Backend({ url: "http://localhost:8080", customerId: "examples" });

    assert.equal(backend.authenticate, false);
  });

  it("goes to the hosted router there, through the proxy, when given a region", () => {
    const backend = new Backend({ region: "us-east4", apiKey: "vak_live_x", token: "token-for-jim" });

    assert.equal(backend.url, "https://accelerate-us-east4.gcp.stream-io-api.com");
    assert.equal(backend.authenticate, true);
  });

  it("lets a region in the environment give way to a URL there", () => {
    process.env["STREAM_ACCELERATION_REGION"] = "us-east4";
    process.env["STREAM_ACCELERATION_URL"] = "http://localhost:8080";
    try {
      assert.equal(new Backend({ customerId: "acme" }).url, "http://localhost:8080");

      delete process.env["STREAM_ACCELERATION_URL"];
      const backend = new Backend({ apiKey: "vak_live_x", token: "token-for-jim" });

      assert.equal(backend.url, "https://accelerate-us-east4.gcp.stream-io-api.com");
      assert.equal(backend.authenticate, true);
    } finally {
      delete process.env["STREAM_ACCELERATION_REGION"];
      delete process.env["STREAM_ACCELERATION_URL"];
    }
  });

  it("puts a region passed in before a URL in the environment", () => {
    process.env["STREAM_ACCELERATION_URL"] = "http://localhost:8080";
    try {
      const backend = new Backend({
        region: "europe-west4",
        apiKey: "vak_live_x",
        token: "token-for-jim",
      });

      assert.equal(backend.url, "https://accelerate-europe-west4.gcp.stream-io-api.com");
    } finally {
      delete process.env["STREAM_ACCELERATION_URL"];
    }
  });

  it("names the variable that is missing when the hosted router has no key to be reached with", () => {
    delete process.env["STREAM_API_KEY"];

    assert.throws(() => new Backend(), {
      name: "ConfigurationError",
      message: "STREAM_API_KEY is not set: pass apiKey or set the STREAM_API_KEY environment variable",
    });
  });

  it("says a key in the environment is not read beside a customer id, rather than that it is not set", () => {
    process.env["STREAM_API_KEY"] = "vak_live_ambient";
    try {
      assert.throws(() => new Backend({ customerId: "acme" }), {
        name: "ConfigurationError",
        message: "STREAM_API_KEY is not read when appId or customerId is passed: pass apiKey",
      });
    } finally {
      delete process.env["STREAM_API_KEY"];
    }
  });

  it("names the secret when a key arrives without it", async () => {
    delete process.env["STREAM_API_SECRET"];
    const backend = new Backend({ apiKey: "vak_live_x" });

    await assert.rejects(() => backend.headers(), {
      name: "ConfigurationError",
      message:
        "STREAM_API_SECRET is not set: pass apiSecret or set the STREAM_API_SECRET environment variable, " +
        "or pass a token minted with apiKey, or call setUser",
    });
  });

  it("asks a page for a token rather than the secret when a key arrives alone", async () => {
    delete process.env["STREAM_API_SECRET"];
    const backend = new Backend({ apiKey: "vak_live_x" });

    await inABrowser(() =>
      assert.rejects(() => backend.headers(), {
        name: "ConfigurationError",
        message: "there is no token for apiKey: call setUser, or pass a token minted with apiKey",
      }),
    );
  });

  it("refuses a URL and a region together", () => {
    assert.throws(
      () => new Backend({ url: "https://acceleration.example.com", region: "us-east4", customerId: "acme" }),
      ConfigurationError,
    );
  });

  it("refuses anything but a region name", () => {
    for (const name of ["US-EAST4", "us-east4.evil.com/x", "us_east4", "useast4", "us-east", "us-east4\n"]) {
      assert.throws(() => new Backend({ region: name, customerId: "acme" }), ConfigurationError, name);
      assert.throws(() => regionUrl(name), /is not a region/, name);
    }
  });

  it("does not take a lookalike of a regional URL for the hosted router", () => {
    const backend = new Backend({
      url: "https://accelerate-us-east4.evil.com.gcp.stream-io-api.com",
      customerId: "acme",
    });

    assert.equal(backend.authenticate, false);
  });

  it("refuses a request from a key with neither the secret it belongs to nor a token", async () => {
    const backend = new Backend({ apiKey: "vak_live_x" });

    await assert.rejects(() => backend.headers(), ConfigurationError);
    await assert.rejects(() => backend.socketURL("/v1/agents/sessions/x/events"), ConfigurationError);
  });

  it("takes the user and the token a caller says it is acting for", async () => {
    const backend = new Backend({ url: router.url, apiKey: "vak_live_x" });

    await backend.setUser({ id: "jlahey", name: "Jim Lahey" }, "token-for-jim");

    assert.equal(backend.userId, "jlahey");
    assert.equal(backend.identity?.name, "Jim Lahey");
    assert.deepEqual(await backend.headers(), {
      ...FROM_NODE,
      Authorization: "Bearer token-for-jim",
    });
    assert.deepEqual(backend.query(), { api_key: "vak_live_x" });
    assert.equal(backend.serverSide, false, "a token is not a secret");
  });

  it("forgets the user and their token, which is signing out", async () => {
    const backend = new Backend({ url: router.url, apiKey: "vak_live_x" });
    await backend.setUser({ id: "jlahey", name: "Jim Lahey" }, "token-for-jim");

    backend.clearUser();

    assert.equal(backend.userId, "");
    assert.equal(backend.identity, undefined);
    await assert.rejects(() => backend.headers(), ConfigurationError);
  });

  it("acts as a guest from the token it was minted with", async () => {
    const api = new Client({ url: router.url, apiKey: "vak_live_x" });

    await api.setUser({ id: "guest-1", name: "Guest", token: "token-for-guest" });

    assert.equal(api.backend.userId, "guest-1");
    assert.equal(api.backend.identity?.name, "Guest");
    assert.equal((await api.backend.headers())["Authorization"], "Bearer token-for-guest");
  });

  it("never takes a guest's token for a field of the user, even with a token of its own", async () => {
    const api = new Client({ url: router.url, apiKey: "vak_live_x" });

    await api.setUser({ id: "guest-1", name: "Guest", token: "minted-token" }, "fresher-token");

    assert.deepEqual(api.backend.identity, { id: "guest-1", name: "Guest" });
    assert.equal((await api.backend.headers())["Authorization"], "Bearer fresher-token");
  });

  it("refuses a user with no id, and a user with no token", async () => {
    const backend = new Backend({ url: router.url, apiKey: "vak_live_x" });

    await assert.rejects(() => backend.setUser({ id: "" }, "token"), ConfigurationError);
    await assert.rejects(() => backend.setUser("jlahey", ""), ConfigurationError);
  });

  it("hands chat and video a credential of their own, or none", async () => {
    // Stream's own clients connect to Stream rather than to this router, so a customer id
    // buys them nothing: it is this router's way of trusting a caller and means nothing there.
    const trusted = new Backend({ url: router.url, customerId: "local" });
    assert.equal(await trusted.streamCredentials(), undefined);

    const page = new Backend({ url: router.url, apiKey: "vak_live_x" });
    await page.setUser({ id: "jlahey" }, "token-for-jim");
    assert.deepEqual(await page.streamCredentials(), {
      apiKey: "vak_live_x",
      user: { id: "jlahey" },
      token: "token-for-jim",
    });

    // A backend gets a token for the user it is acting for rather than its own server
    // token, because a chat client connects as somebody.
    const serving = new Backend({
      url: router.url,
      apiKey: "vak_live_x",
      apiSecret: "shh",
      userId: "jlahey",
    });
    const minted = await serving.streamCredentials();
    assert.equal(claimsOf(minted?.token ?? "")["user_id"], "jlahey");
  });

  it("keeps a key passed beside a customer id for Stream, not the router", async () => {
    // A local page names the customer the router trusts and still connects chat and video,
    // which need the key and a user's token. The router is shown neither.
    let minted = 0;
    const backend = new Backend({ url: router.url, customerId: "local", apiKey: "vak_live_x" });
    await backend.setUser({ id: "jlahey", name: "Jim Lahey" }, () => {
      minted += 1;
      return `token-${minted}`;
    });

    const localHeaders = await backend.headers();
    assert.equal(bearerClaimsOf(localHeaders)["app_id"], "local");
    assert.equal(bearerClaimsOf(localHeaders)["kind"], "authenticated");
    assert.equal(bearerClaimsOf(localHeaders)["user_id"], "jlahey");
    assert.deepEqual(backend.query(), {});
    const url = new URL(await backend.socketURL("/v1/agents/sessions/x/events"));
    assert.equal(url.searchParams.get("customer_id"), null);
    assert.equal(url.searchParams.get("user_id"), null);
    assert.equal(url.searchParams.get("token"), null);
    assert.equal(minted, 0, "the router never asked for the token");

    assert.deepEqual(await backend.streamCredentials(), {
      apiKey: "vak_live_x",
      user: { id: "jlahey", name: "Jim Lahey" },
      token: "token-1",
    });
    assert.equal((await backend.streamCredentials())?.token, "token-1", "kept until refused");
    assert.equal((await backend.streamCredentials(true))?.token, "token-2", "asked again on refresh");
  });

  it("says a page that set its user is that user, so it reaches only their conversations", async () => {
    const backend = new Backend({ url: router.url, customerId: "local" });
    await backend.setUser({ id: "jlahey", name: "Jim Lahey" }, "token-for-jim");

    assert.equal(backend.serverSide, false);
    const claims = bearerClaimsOf(await backend.headers());
    assert.equal(claims["kind"], "authenticated");
    assert.equal(claims["user_id"], "jlahey");
    assert.equal(claims["app_id"], "local");
    const protocols = await backend.socketProtocols();
    assert.equal(protocols[0], "stream-agents.v1");
    assert.equal(claimsOf(protocols[1]!.slice("stream-auth.".length))["kind"], "authenticated");
  });

  it("calls a page that also holds a secret what its requests say, since that router never sees the secret", async () => {
    const backend = new Backend({ url: router.url, customerId: "local", apiSecret: "shh" });
    await backend.setUser("jlahey", "token-for-jim");

    assert.equal(backend.serverSide, false);
    assert.equal(bearerClaimsOf(await backend.headers())["kind"], "authenticated");
  });

  it("speaks for the app's backend again once the page's user is cleared", async () => {
    const backend = new Backend({ url: router.url, customerId: "local" });
    await backend.setUser("jlahey", "token-for-jim");
    backend.clearUser();

    assert.equal(backend.serverSide, true);
    assert.deepEqual(backend.query(), {});
    assert.equal(bearerClaimsOf(await backend.headers())["kind"], "server");
  });

  it("keeps a backend that names a user server-side, so it can configure agents for them", async () => {
    const backend = new Backend({ url: router.url, customerId: "local", userId: "ana" });

    assert.equal(backend.serverSide, true);
    const claims = bearerClaimsOf(await backend.headers());
    assert.equal(claims["kind"], "authenticated");
    assert.equal(claims["user_id"], "ana");
  });

  it("names the app in an unsigned noauth JWT when that is all there is to go on", async () => {
    const backend = new Backend({ url: router.url, customerId: "local" });

    const headers = await backend.headers();
    assert.equal(headers["X-Customer-Id"], undefined);
    assert.equal(bearerClaimsOf(headers)["app_id"], "local");
    assert.equal(bearerClaimsOf(headers)["kind"], "server");
    assert.equal(backend.serverSide, true);
  });

  it("signs nothing in a noauth JWT: its header has no alg and its signature is empty", async () => {
    const backend = new Backend({ url: router.url, customerId: "local", organizationId: "org-1" });

    const token = ((await backend.headers())["Authorization"] ?? "").replace("Bearer ", "");

    const [header, , signature] = token.split(".");
    assert.deepEqual(JSON.parse(Buffer.from(header ?? "", "base64url").toString()), { typ: "JWT" });
    assert.equal(signature, "");
    assert.equal(claimsOf(token)["organization_id"], "org-1");
  });

  it("reads the app and the organization of a noauth JWT from the environment", async () => {
    process.env["STREAM_ACCELERATION_APP_ID"] = "acme";
    process.env["STREAM_ACCELERATION_ORGANIZATION_ID"] = "org-9";
    try {
      const backend = new Backend({ url: router.url });

      const claims = bearerClaimsOf(await backend.headers());
      assert.equal(claims["app_id"], "acme");
      assert.equal(claims["organization_id"], "org-9");
    } finally {
      delete process.env["STREAM_ACCELERATION_APP_ID"];
      delete process.env["STREAM_ACCELERATION_ORGANIZATION_ID"];
    }
  });

  it("presents a server token for a process the customer runs", async () => {
    const backend = new Backend({
      url: router.url,
      apiKey: "vak_live_x",
      apiSecret: "shh",
    });

    const headers = await backend.headers();
    assert.equal(headers["X-Api-Key"], undefined);
    assert.equal(headers["Stream-Auth-Type"], undefined);
    assert.deepEqual(backend.query(), { api_key: "vak_live_x" });
    assert.equal(backend.serverSide, true);

    const claims = claimsOf((headers["Authorization"] ?? "").replace("Bearer ", ""));
    assert.equal(claims["kind"], "server");
    assert.equal(claims["user_id"], undefined, "a server token names no user");
  });

  it("says which of its users a backend is acting for in the JWT claims", async () => {
    const backend = new Backend({
      url: router.url,
      apiKey: "vak_live_x",
      apiSecret: "shh",
      userId: "ana",
    });

    const headers = await backend.headers();
    assert.equal(headers["X-Stream-User-Id"], undefined);
    const claims = claimsOf((headers["Authorization"] ?? "").replace("Bearer ", ""));
    assert.equal(claims["kind"], "authenticated");
    assert.equal(claims["user_id"], "ana");
  });

  it("presents a browser's token as a Bearer JWT rather than as a backend", async () => {
    const backend = new Backend({
      url: router.url,
      apiKey: "vak_live_x",
      token: await signToken({ kind: "authenticated", user_id: "ana" }, "shh"),
    });

    const headers = await backend.headers();
    assert.equal(headers["Stream-Auth-Type"], undefined);
    assert.deepEqual(backend.query(), { api_key: "vak_live_x" });
    assert.equal(backend.serverSide, false, "a device may not reach a server-side operation");
    assert.equal(claimsOf((headers["Authorization"] ?? "").replace("Bearer ", ""))["user_id"], "ana");
  });

  it("uses ?api_key= and Authorization: Bearer JWT for an authenticated router", async () => {
    const backend = new Backend({
      url: router.url,
      apiKey: "vak_live_x",
      apiSecret: "shh",
      authenticate: true,
    });

    const headers = await backend.headers();
    assert.equal(headers["api_key"], undefined);
    assert.equal(headers["stream-auth-type"], undefined);
    assert.equal(headers["X-Api-Key"], undefined);
    assert.deepEqual(backend.query(), { api_key: "vak_live_x" });

    const claims = claimsOf((headers["Authorization"] ?? "").replace("Bearer ", ""));
    assert.equal(claims["kind"], "server", "a backend still presents itself as one");
  });

  it("presents a proxied backend's user in the token", async () => {
    const backend = new Backend({
      url: router.url,
      apiKey: "vak_live_x",
      apiSecret: "shh",
      authenticate: true,
      userId: "u_42",
    });

    const headers = await backend.headers();
    const claims = claimsOf((headers["Authorization"] ?? "").replace("Bearer ", ""));
    assert.equal(claims["kind"], "authenticated");
    assert.equal(claims["user_id"], "u_42");
  });

  it("refuses to authenticate with nothing to authenticate as", () => {
    assert.throws(
      () => new Backend({ url: router.url, customerId: "local", authenticate: true }),
      ConfigurationError,
    );
  });

  it("does not reach a local router with a credential because a key is in the environment", async () => {
    process.env["STREAM_API_KEY"] = "vak_live_ambient";
    try {
      const backend = new Backend({ url: router.url, customerId: "local" });

      assert.deepEqual(backend.query(), {});
      assert.equal(bearerClaimsOf(await backend.headers())["app_id"], "local");
    } finally {
      delete process.env["STREAM_API_KEY"];
    }
  });

  it("does not turn a browser's client into a backend because a secret is in the environment", async () => {
    process.env["STREAM_API_SECRET"] = "shh";
    try {
      const backend = new Backend({
        url: router.url,
        apiKey: "vak_live_x",
        token: await signToken({ kind: "authenticated", user_id: "u_1" }, "shh"),
      });

      assert.equal(backend.serverSide, false);
      assert.equal(bearerClaimsOf(await backend.headers())["user_id"], "u_1");
    } finally {
      delete process.env["STREAM_API_SECRET"];
    }
  });

  it("does not turn one into a backend when the token arrives from setUser either", async () => {
    process.env["STREAM_API_SECRET"] = "shh";
    try {
      const page = new Backend({ url: router.url, apiKey: "vak_live_x" });
      await page.setUser({ id: "jlahey" }, await signToken({ kind: "authenticated", user_id: "jlahey" }, "shh"));

      assert.equal(page.serverSide, false);
      assert.equal(bearerClaimsOf(await page.headers())["user_id"], "jlahey");

      const server = new Backend({ url: router.url, apiKey: "vak_live_x", apiSecret: "shh" });
      await server.setUser({ id: "jlahey" }, "token-for-jim");

      assert.equal(server.serverSide, true);
    } finally {
      delete process.env["STREAM_API_SECRET"];
    }
  });

  it("keeps what a token callback answered until it is refused, rather than asking per request", async () => {
    let minted = 0;
    const backend = new Backend({
      url: router.url,
      apiKey: "vak_live_x",
      token: () => {
        minted += 1;
        return `token-${minted}`;
      },
    });

    assert.equal((await backend.headers())["Authorization"], "Bearer token-1");
    assert.equal((await backend.headers())["Authorization"], "Bearer token-1");
    assert.equal(backend.expireToken(), true, "a callback can be asked again");
    assert.equal((await backend.headers())["Authorization"], "Bearer token-2");
  });

  it("carries noauth credentials on a socket in Sec-WebSocket-Protocol", async () => {
    const backend = new Backend({ url: router.url, customerId: "local" });

    const url = new URL(await backend.socketURL("/v1/dispatch", { capacity: "2" }));
    assert.equal(url.protocol, "ws:");
    assert.equal(url.pathname, "/v1/dispatch");
    assert.equal(url.searchParams.get("customer_id"), null);
    assert.equal(url.searchParams.get("capacity"), "2");
    const protocols = await backend.socketProtocols();
    assert.equal(protocols[0], "stream-agents.v1");
    assert.equal(claimsOf(protocols[1]!.slice("stream-auth.".length))["app_id"], "local");
  });

  it("puts ?api_key= on socketURL and JWT in socketProtocols for authenticated sockets", async () => {
    const backend = new Backend({ url: router.url, apiKey: "key", token: "t", authenticate: true });

    const url = new URL(await backend.socketURL("/v1/agents/sessions/x/events"));
    assert.equal(url.searchParams.get("api_key"), "key");
    assert.equal(url.searchParams.get("token"), null);
    assert.equal(url.searchParams.get("authorization"), null);
    assert.equal(url.searchParams.get("stream-auth-type"), null);
    assert.deepEqual(await backend.socketProtocols(), ["stream-agents.v1", "stream-auth.t"]);
  });

  it("uses the same ?api_key= and subprotocol auth for direct api_key sockets", async () => {
    const backend = new Backend({ url: router.url, apiKey: "key", token: "t" });

    const url = new URL(await backend.socketURL("/v1/agents/sessions/x/events"));
    assert.equal(url.searchParams.get("api_key"), "key");
    assert.equal(url.searchParams.get("token"), null);
    assert.equal(url.searchParams.get("authorization"), null);
    assert.equal(url.searchParams.get("stream-auth-type"), null);
    assert.deepEqual(await backend.socketProtocols(), ["stream-agents.v1", "stream-auth.t"]);
  });

  it("keeps a backend's own token out of a socket's URL, carrying it in headers and subprotocol", async () => {
    const backend = new Backend({ url: router.url, apiKey: "key", apiSecret: "shh", userId: "ana" });

    const url = new URL(await backend.socketURL("/v1/dispatch", { capacity: "2" }));
    for (const name of ["token", "authorization", "stream-auth-type", "user_id"]) {
      assert.equal(url.searchParams.get(name), null, `${name} is not in the URL`);
    }
    assert.equal(url.searchParams.get("api_key"), "key");
    assert.equal(url.searchParams.get("capacity"), "2");

    const headers = await backend.socketHeaders();
    assert.equal(headers?.["X-Api-Key"], undefined);
    const claims = claimsOf((headers?.["Authorization"] ?? "").replace("Bearer ", ""));
    assert.equal(claims["kind"], "authenticated");
    assert.equal(claims["user_id"], "ana");
  });

  it("sends a proxied backend's socket credential via Authorization header and subprotocol", async () => {
    const backend = new Backend({ url: router.url, apiKey: "key", apiSecret: "shh", authenticate: true });

    const url = new URL(await backend.socketURL("/v1/dispatch"));
    assert.equal(url.searchParams.get("api_key"), "key");
    assert.equal(url.searchParams.get("token"), null);
    assert.equal(url.searchParams.get("authorization"), null);

    const headers = await backend.socketHeaders();
    assert.equal(headers?.["api_key"], undefined);
    assert.equal(headers?.["stream-auth-type"], undefined);
    assert.ok(headers?.["Authorization"]?.startsWith("Bearer "));
  });

  it("opens a backend's socket with ?api_key=, Sec-WebSocket-Protocol, and Authorization header", async () => {
    const backend = new Backend({ url: router.url, apiKey: "key", apiSecret: "shh" });
    const arriving = router.socket();

    const socket = await Socket.dial(backend, "/v1/dispatch");
    const connection = await arriving;
    assert.equal(connection.query.get("api_key"), "key");
    assert.equal(connection.query.get("token"), null);
    assert.equal(connection.headers["x-api-key"], undefined);
    assert.equal(claimsOf(wsTokenOf(connection.headers) ?? "")["kind"], "server");
    assert.equal(claimsOf((connection.headers["authorization"] ?? "").replace("Bearer ", ""))["kind"], "server");
    socket.close();
  });

  it("authenticates a socket opened from socketURL alone, as the README writes it", async () => {
    const backend = new Backend({ url: router.url, apiKey: "key", apiSecret: "shh" });
    const arriving = router.socket();

    const socket = await Socket.open(backend, await backend.socketURL("/v1/stt/stream"));
    const connection = await arriving;
    assert.equal(connection.query.get("api_key"), "key");
    assert.equal(connection.query.get("token"), null);
    assert.equal(claimsOf(wsTokenOf(connection.headers) ?? "")["kind"], "server");
    socket.close();
  });

  it("still takes the browser's own WebSocket class as the webSocket option", () => {
    const options: BackendOptions = { url: router.url, apiKey: "key", token: "t", webSocket: WebSocket };
    assert.equal(new Backend(options).url, router.url);
  });

  it("hands a backend's WebSocket class the credential as subprotocols, the way a browser's takes them", async () => {
    // A class passed in is called as a browser's is, so one that reads its second argument as
    // protocols, such as the `ws` package, is never handed an object it would take for options
    // and drop the credential from.
    const given: unknown[] = [];
    const options: BackendOptions = {
      url: router.url,
      apiKey: "key",
      apiSecret: "shh",
      webSocket: class extends WebSocket {
        constructor(url: string, protocols?: string | string[]) {
          given.push(protocols);
          super(url, protocols);
        }
      },
    };
    const arriving = router.socket();

    const socket = await Socket.dial(new Backend(options), "/v1/dispatch");
    const connection = await arriving;
    assert.ok(Array.isArray(given[0]), "protocols, not an options object");
    assert.equal(claimsOf(wsTokenOf(connection.headers) ?? "")["kind"], "server");
    socket.close();
  });

  it("never prints the secret or a token minted from it, logged or serialised", async () => {
    const backend = new Backend({ url: router.url, apiKey: "key", apiSecret: "shh-very-secret", userId: "ana" });
    const minted = ((await backend.headers())["Authorization"] ?? "").replace("Bearer ", "");
    const client = new Client(backend);

    for (const shown of [inspect(client, { depth: Infinity }), JSON.stringify(backend)]) {
      assert.ok(!shown.includes("shh-very-secret"), shown);
      assert.ok(minted && !shown.includes(minted), "the minted token is not printed");
      assert.ok(shown.includes(router.url) && shown.includes("ana"), "where it goes and for whom still are");
    }
  });

  it("never prints a page's token, handed in or answered by a function", async () => {
    const handed = new Client({ url: router.url, apiKey: "key" });
    await handed.setUser({ id: "ana" }, "tok-handed-in-123");
    const fetched = new Backend({ url: router.url, apiKey: "key", token: async () => "tok-from-function-456" });
    await fetched.headers();

    for (const shown of [inspect(handed, { depth: Infinity }), JSON.stringify(handed.backend), inspect(fetched), JSON.stringify(fetched)]) {
      assert.ok(!shown.includes("tok-handed-in-123") && !shown.includes("tok-from-function-456"), shown);
    }
  });

  it("carries a page's socket credential in Sec-WebSocket-Protocol instead of URL", async () => {
    const backend = new Backend({ url: router.url, apiKey: "key", token: "t" });

    assert.equal(await backend.socketHeaders(), undefined);
    assert.equal(new URL(await backend.socketURL("/v1/agents/sessions/x/events")).searchParams.get("token"), null);
    assert.deepEqual(await backend.socketProtocols(), ["stream-agents.v1", "stream-auth.t"]);
  });

  it("names the end user in the noauth JWT for a local router", async () => {
    const backend = new Backend({ url: router.url, customerId: "local", userId: "ana" });

    const url = new URL(await backend.socketURL("/v1/agents/sessions/x/events"));
    assert.equal(url.searchParams.get("customer_id"), null);
    assert.equal(url.searchParams.get("user_id"), null);
    assert.deepEqual(backend.query(), {});
    const pageHeaders = await inABrowser(() => backend.headers());
    assert.equal(pageHeaders["X-Stream-Client"], PAGE_CLIENT);
    assert.equal(pageHeaders["X-Customer-Id"], undefined);
    assert.equal(bearerClaimsOf(pageHeaders)["app_id"], "local");
    assert.equal(bearerClaimsOf(pageHeaders)["user_id"], "ana");
    assert.deepEqual(new Backend({ url: router.url, customerId: "local" }).query(), {});
  });

  it("calls the runtime's fetch on the global object, which a browser insists on", async () => {
    // A browser's fetch throws "Illegal invocation" unless it is called on the window. Node's
    // does not care, so the check is made here.
    const real = globalThis.fetch;
    globalThis.fetch = function (this: unknown, input: RequestInfo | URL, init?: RequestInit) {
      if (this !== globalThis) {
        throw new TypeError("Illegal invocation");
      }
      return real(input, init);
    } as typeof fetch;
    try {
      const backend = new Backend({ url: router.url, customerId: "local" });
      router.serve("GET", "/v1/agents/configs", { body: [] });
      const response = await backend.request(`${router.url}/v1/agents/configs`, { method: "GET" });
      assert.equal(response.status, 200);
    } finally {
      globalThis.fetch = real;
    }
  });

  it("upgrades an https router to wss", async () => {
    const backend = new Backend({ url: "https://router.example.com", customerId: "local" });
    const url = await backend.socketURL("/v1/agents/sessions/x/events");

    assert.ok(url.startsWith("wss://router.example.com/v1/agents/sessions/x/events"));
  });

  it("signs a token the router can verify, with a life of its own", async () => {
    const token = await signToken({ user_id: "ana" }, "shh", 60);
    const claims = claimsOf(token);

    assert.equal(token.split(".").length, 3);
    assert.equal(claims["user_id"], "ana");
    assert.equal(Number(claims["exp"]) - Number(claims["iat"]), 60);
  });
});
