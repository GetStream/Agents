import assert from "node:assert/strict";
import { afterEach, beforeEach, describe, it } from "node:test";

import { Backend, Client, ConfigurationError, RouterError, Socket, SocketClosedError, forgetGuest, type Guest, type GuestStore } from "../src/index.js";
import { TestRouter, claimsOf, wsTokenOf } from "./router.js";
import { until } from "./stream-chat.js";
import { signToken } from "../src/backend.js";

/** A token function that answers token-1, token-2, … and counts how often it was asked. */
function counting(): { source: () => Promise<string>; asked: () => number } {
  let asked = 0;
  return {
    source: async () => {
      asked += 1;
      return `token-${asked}`;
    },
    asked: () => asked,
  };
}

describe("a token function", () => {
  let router: TestRouter;

  beforeEach(async () => {
    router = await TestRouter.start();
  });

  afterEach(async () => {
    await router.stop();
  });

  it("is asked once, not once per request", async () => {
    router.serve("GET", "/v1/agents/sessions/sess_1", { body: { id: "sess_1" } });
    const tokens = counting();
    const api = new Client({ url: router.url, apiKey: "vak_live_x" });
    await api.setUser("jlahey", tokens.source);

    for (let i = 0; i < 3; i += 1) {
      await api.get("/v1/agents/sessions/{id}", { path: { id: "sess_1" } });
    }

    assert.equal(tokens.asked(), 1);
    assert.deepEqual(
      router.received.map((r) => r.headers["authorization"]),
      ["Bearer token-1", "Bearer token-1", "Bearer token-1"],
    );
  });

  it("is asked once by requests that need it at the same time", async () => {
    router.serve("GET", "/v1/agents/sessions/sess_1", { body: { id: "sess_1" } });
    let asked = 0;
    let release: (token: string) => void = () => {};
    const api = new Client({ url: router.url, apiKey: "vak_live_x" });
    await api.setUser("jlahey", () => {
      asked += 1;
      return new Promise<string>((resolve) => (release = resolve));
    });

    const requests = [1, 2, 3].map(() =>
      api.get("/v1/agents/sessions/{id}", { path: { id: "sess_1" } }),
    );
    await new Promise((resolve) => setImmediate(resolve));
    release("token-1");
    await Promise.all(requests);

    assert.equal(asked, 1);
  });

  it("is asked again after a 401, and the request sent once more", async () => {
    router.serve("GET", "/v1/agents/sessions/sess_1", (request) =>
      request.headers["authorization"] === "Bearer token-1"
        ? { status: 401, body: { error: { message: "token expired" } } }
        : { body: { id: "sess_1" } },
    );
    const tokens = counting();
    const api = new Client({ url: router.url, apiKey: "vak_live_x" });
    await api.setUser("jlahey", tokens.source);

    const session = await api.get("/v1/agents/sessions/{id}", { path: { id: "sess_1" } });

    assert.equal(session.id, "sess_1");
    assert.equal(tokens.asked(), 2);
    assert.deepEqual(
      router.received.map((r) => r.headers["authorization"]),
      ["Bearer token-1", "Bearer token-2"],
    );

    // The fresh one is kept for what comes next.
    await api.get("/v1/agents/sessions/{id}", { path: { id: "sess_1" } });
    assert.equal(tokens.asked(), 2);
  });

  it("is not asked a third time when the fresh token is refused too", async () => {
    router.serve("POST", "/v1/agents/sessions", {
      status: 401,
      body: { error: { message: "not a token of this app" } },
    });
    const tokens = counting();
    const api = new Client({ url: router.url, apiKey: "vak_live_x" });
    await api.setUser("jlahey", tokens.source);

    await assert.rejects(
      () => api.post("/v1/agents/sessions", { body: { agent: "john" } }),
      (raised: RouterError) => raised.status === 401,
    );
    assert.equal(tokens.asked(), 2);
    assert.equal(router.received.length, 2);
    assert.deepEqual(router.received[1]?.body, { agent: "john" }, "the body is sent again");
  });

  it("is not sent again for somebody else when another user is set while it is refused", async () => {
    const api = new Client({ url: router.url, apiKey: "vak_live_x" });
    router.serve("POST", "/v1/agents/sessions", () => {
      // Bob signs in while Ada's request is on its way back refused.
      void api.setUser("bob", async () => "bob-token");
      return { status: 401, body: { error: { message: "token expired" } } };
    });
    await api.setUser("ada", async () => "ada-token");

    await assert.rejects(
      () => api.post("/v1/agents/sessions", { body: { agent: "john", title: "Ada's" } }),
      (raised: RouterError) => raised.status === 401,
    );
    assert.deepEqual(
      router.received.map((r) => r.headers["authorization"]),
      ["Bearer ada-token"],
      "Ada's body is never sent as Bob",
    );
  });

  it("is sent again when the same user is set again with a new token while it is refused", async () => {
    const api = new Client({ url: router.url, apiKey: "vak_live_x" });
    router.serve("GET", "/v1/agents/sessions/sess_1", (request) => {
      if (request.headers["authorization"] === "Bearer first") {
        void api.setUser("ada", async () => "second");
        return { status: 401, body: {} };
      }
      return { body: { id: "sess_1" } };
    });
    await api.setUser("ada", async () => "first");

    const session = await api.get("/v1/agents/sessions/{id}", { path: { id: "sess_1" } });

    assert.equal(session.id, "sess_1");
    assert.deepEqual(
      router.received.map((r) => r.headers["authorization"]),
      ["Bearer first", "Bearer second"],
    );
  });

  it("asks nothing again for a token that was handed in as it is", async () => {
    router.serve("GET", "/v1/agents/sessions/sess_1", { status: 401, body: {} });
    const api = new Client({ url: router.url, apiKey: "vak_live_x" });
    await api.setUser("jlahey", "token-for-jim");

    await assert.rejects(
      () => api.get("/v1/agents/sessions/{id}", { path: { id: "sess_1" } }),
      (raised: RouterError) => raised.status === 401,
    );
    assert.equal(router.received.length, 1);
  });

  it("does not retry a router that is never shown the token", async () => {
    // Reached by customer id, the token is for Stream's own clients, so a fresh one would
    // send the very same request again.
    router.serve("GET", "/v1/agents/sessions/sess_1", { status: 401, body: {} });
    const tokens = counting();
    const api = new Client({ url: router.url, customerId: "local", apiKey: "vak_live_x" });
    await api.setUser("jlahey", tokens.source);

    await assert.rejects(() => api.get("/v1/agents/sessions/{id}", { path: { id: "sess_1" } }));
    assert.equal(router.received.length, 1);
    assert.equal(tokens.asked(), 0);
  });

  it("is asked again before a socket is opened with a token about to expire", async () => {
    const now = Math.floor(Date.now() / 1000);
    const tokens = [
      await signToken({ user_id: "jlahey", exp: now + 10 }, "shh"),
      await signToken({ user_id: "jlahey", exp: now + 3600 }, "shh"),
    ];
    let asked = 0;
    const backend = new Backend({ url: router.url, apiKey: "vak_live_x" });
    await backend.setUser("jlahey", () => tokens[asked++] ?? "");

    await backend.headers();
    const protocols = await backend.socketProtocols();

    assert.equal(asked, 2, "the first expires within the margin");
    assert.deepEqual(protocols, ["stream-agents.v1", `stream-auth.${tokens[1]}`]);
    await backend.headers();
    assert.equal(asked, 2, "the second is kept");
  });

  it("is asked again after a 401 through Stream's proxy, the hosted router's own way", async () => {
    router.serve("GET", "/v1/agents/sessions/sess_1", (request) =>
      request.headers["authorization"] === "Bearer token-1"
        ? { status: 401, body: {} }
        : { body: { id: "sess_1" } },
    );
    const tokens = counting();
    const api = new Client({ url: router.url, apiKey: "vak_live_x", authenticate: true });
    await api.setUser("jlahey", tokens.source);

    await api.get("/v1/agents/sessions/{id}", { path: { id: "sess_1" } });

    assert.equal(tokens.asked(), 2);
    assert.deepEqual(
      router.received.map((r) => [r.query.get("api_key"), r.headers["authorization"]]),
      [
        ["vak_live_x", "Bearer token-1"],
        ["vak_live_x", "Bearer token-2"],
      ],
    );
  });

  it("is asked once more, not once per request, when requests are refused together", async () => {
    router.serve("GET", "/v1/agents/sessions/sess_1", (request) =>
      request.headers["authorization"] === "Bearer token-1"
        ? { status: 401, body: {} }
        : { body: { id: "sess_1" } },
    );
    const tokens = counting();
    const api = new Client({ url: router.url, apiKey: "vak_live_x" });
    await api.setUser("jlahey", tokens.source);
    await api.backend.headers();

    const sessions = await Promise.all(
      [1, 2, 3, 4].map(() => api.get("/v1/agents/sessions/{id}", { path: { id: "sess_1" } })),
    );

    assert.equal(sessions.length, 4);
    assert.equal(tokens.asked(), 2, "token-1, then one token-2 for every retry");
  });

  it("keeps a newer token when a refusal of an older one arrives late", async () => {
    const tokens = counting();
    const backend = new Backend({ url: router.url, apiKey: "vak_live_x" });
    await backend.setUser("jlahey", tokens.source);

    await backend.headers();
    assert.equal(backend.expireToken("token-1"), true);
    assert.equal((await backend.headers())["Authorization"], "Bearer token-2");

    // A request sent with token-1 before the refresh is refused only now.
    assert.equal(backend.expireToken("token-1"), true, "the retry goes with token-2");
    assert.equal((await backend.headers())["Authorization"], "Bearer token-2");
    assert.equal(tokens.asked(), 2);
  });

  it("dials a refused socket once more with a fresh token", async () => {
    router.refuseSockets((_query, headers) => wsTokenOf(headers) === "token-1");
    const tokens = counting();
    const backend = new Backend({ url: router.url, apiKey: "vak_live_x" });
    await backend.setUser("jlahey", tokens.source);
    await backend.headers();

    const opening = Socket.dial(backend, "/v1/agents/sessions/x/events");
    const connection = await router.socket();
    const socket = await opening;

    assert.equal(wsTokenOf(connection.headers), "token-2");
    assert.equal(tokens.asked(), 2);
    socket.close();
  });

  it("does not dial a refused socket again as somebody else once another user is set", async () => {
    const backend = new Backend({ url: router.url, apiKey: "vak_live_x" });
    router.refuseSockets((_query, headers) => {
      // Bob signs in while Ada's socket is being refused.
      void backend.setUser("bob", async () => "bob-token");
      return wsTokenOf(headers) === "ada-token";
    });
    await backend.setUser("ada", async () => "ada-token");

    await assert.rejects(() => Socket.dial(backend, "/v1/agents/sessions/x/events"), SocketClosedError);
  });

  it("does not dial a refused socket again with a token handed in as it is", async () => {
    router.refuseSockets(() => true);
    const backend = new Backend({ url: router.url, apiKey: "vak_live_x" });
    await backend.setUser("jlahey", "token-for-jim");

    await assert.rejects(() => Socket.dial(backend, "/v1/agents/sessions/x/events"), SocketClosedError);
  });

  it("leaves the credentials out of the error a refused socket raises, since errors end up in logs", async () => {
    router.refuseSockets(() => true);
    const backend = new Backend({ url: router.url, apiKey: "vak_live_x" });
    await backend.setUser("jlahey", "token-for-jim");

    await assert.rejects(() => Socket.dial(backend, "/v1/agents/sessions/x/events"), (raised: unknown) => {
      assert.ok(raised instanceof SocketClosedError);
      assert.match(raised.message, /\/v1\/agents\/sessions\/x\/events/, "still says where");
      assert.doesNotMatch(raised.message, /token-for-jim/);
      assert.doesNotMatch(raised.message, /vak_live_x|api_key|token=/);
      return true;
    });
  });

  it("signs the server's own token once and sends it until it is about to expire", async (t) => {
    t.mock.timers.enable({ apis: ["Date"], now: Date.now() });
    const backend = new Backend({ url: router.url, apiKey: "vak_live_x", apiSecret: "secret" });

    const first = (await backend.headers())["Authorization"];
    // Long enough that a token signed again would carry another iat.
    t.mock.timers.tick(5 * 60 * 1000);
    const second = (await backend.headers())["Authorization"];
    const socket = (await backend.socketHeaders())?.["Authorization"];

    assert.ok(first);
    assert.equal(second, first);
    assert.equal(socket, first);
  });

  it("signs a new server token once the one it holds is about to expire", async (t) => {
    t.mock.timers.enable({ apis: ["Date"], now: Date.now() });
    const backend = new Backend({ url: router.url, apiKey: "vak_live_x", apiSecret: "secret" });
    const first = (await backend.headers())["Authorization"] ?? "";

    t.mock.timers.tick(60 * 60 * 1000 - 30_000);
    const later = (await backend.headers())["Authorization"] ?? "";

    assert.notEqual(later, first);
    const expiry = claimsOf(later.replace(/^Bearer /, ""))["exp"] as number;
    assert.ok(expiry * 1000 - Date.now() > 60 * 60 * 1000 - 5_000, "the new one runs for a fresh hour");
  });

  it("is not shared with a copy acting for another user", async () => {
    let release: (token: string) => void = () => {};
    let asked = 0;
    const backend = new Backend({ url: router.url, apiKey: "vak_live_x", authenticate: true });
    await backend.setUser("jlahey", () => {
      asked += 1;
      return asked === 1 ? new Promise<string>((resolve) => (release = resolve)) : `token-${asked}`;
    });

    const pending = backend.headers();
    const acting = backend.actingFor("ana");
    release("token-1");
    await pending;

    // The copy asks for its own rather than holding the original's fetch forever.
    assert.equal((await acting.headers())["Authorization"], "Bearer token-2");
    assert.equal(acting.expireToken("token-2"), true);
    assert.equal((await acting.headers())["Authorization"], "Bearer token-3");
  });

  it("does not carry the original's fetched token or user to a copy acting for another user", async () => {
    let asked = 0;
    const backend = new Backend({ url: router.url, apiKey: "vak_live_x", authenticate: true });
    await backend.setUser({ id: "jlahey", name: "J" }, () => `token-${(asked += 1)}`);
    assert.equal((await backend.headers())["Authorization"], "Bearer token-1");

    const acting = backend.actingFor("ana");

    assert.equal(acting.identity, undefined);
    assert.equal((await acting.headers())["Authorization"], "Bearer token-2");
    assert.equal(backend.identity?.id, "jlahey");
  });

  it("hands Stream's clients the fetch already under way rather than starting another", async () => {
    let release: (token: string) => void = () => {};
    let asked = 0;
    const backend = new Backend({ url: router.url, apiKey: "vak_live_x" });
    await backend.setUser("jlahey", () => {
      asked += 1;
      return new Promise<string>((resolve) => (release = resolve));
    });

    const request = backend.headers();
    const chat = backend.streamCredentials(true);
    release("token-1");

    assert.equal((await chat)?.token, "token-1");
    assert.equal((await request)["Authorization"], "Bearer token-1");
    assert.equal(asked, 1);
  });

  it("is forgotten with the user it was for", async () => {
    let release: (token: string) => void = () => {};
    const backend = new Backend({ url: router.url, apiKey: "vak_live_x" });
    await backend.setUser("jlahey", () => new Promise<string>((resolve) => (release = resolve)));

    const pending = backend.headers();
    await backend.setUser("ana", "token-for-ana");
    release("token-for-jim");
    await pending;

    assert.equal((await backend.headers())["Authorization"], "Bearer token-for-ana");
  });
});

