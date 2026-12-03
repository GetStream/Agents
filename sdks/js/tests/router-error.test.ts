import assert from "node:assert/strict";
import { afterEach, beforeEach, describe, it } from "node:test";

import { Client, RouterError } from "../src/index.js";
import { TestRouter } from "./router.js";

describe("RouterError", () => {
  let router: TestRouter;
  let api: Client;

  beforeEach(async () => {
    router = await TestRouter.start();
    api = new Client({ url: router.url, customerId: "local" });
  });

  afterEach(async () => {
    await router.stop();
  });

  it("says a 403 server_side_only is a path only a backend may call", async () => {
    router.serve("GET", "/v1/agents/connections", {
      status: 403,
      body: { error: { message: "server side only", type: "forbidden", code: "server_side_only" } },
    });

    const refused = await api.get("/v1/agents/connections").catch((error: unknown) => error);

    assert.ok(refused instanceof RouterError);
    assert.equal(refused.isServerSideOnly, true);
  });

  it("does not take every 403, or that code under another status, for it", () => {
    const failures = [
      new RouterError(403, "GET /x", "suspended", { code: "account_suspended" }),
      new RouterError(403, "GET /x", "forbidden"),
      new RouterError(400, "GET /x", "server side only", { code: "server_side_only" }),
    ];

    assert.deepEqual(
      failures.map((failure) => failure.isServerSideOnly),
      [false, false, false],
    );
  });
});
