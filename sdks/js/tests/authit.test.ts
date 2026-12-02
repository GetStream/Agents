import assert from "node:assert/strict";
import { createServer, type IncomingMessage } from "node:http";
import type { AddressInfo } from "node:net";
import { describe, it } from "node:test";

import { credentialFor, envFrom, load, run, select, type Env, type Step } from "./live/authit.js";

/**
 * The JS runner of the auth matrix, offline: it reads the same cases.yaml the Go reference
 * runner reads, selects what a run does with each case the same way, and builds the
 * credentials the router and the gateway read today. The live run is tests/live/auth-matrix.
 */
const file = load();

function env(mode: Env["mode"], stage = "T1", ...fixtures: string[]): Env {
  return {
    url: "http://router.invalid",
    routerURL: "",
    mode,
    signer: "stream-secret",
    stage,
    where: "L",
    heavy: false,
    app: { key: "key-1", secret: "secret-1" },
    fixtures: Object.fromEntries(fixtures.map((name) => [name, { key: `key-${name}`, secret: `secret-${name}` }])),
  };
}

const plan = (id: string, e: Env) => {
  const found = select(file, e).find((p) => p.case.id === id);
  assert.ok(found, `no case ${id}`);
  return found;
};

const claims = (token: string) => JSON.parse(Buffer.from(token.split(".")[1] ?? "", "base64url").toString()) as Record<string, unknown>;

describe("the auth matrix runner", () => {
  it("reads every row of the matrix", () => {
    const ids = file.cases.map((c) => c.id);
    for (const id of ["M1", "M7", "K1", "K10", "G1", "G2b", "G2c", "G11", "P1", "P5", "X1", "X4b", "X8"]) {
      assert.ok(ids.includes(id), id);
    }
    assert.equal(new Set(ids).size, ids.length);
  });

  it("is not configured without AUTH_IT_URL, and says so", () => {
    assert.throws(() => envFrom({}), /AUTH_IT_URL is not set/);
    assert.throws(() => envFrom({ AUTH_IT_URL: "http://x", AUTH_IT_MODE: "jwt" }), /AUTH_IT_MODE/);
    assert.throws(() => envFrom({ AUTH_IT_URL: "http://x", AUTH_IT_MODE: "proxy", AUTH_IT_API_KEY: "k" }), /AUTH_IT_SECRET/);
  });

  it("reads the contract, its defaults and its fixtures", () => {
    const read = envFrom({
      AUTH_IT_URL: "http://gateway/",
      AUTH_IT_MODE: "proxy",
      AUTH_IT_API_KEY: "k",
      AUTH_IT_SECRET: "s",
      AUTH_IT_FIXTURE_SUSPENDED_API_KEY: "ks",
      AUTH_IT_FIXTURE_SUSPENDED_SECRET: "ss",
    });
    assert.equal(read.url, "http://gateway");
    assert.equal(read.stage, "T1");
    assert.equal(read.where, "L");
    assert.equal(read.signer, "stream-secret");
    assert.deepEqual(read.fixtures["suspended"], { key: "ks", secret: "ss" });
    assert.equal(envFrom({ AUTH_IT_URL: "http://r", AUTH_IT_MODE: "noauth", AUTH_IT_API_KEY: "c" }).signer, "unsigned");
  });

  it("takes today's expectation before a case's stage and its target from it on", () => {
    const since = file.cases.find((c) => c.since !== "T1" && c.today?.length && c.target?.length);
    assert.ok(since, "a case whose target lands after T1");
    assert.equal(plan(since.id, env("proxy", "T1")).target, false);
    assert.equal(plan(since.id, env("proxy", since.since)).target, true);
  });

  it("skips, with the reason, what this run cannot do", () => {
    for (const p of select(file, env("proxy"))) {
      assert.ok(p.steps.length > 0 || p.reason, `${p.case.id} neither runs nor says why not`);
    }
    const restart = file.cases.find((c) => c.needs?.includes("restart"));
    if (restart) {
      assert.ok(plan(restart.id, env("noauth", restart.since)).reason);
    }
    const heavy = file.cases.find((c) => c.heavy);
    if (heavy) {
      assert.match(plan(heavy.id, env("proxy")).reason, /heavy/);
    }
  });

  it("presents a backend through the gateway as an app-signed token naming nobody", async () => {
    const step: Step = { as: "server", method: "GET", path: "/", expect: { statuses: [200], authorized: false } };
    const proxied = await credentialFor(env("proxy"), step, {});
    assert.equal(proxied.headers["stream-auth-type"], "jwt");
    assert.equal(proxied.query["api_key"], "key-1");
    assert.deepEqual(Object.keys(claims(proxied.headers["Authorization"] ?? "")).sort(), ["exp", "iat", "server"]);

    const keyed = await credentialFor(env("api_key"), step, {});
    assert.equal(keyed.headers["Stream-Auth-Type"], "server");
    assert.match(keyed.headers["Authorization"] ?? "", /^Bearer /);

    const noauth = await credentialFor({ ...env("noauth"), signer: "unsigned" }, step, {});
    assert.deepEqual(noauth.headers, { "X-Customer-Id": "key-1" });
  });

  it("signs a guest, an expired and an unsigned token as the rows ask", async () => {
    const at = (as: string) => credentialFor(env("api_key"), { as, method: "GET", path: "/", expect: { statuses: [401], authorized: false } }, {});
    const guest = claims(((await at("guest:g-1")).headers["Authorization"] ?? "").slice("Bearer ".length));
    assert.deepEqual([guest["user_id"], guest["role"]], ["g-1", "guest"]);
    const expired = claims(((await at("expired")).headers["Authorization"] ?? "").slice("Bearer ".length));
    assert.ok((expired["exp"] as number) < Date.now() / 1000);
    assert.match((await at("alg_none")).headers["Authorization"] ?? "", /\.$/);
    assert.equal((await at("unknown_key")).headers["X-Api-Key"], "authit-unknown-key");
  });

  it("runs steps in order, carrying what one captured into the next", async () => {
    const seen: string[] = [];
    const server = createServer((request: IncomingMessage, response) => {
      seen.push(`${request.method} ${request.url?.split("?")[0]}`);
      response.setHeader("Content-Type", "application/json");
      if (request.url?.startsWith("/sessions/s-1")) {
        response.end(JSON.stringify({ id: "s-1" }));
      } else if (request.url?.startsWith("/sessions")) {
        response.statusCode = 201;
        response.end(JSON.stringify({ id: "s-1" }));
      } else {
        response.statusCode = 401;
        response.end(JSON.stringify({ error: { code: "unauthenticated", message: "no" } }));
      }
    });
    await new Promise<void>((ready) => server.listen(0, "127.0.0.1", ready));
    const url = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
    try {
      const steps: Step[] = [
        { as: "server", method: "POST", path: "/sessions", body: {}, expect: { statuses: [200, 201], authorized: false }, capture: { session: "id" } },
        { as: "server", method: "GET", path: "/sessions/${session}", expect: { statuses: [200], authorized: false }, same: { id: "session" } },
      ];
      await run({ ...env("proxy"), url }, steps);
      assert.deepEqual(seen, ["POST /sessions", "GET /sessions/s-1"]);

      await assert.rejects(
        run({ ...env("proxy"), url }, [{ as: "none", method: "GET", path: "/configs", expect: { statuses: [200], authorized: false } }]),
        (raised: Error) => raised.message.includes("answered 401 (unauthenticated: no)") && !raised.message.includes("secret-1"),
      );
    } finally {
      server.close();
    }
  });
});