describe("a guest from a store", () => {
  let router: TestRouter;
  let api: Client;
  let stored: string;
  const store: GuestStore = {
    read: () => stored || undefined,
    write: (value) => {
      stored = value;
    },
    clear: () => {
      stored = "";
    },
  };
  const LATER = "2999-01-01T00:00:00Z";

  beforeEach(async () => {
    router = await TestRouter.start();
    api = new Client({ url: router.url, apiKey: "vak_live_x" });
    stored = JSON.stringify({ id: "g1", token: "old", expires_at: LATER, refresh_secret: "s1" });
    // The router stops taking a guest's token a day after it was minted, whatever the page
    // was told: the old one is refused from here on.
    router.serve("GET", "/v1/agents/sessions/sess_1", (request) =>
      request.headers["authorization"] === "Bearer old"
        ? { status: 401, body: { error: { message: "token expired" } } }
        : { body: { id: "sess_1" } },
    );
  });

  afterEach(async () => {
    await router.stop();
  });

  it("is renewed through the store once the router refuses their token, and the request goes through as them", async () => {
    router.serve("POST", "/v1/agents/guests", { body: { id: "g1", token: "new", expires_at: LATER, refresh_secret: "s2" } });
    await api.setUser(await api.guestUser({}, store));

    const session = await api.get("/v1/agents/sessions/{id}", { path: { id: "sess_1" } });

    assert.equal(session.id, "sess_1");
    const [renewal] = router.requestsTo("POST", "/v1/agents/guests");
    assert.deepEqual(renewal?.body, { id: "g1", refresh_secret: "s1" });
    // The secret is the proof: carrying the refused token, the renewal would be refused too.
    assert.equal(renewal?.headers["authorization"], undefined);
    assert.equal(renewal?.query.get("api_key"), "vak_live_x");
    assert.equal(renewal?.headers["stream-auth-type"], undefined);
    assert.deepEqual(
      router.requestsTo("GET", "/v1/agents/sessions/sess_1").map((r) => r.headers["authorization"]),
      ["Bearer old", "Bearer new"],
    );
    assert.equal(JSON.parse(stored).refresh_secret, "s2", "the next secret is kept for the next renewal");
  });

  it("is renewed once when requests are refused together, since a secret spent twice is read as stolen", async () => {
    router.serve("POST", "/v1/agents/guests", { body: { id: "g1", token: "new", expires_at: LATER, refresh_secret: "s2" } });
    await api.setUser(await api.guestUser({}, store));

    await Promise.all([1, 2, 3].map(() => api.get("/v1/agents/sessions/{id}", { path: { id: "sess_1" } })));

    assert.equal(router.requestsTo("POST", "/v1/agents/guests").length, 1);
  });

  it("is not acted as when the renewal is answered with somebody new", async () => {
    router.serve("POST", "/v1/agents/guests", { body: { id: "stranger", token: "theirs", expires_at: LATER, refresh_secret: "x" } });
    await api.setUser(await api.guestUser({}, store));

    await assert.rejects(api.get("/v1/agents/sessions/{id}", { path: { id: "sess_1" } }), ConfigurationError);
    assert.deepEqual(
      router.requestsTo("GET", "/v1/agents/sessions/sess_1").map((r) => r.headers["authorization"]),
      ["Bearer old"],
    );
  });

  it("stays forgotten when signed out while their token is renewed, and nothing goes through as them", async () => {
    let answer: (reply: { body: unknown }) => void = () => undefined;
    router.serve("POST", "/v1/agents/guests", () => new Promise((resolve) => (answer = resolve)));
    await api.setUser(await api.guestUser({}, store));

    const asking = api.get("/v1/agents/sessions/{id}", { path: { id: "sess_1" } });
    await until(() => router.requestsTo("POST", "/v1/agents/guests").length === 1);
    forgetGuest(store);
    answer({ body: { id: "g1", token: "new", expires_at: LATER, refresh_secret: "s2" } });

    await assert.rejects(asking, ConfigurationError);
    assert.equal(stored, "", "the renewed guest is not written back after the sign-out");
    assert.equal(router.requestsTo("GET", "/v1/agents/sessions/sess_1").length, 1);
  });

  it("stays forgotten when signed out while guestUser renews an expired one", async () => {
    stored = JSON.stringify({ id: "g1", token: "old", expires_at: "2000-01-01T00:00:00Z", refresh_secret: "s1" });
    let answer: (reply: { body: unknown }) => void = () => undefined;
    router.serve("POST", "/v1/agents/guests", () => new Promise((resolve) => (answer = resolve)));

    const asking = api.guestUser({}, store);
    await until(() => router.requestsTo("POST", "/v1/agents/guests").length === 1);
    forgetGuest(store);
    answer({ body: { id: "g1", token: "new", expires_at: LATER, refresh_secret: "s2" } });

    await assert.rejects(asking, ConfigurationError);
    assert.equal(stored, "", "the renewed guest is not written back after the sign-out");
  });

  it("leaves the app's own ask for a guest to mint one when a renewal it waited on was refused", async () => {
    let answer: (reply: { body: unknown }) => void = () => undefined;
    router.serve("POST", "/v1/agents/guests", (_, calls) =>
      calls === 0
        ? new Promise((resolve) => (answer = resolve))
        : { body: { id: "g2", token: "fresh", expires_at: LATER, refresh_secret: "t1" } },
    );
    await api.setUser(await api.guestUser({}, store));
    const renewing = api.get("/v1/agents/sessions/{id}", { path: { id: "sess_1" } });
    await until(() => router.requestsTo("POST", "/v1/agents/guests").length === 1);
    // The day runs out meanwhile, so the app's own guestUser() means to renew too, and shares it.
    stored = JSON.stringify({ id: "g1", token: "old", expires_at: "2000-01-01T00:00:00Z", refresh_secret: "s1" });

    const asking = api.guestUser({}, store);
    forgetGuest(store);
    answer({ body: { id: "g1", token: "new", expires_at: LATER, refresh_secret: "s2" } });

    await assert.rejects(renewing, ConfigurationError);
    const guest = await asking;
    assert.equal(guest.id, "g2", "the renewal's refusal was about the guest it renewed, not this ask");
    assert.equal(router.requestsTo("POST", "/v1/agents/guests").length, 2);
  });

  it("keeps the token they were minted with when they came from no store", async () => {
    await api.setUser({ id: "g1", token: "old", expires_at: LATER } as Guest);

    await assert.rejects(api.get("/v1/agents/sessions/{id}", { path: { id: "sess_1" } }), RouterError);
    assert.equal(router.requestsTo("POST", "/v1/agents/guests").length, 0);
  });
});
